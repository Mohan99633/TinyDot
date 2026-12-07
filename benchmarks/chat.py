"""Measure TinyDot chat with an installed local GGUF and CPU workers on Linux."""

import argparse
from concurrent.futures import ThreadPoolExecutor
from contextlib import contextmanager
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import socket
import statistics
import subprocess
import sys
import tempfile
import threading
import time


def digest(path):
    with path.open("rb") as source:
        return hashlib.file_digest(source, "sha256").hexdigest()


def process_tree_rss(root):
    """Sum the current RSS of the daemon and its descendants in KiB."""
    children = {}
    for path in Path("/proc").glob("[0-9]*/stat"):
        try:
            # The process name can contain spaces and parentheses.
            parent = int(path.read_text(errors="replace").rsplit(")", 1)[1].split()[1])
            children.setdefault(parent, []).append(int(path.parent.name))
        except (FileNotFoundError, ProcessLookupError, PermissionError, IndexError, ValueError):
            pass
    total, pending, visited = 0, [root], set()
    while pending:
        pid = pending.pop()
        if pid in visited:
            continue
        visited.add(pid)
        pending.extend(children.get(pid, ()))
        try:
            for line in Path(f"/proc/{pid}/status").read_text().splitlines():
                if line.startswith("VmRSS:"):
                    total += int(line.split()[1])
                    break
        except (FileNotFoundError, ProcessLookupError, PermissionError):
            pass
    return total


@contextmanager
def daemon(binary, env):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    with subprocess.Popen([binary, "serve", "--port", str(port), "--keep-alive", "10m"], env=env) as service:
        try:
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline and service.poll() is None:
                connection = http.client.HTTPConnection("127.0.0.1", port, timeout=1)
                try:
                    connection.request("GET", "/api/v1/health")
                    response = connection.getresponse()
                    if response.status == 200 and json.load(response)["inferenceAvailable"]:
                        break
                except OSError:
                    time.sleep(0.02)
                finally:
                    connection.close()
            else:
                raise RuntimeError("TinyDot did not become ready with the requested worker")
            yield port, service.pid
        finally:
            if service.poll() is None:
                service.terminate()
            try:
                service.wait(timeout=6)
            except subprocess.TimeoutExpired:
                service.kill()
                service.wait()


def stream_metrics(lines, start, clock=time.perf_counter):
    first, size, finish = None, 0, None
    for line in lines:
        if not line.startswith(b"data:"):
            continue
        payload = line[5:].strip()
        if payload == b"[DONE]":
            if first is None or not finish:
                break
            elapsed = clock() - start
            return {
                "firstTextMs": (first - start) * 1000,
                "completionMs": elapsed * 1000,
                "outputBytes": size,
                "outputBytesPerSecond": size / elapsed,
                "finishReason": finish,
            }
        event = json.loads(payload)
        if "error" in event:
            raise RuntimeError(f"Chat failed: {event['error']['message']}")
        choice = event["choices"][0]
        content = choice["delta"].get("content", "")
        if content:
            if first is None:
                first = clock()
            size += len(content.encode("utf-8"))
        finish = choice.get("finish_reason") or finish
    raise RuntimeError("Chat stream ended without text and a complete terminal event")


def chat(port, body, start_gate):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=150)
    try:
        start_gate.wait(timeout=10)
        start = time.perf_counter()
        connection.request("POST", "/v1/chat/completions", body, {"Content-Type": "application/json"})
        response = connection.getresponse()
        if response.status != 200:
            raise RuntimeError(f"Chat returned HTTP {response.status}")
        return stream_metrics(response, start)
    finally:
        connection.close()


def sample(port, pid, body, count):
    finished = threading.Event()
    idle = process_tree_rss(pid)
    peak = idle

    def measure():
        nonlocal peak
        while not finished.is_set():
            peak = max(peak, process_tree_rss(pid))
            finished.wait(0.01)

    sampler = threading.Thread(target=measure)
    sampler.start()
    start_gate = threading.Barrier(count)
    try:
        with ThreadPoolExecutor(max_workers=count) as pool:
            requests = [pool.submit(chat, port, body, start_gate) for _ in range(count)]
            metrics = []
            for request in requests:
                try:
                    metrics.append(request.result())
                except (OSError, RuntimeError, http.client.HTTPException) as error:
                    metrics.append({"error": str(error)})
    finally:
        finished.set()
        sampler.join()
    return {"beforeRSSKiB": idle, "peakRSSKiB": peak, "requests": metrics}


