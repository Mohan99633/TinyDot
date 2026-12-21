"""Exercise an extracted Linux release with real CPU chat, then reuse its cache."""

import argparse
import http.client
import json
import os
from pathlib import Path
import signal
import socket
import subprocess
import tempfile
import time


MODELS = {
    "tiny": "smollm2-135m-instruct:q4_0",
    "small": "smollm2-360m-instruct:q4_k_m",
    "qwen": "qwen2.5-0.5b-instruct:q4_k_m",
    "coder": "qwen2.5-coder-0.5b-instruct:q4_k_m",
}


def request(port, path, body=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=130 if body else 2)
    try:
        if body:
            conn.request("POST", path, json.dumps(body), {"Content-Type": "application/json"})
        else:
            conn.request("GET", path)
        response = conn.getresponse()
        if response.status != 200:
            raise RuntimeError(f"{path} returned HTTP {response.status}")
        return json.loads(response.read())
    finally:
        conn.close()


def check(root, env, preset):
    model = MODELS[preset]
    with socket.socket() as sock:
        sock.bind(("127.0.0.1", 0))
        port = sock.getsockname()[1]
    args = ["bash", root / "quickstart.sh"]
    if preset != "tiny":
        args.append(preset)
    with subprocess.Popen(args, env={**env, "TINYDOT_PORT": str(port)}, start_new_session=True) as process:
        try:
            deadline = time.monotonic() + 480
            while time.monotonic() < deadline:
                if process.poll() is not None:
                    raise RuntimeError(f"Quick start exited with status {process.returncode}")
                try:
                    health = request(port, "/api/v1/health")
                    break
                except OSError:
                    time.sleep(0.25)
            else:
                raise RuntimeError("Quick start timed out")
            if not health["inferenceAvailable"]:
                raise RuntimeError("CPU worker unavailable")
            result = request(port, "/v1/chat/completions", {
                "model": model, "max_tokens": 48,
                "messages": [{"role": "user", "content": "Write a Python function to add two numbers."}],
            })
            if result["model"] != model or not result["choices"][0]["message"]["content"].strip():
                raise RuntimeError("Missing chat output or incorrect model identity")
            estimate = json.loads(subprocess.check_output([root / "tinydot", "estimate", model], env=env))
            if preset in ("qwen", "coder") and estimate.get("attentionCacheBytes") != 24 << 20:
                raise RuntimeError(f"Unexpected Qwen2 attention estimate: {estimate}")
            print(f"Verified {model} on {health['version']} with {estimate.get('attentionCacheBytes')} KV bytes")
        finally:
            if process.poll() is None:
                os.killpg(process.pid, signal.SIGINT)
                try:
                    process.wait(timeout=10)
                except subprocess.TimeoutExpired:
                    os.killpg(process.pid, signal.SIGKILL)
                    raise


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("directory", type=Path)
    parser.add_argument("preset", choices=MODELS)
    args = parser.parse_args()
    with tempfile.TemporaryDirectory(prefix="tinydot-quick-") as folder:
        env = {key: value for key, value in os.environ.items() if not key.startswith("TINYDOT_")}
        env.update(TINYDOT_HOME=folder + "/store", XDG_CACHE_HOME=folder + "/cache")
        check(args.directory.resolve(), env, args.preset)
        # An uncached HTTPS fetch on the second run must fail.
        env.update(HTTPS_PROXY="http://127.0.0.1:1", https_proxy="http://127.0.0.1:1",
                   NO_PROXY="", no_proxy="")
        check(args.directory.resolve(), env, args.preset)


if __name__ == "__main__":
    main()
