"""Verify local BGE embeddings against a fresh TinyDot store."""

import argparse
import base64
import hashlib
import http.client
import json
import math
import os
from pathlib import Path
import platform
import socket
import struct
import subprocess
import tempfile
import time

COMPASS = "A compass points toward magnetic north.\nUse it to find your heading."
BATCH = ["Bread dough rises with yeast.", COMPASS]

def request(port, path, payload=None):
    client = http.client.HTTPConnection("127.0.0.1", port, timeout=130 if payload else 1)
    try:
        if payload is None:
            client.request("GET", path)
        else:
            client.request("POST", path, json.dumps(payload), {"Content-Type": "application/json"})
        with client.getresponse() as response:
            if response.status != 200:
                raise RuntimeError(f"{path} returned HTTP {response.status}")
            return json.loads(response.read(1 << 20))
    finally:
        client.close()


def embed(port, model, inputs, count, encoding="float"):
    result = request(port, "/v1/embeddings", {"model": model, "input": inputs, "encoding_format": encoding})
    if result["object"] != "list" or result["model"] != model or len(result["data"]) != count:
        raise RuntimeError("Unexpected embedding response envelope")
    vectors = []
    for index, item in enumerate(result["data"]):
        vector = item["embedding"]
        if encoding == "base64":
            raw = base64.b64decode(vector, validate=True)
            if len(raw) != 384 * 4:
                raise RuntimeError("Expected one little-endian float32 per BGE vector component")
            vector = struct.unpack("<384f", raw)
        if item["object"] != "embedding" or item["index"] != index or len(vector) != 384:
            raise RuntimeError("Expected ordered 384-dimensional BGE vectors")
        if not math.isclose(sum(value * value for value in vector), 1, abs_tol=1e-3):
            raise RuntimeError("Embedding is not L2 normalized")
        vectors.append(vector)
    return vectors


def check_vectors(port, model):
    single, = embed(port, model, COMPASS, 1)
    different, repeated = embed(port, model, BATCH, 2)
    encoded = embed(port, model, BATCH, 2, encoding="base64")

    def similarity(a, b):
        return math.fsum(x * y for x, y in zip(a, b))

    if similarity(single, repeated) < 0.999 or similarity(single, different) > 0.99:
        raise RuntimeError("Expected repeated text to match across batches and different text to differ")
    for vector, decoded in zip((different, repeated), encoded):
        if any(not math.isclose(a, b, abs_tol=1e-5) for a, b in zip(vector, decoded)):
            raise RuntimeError("Base64 and float responses differ for the same input")


def verify(binary, manifest_path, local_artifact, rounds):
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    artifact = manifest["artifact"]
    model = manifest["id"]
    with tempfile.TemporaryDirectory(prefix="tinydot-embedding-check-") as store:
        env = {**os.environ, "TINYDOT_HOME": store}
        env.pop("TINYDOT_LLAMA_SERVER", None)
        args = ["pull", manifest_path] if local_artifact is None else ["import", manifest_path, local_artifact]
        subprocess.run([binary, *args], env=env, check=True, timeout=600)
        blob = Path(store) / "blobs" / "sha256" / artifact["sha256"]
        with blob.open("rb") as source:
            digest = hashlib.file_digest(source, "sha256").hexdigest()
        if digest != artifact["sha256"] or blob.stat().st_size != artifact["bytes"]:
            raise RuntimeError("Embedded model artifact did not match its manifest")
        with socket.socket() as listener:
            listener.bind(("127.0.0.1", 0))
            port = listener.getsockname()[1]
        with subprocess.Popen([binary, "serve", "--port", str(port)], env=env) as daemon:
            try:
                deadline = time.monotonic() + 8
                while time.monotonic() < deadline and daemon.poll() is None:
                    try:
                        health = request(port, "/api/v1/health")
                        break
                    except OSError:
                        time.sleep(0.05)
                else:
                    raise RuntimeError("TinyDot did not become ready")
                if not health["embeddingsAvailable"]:
                    raise RuntimeError("Configure the pinned worker via TINYDOT_LLAMA_EMBEDDING")
                for round_number in range(1, rounds + 1):
                    try:
                        check_vectors(port, model)
                    except (ValueError, RuntimeError) as error:
                        raise RuntimeError(f"round {round_number}: {error}") from error
            finally:
                daemon.terminate()
                try:
                    daemon.wait(timeout=6)
                except subprocess.TimeoutExpired:
                    daemon.kill()
                    daemon.wait()
    return {"model": model, "revision": manifest.get("revision"), "sha256": digest, "bytes": artifact["bytes"],
            "platform": platform.system(), "architecture": platform.machine(), "dimensions": 384,
            "singleAndBatchPassed": True, "base64MatchesFloat": True,
            "rounds": rounds,
            "installation": "download" if local_artifact is None else "local import"}


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--local-artifact", type=Path)
    parser.add_argument("--rounds", type=int, choices=range(1, 33), default=1)
    args = parser.parse_args()
    try:
        print(json.dumps(verify(args.binary.resolve(), args.manifest.resolve(), args.local_artifact,
                                args.rounds), indent=2))
    except (OSError, ValueError, KeyError, TypeError, RuntimeError, subprocess.SubprocessError) as error:
        parser.exit(1, f"Embedding verification failed: {error}\n")


if __name__ == "__main__":
    main()