def summary(samples):
    all_requests = [request for sample in samples for request in sample["requests"]]
    requests = [request for request in all_requests if "error" not in request]
    return {
        "successes": len(requests), "failures": len(all_requests) - len(requests),
        **{key: round(statistics.median(r[key] for r in requests), 2) if requests else None
           for key in ("firstTextMs", "completionMs", "outputBytesPerSecond")},
        "medianPeakRSSKiB": statistics.median(sample["peakRSSKiB"] for sample in samples),
        "maxPeakRSSKiB": max(sample["peakRSSKiB"] for sample in samples),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("artifact", type=Path)
    parser.add_argument("--completion-worker", type=Path, required=True)
    parser.add_argument("--resident-worker", type=Path)
    parser.add_argument("--runs", type=int, choices=range(1, 21), default=5, metavar="1–20")
    parser.add_argument("--concurrency", type=int, choices=range(1, 6), default=1, metavar="1–5")
    parser.add_argument("--max-tokens", type=int, choices=range(1, 513), default=128, metavar="1–512")
    parser.add_argument("--prompt", default="Explain how a compass works.")
    args = parser.parse_args()
    if platform.system() != "Linux":
        parser.error("this benchmark reads Linux /proc")
    binary = args.binary.resolve()
    manifest = json.loads(args.manifest.read_text(encoding="utf-8"))
    if not manifest.get("chatTemplate"):
        parser.error("the benchmark requires a chat-enabled manifest")
    body = json.dumps({"model": manifest["id"], "messages": [{"role": "user", "content": args.prompt}],
                       "max_tokens": args.max_tokens, "stream": True})
    with tempfile.TemporaryDirectory(prefix="tinydot-chat-bench-") as directory:
        env = {**os.environ, "TINYDOT_HOME": directory, "TINYDOT_LLAMA": str(args.completion_worker.resolve())}
        env.pop("TINYDOT_LLAMA_SERVER", None)
        subprocess.run([binary, "import", args.manifest, args.artifact], env=env, check=True, timeout=600)
        report = {
            "platform": platform.platform(),
            "hardware": json.loads(subprocess.check_output([binary, "doctor"], env=env, timeout=10)),
            "runtime": {"version": subprocess.check_output([binary, "version"], text=True, timeout=10).strip(),
                        "sha256": digest(binary)},
            "model": {"id": manifest["id"], "sha256": manifest["artifact"]["sha256"],
                      "bytes": manifest["artifact"]["bytes"], "revision": manifest.get("revision"),
                      "chatTemplate": manifest["chatTemplate"]},
            "memoryEstimate": json.loads(subprocess.check_output([binary, "estimate", manifest["id"]], env=env, timeout=10)),
            "prompt": args.prompt, "maxTokens": args.max_tokens, "runs": args.runs, "concurrency": args.concurrency,
            "modes": {},
        }
        workers = {"process": args.completion_worker}
        if args.resident_worker is not None:
            workers["resident"] = args.resident_worker
        for mode, worker in workers.items():
            if mode == "resident":
                env["TINYDOT_LLAMA_SERVER"] = str(worker.resolve())
            groups = {"cold": [], "warm": []}
            if args.concurrency > 1:
                groups["concurrentWarm"] = []
            for _ in range(args.runs):
                with daemon(binary, env) as (port, pid):
                    groups["cold"].append(sample(port, pid, body, 1))
                    groups["warm"].append(sample(port, pid, body, 1))
                    if args.concurrency > 1:
                        groups["concurrentWarm"].append(sample(port, pid, body, args.concurrency))
            version = subprocess.run([worker.resolve(), "--version"], capture_output=True, text=True, timeout=10, check=True)
            report["modes"][mode] = {
                "worker": {"version": (version.stdout + version.stderr).strip(), "sha256": digest(worker)},
                "measurements": {key: {"median": summary(samples), "samples": samples}
                                 for key, samples in groups.items()},
            }
    print(json.dumps(report, indent=2))
    return int(any(group["median"]["failures"] for mode in report["modes"].values()
                   for group in mode["measurements"].values()))


if __name__ == "__main__":
    sys.exit(main())
