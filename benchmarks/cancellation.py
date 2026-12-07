"""Measure scheduler cancellation with a controlled CPU worker on Linux."""

import argparse
from concurrent.futures import ThreadPoolExecutor, TimeoutError
from contextlib import ExitStack
import hashlib
import http.client
import json
import os
from pathlib import Path
import platform
import statistics
import subprocess
import sys
import tempfile
import time

from .chat import daemon


WORKER = """
import json
import os
from pathlib import Path
import sys
import time

prompt = Path(sys.argv[sys.argv.index("-f") + 1]).read_text()
state = Path(__file__).with_name("entered")
with state.open("a") as log:
    print(json.dumps([os.getpid(), prompt]), file=log)
print("Controlled worker produced enough text for a streaming event.", flush=True)
if prompt == "hold":
    time.sleep(60)
"""


def open_stream(stack, port, prompt):
    connection = http.client.HTTPConnection("127.0.0.1", port, timeout=5)
    stack.callback(connection.close)
    body = json.dumps({"model": "cancel-fixture", "prompt": prompt, "maxTokens": 16})
    connection.request("POST", "/api/v1/generate/stream", body, {"Content-Type": "application/json"})
    response = stack.enter_context(connection.getresponse())
    if response.status != 200 or read_event(response)["stage"] != "starting":
        raise RuntimeError("Expected a native generation stream")
    return connection, response


def read_event(response):
    line = response.readline()
    if not line:
        raise RuntimeError("Generation stream closed before its expected event")
    return json.loads(line)


def terminal(response):
    while True:
        event = read_event(response)
        if event["stage"] in ("completed", "error"):
            return event


def cancel(stream):
    connection, response = stream
    response.close()
    connection.close()


def sample(binary, env, entered):
    entered.write_text("", encoding="utf-8")
    with daemon(binary, env) as (port, _), ExitStack() as streams, ThreadPoolExecutor(max_workers=1) as reader:
        active = open_stream(streams, port, "hold")
        if read_event(active[1])["stage"] != "delta":
            raise RuntimeError("Controlled worker did not start")
        active_pid, _ = json.loads(entered.read_text(encoding="utf-8").splitlines()[0])
        queued = [open_stream(streams, port, f"queued-{i}") for i in range(4)]
        overflow = open_stream(streams, port, "overflow")
        if terminal(overflow[1]).get("status") != 429:
            raise RuntimeError("The control request did not observe a full queue")

        start = time.perf_counter()
        cancel(queued[0])
        rejected_probes = 0
        while time.perf_counter() - start < 2:
            probe_start = time.perf_counter()
            replacement = open_stream(streams, port, "replacement")
            result = reader.submit(terminal, replacement[1])
            try:
                event = result.result(timeout=0.025)
            except TimeoutError:
                break
            if event.get("status") != 429:
                raise RuntimeError("Replacement finished while the controlled worker held the slot")
            rejected_probes += 1
        else:
            raise RuntimeError("No replacement request could use the freed queue position")

        active_cancel = time.perf_counter()
        cancel(active)
        deadline = active_cancel + 2
        while Path(f"/proc/{active_pid}").exists():
            if time.perf_counter() >= deadline:
                raise RuntimeError("Disconnected worker was not reaped")
            time.sleep(0.001)
        reap_ms = (time.perf_counter() - active_cancel) * 1000
        if result.result(timeout=5)["stage"] != "completed":
            raise RuntimeError("Replacement was not served")
        if any(terminal(response)["stage"] != "completed" for _, response in queued[1:]):
            raise RuntimeError("A remaining queued request did not complete")
        observed = [json.loads(line)[1] for line in entered.read_text(encoding="utf-8").splitlines()]
        if sorted(observed) != ["hold", "queued-1", "queued-2", "queued-3", "replacement"]:
            raise RuntimeError(f"Unexpected worker invocations: {observed}")
        return {
            "timeToSuccessfulReplacementProbeMs": (probe_start - start) * 1000,
            "activeWorkerReapedMs": reap_ms,
            "rejectedReplacementProbes": rejected_probes,
        }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--runs", type=int, choices=range(1, 51), default=10, metavar="1–50")
    args = parser.parse_args()
    if platform.system() != "Linux" or not Path("/proc/self/status").exists():
        parser.error("this benchmark checks worker cleanup in Linux procfs")
    binary = args.binary.resolve()
    with tempfile.TemporaryDirectory(prefix="tinydot-cancel-bench-") as directory:
        root = Path(directory)
        worker = root / "worker"
        worker.write_text(f"#!{sys.executable}\n" + WORKER, encoding="utf-8")
        worker.chmod(0o700)
        env = {**os.environ, "TINYDOT_HOME": directory, "TINYDOT_LLAMA": str(worker)}
        env.pop("TINYDOT_LLAMA_SERVER", None)
        data = b"GGUF"
        blob = root / "fixture.gguf"
        blob.write_bytes(data)
        manifest = root / "fixture.json"
        manifest.write_text(json.dumps({
            "schemaVersion": 1, "id": "cancel-fixture", "name": "Cancellation fixture",
            "publisher": "TinyDot", "architecture": "llama", "task": "text-generation", "backend": "llama.cpp",
            "license": "Apache-2.0", "quantization": "F32",
            "artifact": {"format": "gguf", "bytes": len(data), "sha256": hashlib.sha256(data).hexdigest()},
        }), encoding="utf-8")
        subprocess.run([binary, "import", manifest, blob], env=env, check=True, timeout=10)
        samples = [sample(binary, env, root / "entered") for _ in range(args.runs)]
    print(json.dumps({
        "platform": platform.platform(),
        "median": {key: round(statistics.median(item[key] for item in samples), 3) for key in samples[0]},
        "max": {key: round(max(item[key] for item in samples), 3) for key in samples[0]},
        "samples": samples,
    }, indent=2))


if __name__ == "__main__":
    main()
