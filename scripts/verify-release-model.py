"""Verify a pinned TinyDot model from a fresh store through the CLI and chat API."""

import argparse
import hashlib
import http.client
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time


def request(port, path, payload=None):
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=130 if payload else 1)
    try:
        if payload is None:
            conn.request("GET", path)
        else:
            conn.request("POST", path, json.dumps(payload), {"Content-Type": "application/json"})
        response = conn.getresponse()
        body = response.read(1 << 20)
        if response.status != 200:
            raise RuntimeError(f"{path} returned HTTP {response.status}")
        return body
    finally:
        conn.close()


def check_chat(binary, env, model):
    with socket.socket() as listener:
        listener.bind(("127.0.0.1", 0))
        port = listener.getsockname()[1]
    with subprocess.Popen([binary, "serve", "--port", str(port)], env=env) as server:
        try:
            deadline = time.monotonic() + 8
            while time.monotonic() < deadline:
                if server.poll() is not None:
                    raise RuntimeError(f"TinyDot exited with status {server.returncode}")
                try:
                    health = json.loads(request(port, "/api/v1/health"))
                    break
                except OSError:
                    time.sleep(0.05)
            else:
                raise RuntimeError("TinyDot did not become ready")
            if not health["inferenceAvailable"]:
                raise RuntimeError("Configure a compatible llama-completion via TINYDOT_LLAMA")
            if b"<title>TinyDot</title>" not in request(port, "/"):
                raise RuntimeError("The TinyDot Web UI was unavailable")
            answer = json.loads(request(port, "/v1/chat/completions", {
                "model": model,
                "messages": [{"role": "user", "content": "Explain how a compass works."}],
                "max_tokens": 48,
            }))
            choice = answer["choices"][0]
            if answer["model"] != model or not choice["message"]["content"].strip():
                raise RuntimeError("The chat API did not return a reply from the installed model")
            return health["version"], choice["finish_reason"]
        finally:
            server.terminate()
            try:
                server.wait(timeout=6)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()


def verify(binary, manifest_path, local_artifact):
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    model = manifest["id"]
    artifact = manifest["artifact"]
    with tempfile.TemporaryDirectory(prefix="tinydot-release-model-") as directory:
        env = {**os.environ, "TINYDOT_HOME": directory}
        env.pop("TINYDOT_LLAMA_SERVER", None)
        if local_artifact is None:
            install = ["pull", manifest_path]
        else:
            install = ["import", manifest_path, local_artifact]
        subprocess.run([binary, *install], env=env, check=True, timeout=600)
        blob = Path(directory) / "blobs" / "sha256" / artifact["sha256"]
        with blob.open("rb") as source:
            digest = hashlib.file_digest(source, "sha256").hexdigest()
        if digest != artifact["sha256"] or blob.stat().st_size != artifact["bytes"]:
            raise RuntimeError("The installed artifact did not match the manifest")
        text = subprocess.check_output(
            [binary, "run", "--max-tokens", "48", model, "Explain how a compass works."],
            env=env, timeout=130, text=True,
        )
        if not text.strip():
            raise RuntimeError("The CLI returned no model output")
        version, reason = check_chat(binary, env, model)
    return {
        "version": version,
        "model": model,
        "revision": manifest.get("revision"),
        "installation": "download" if local_artifact is None else "local import",
        "verifiedArtifactBytes": artifact["bytes"],
        "verifiedSHA256": digest,
        "cliResponseCharacters": len(text.strip()),
        "chatFinishReason": reason,
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--local-artifact", type=Path, help="import a supplied file to verify inference only")
    args = parser.parse_args()
    try:
        result = verify(args.binary.resolve(), args.manifest.resolve(), args.local_artifact)
    except (OSError, ValueError, KeyError, IndexError, RuntimeError, subprocess.SubprocessError) as error:
        parser.exit(1, f"Release model check failed: {error}\n")
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
