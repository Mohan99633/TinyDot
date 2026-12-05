"""Measure the Linux TinyDot control plane with an empty model store."""

import argparse
import json
import os
from pathlib import Path
import platform
import socket
import statistics
import subprocess
import tempfile
import time
import urllib.error
import urllib.request


def sample(binary):
    with socket.socket() as peer:
        peer.bind(("127.0.0.1", 0))
        port = peer.getsockname()[1]
    with tempfile.TemporaryDirectory(prefix="tinydot-bench-") as directory:
        env = {**os.environ, "TINYDOT_HOME": directory, "TINYDOT_LLAMA": "missing-benchmark-worker"}
        start = time.perf_counter()
        with subprocess.Popen(
            [binary, "serve", "--port", str(port)],
            env=env,
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        ) as service:
            try:
                opener = urllib.request.build_opener(urllib.request.ProxyHandler({}))
                endpoint = f"http://127.0.0.1:{port}/api/v1/health"
                while time.perf_counter() - start < 3:
                    if service.poll() is not None:
                        raise RuntimeError(f"runtime exited with {service.returncode}")
                    try:
                        with opener.open(endpoint, timeout=0.2) as reply:
                            health = json.load(reply)
                        if health["status"] != "ready" or health["inferenceAvailable"]:
                            raise RuntimeError("unexpected runtime health")
                        break
                    except urllib.error.URLError:
                        time.sleep(0.005)
                else:
                    raise RuntimeError("runtime did not become ready")
                elapsed = (time.perf_counter() - start) * 1000
                time.sleep(0.25)
                status = Path(f"/proc/{service.pid}/status").read_text()
                rss = next(int(line.split()[1]) for line in status.splitlines() if line.startswith("VmRSS:"))
                return elapsed, rss
            finally:
                service.terminate()
                try:
                    service.wait(timeout=3)
                except subprocess.TimeoutExpired:
                    service.kill()
                    service.wait()


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("--runs", type=int, default=5, choices=range(1, 51), metavar="1–50")
    args = parser.parse_args()
    if platform.system() != "Linux":
        parser.error("this benchmark reads Linux /proc status")
    binary = args.binary.resolve()
    samples = [sample(binary) for _ in range(args.runs)]
    print(json.dumps({
        "platform": platform.platform(),
        "binaryBytes": binary.stat().st_size,
        "runs": args.runs,
        "readinessMedianMs": round(statistics.median(item[0] for item in samples), 2),
        "readinessMaxMs": round(max(item[0] for item in samples), 2),
        "idleRssMedianKiB": statistics.median(item[1] for item in samples),
        "idleRssMaxKiB": max(item[1] for item in samples),
    }, indent=2))


if __name__ == "__main__":
    main()
