import base64
import hashlib
import json
import os
from pathlib import Path
import socket
import subprocess
import tempfile
import time
import unittest
import urllib.error
import urllib.request


BINARY = os.getenv("TINYDOT_TEST_BINARY")
CHROMIUM = os.getenv("TINYDOT_TEST_CHROMIUM")
PNG = base64.b64decode("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+jRdsAAAAASUVORK5CYII=")


@unittest.skipUnless(BINARY and CHROMIUM, "set TINYDOT_TEST_BINARY and TINYDOT_TEST_CHROMIUM for the Linux browser smoke test")
class VisionWebTests(unittest.TestCase):
    def test_upload_cancel_and_retry(self):
        from playwright.sync_api import expect, sync_playwright

        with tempfile.TemporaryDirectory(prefix="tinydot-vision-web-") as directory:
            root = Path(directory)
            env = self.prepare_store(root)
            with socket.socket() as listener:
                listener.bind(("127.0.0.1", 0))
                port = listener.getsockname()[1]
            base_url = f"http://127.0.0.1:{port}"
            with subprocess.Popen([BINARY, "serve", "--port", str(port)], env=env) as runtime:
                try:
                    self.wait_for_runtime(base_url, runtime)
                    with sync_playwright() as playwright:
                        browser = playwright.chromium.launch(executable_path=CHROMIUM)
                        try:
                            page = browser.new_page(viewport={"width": 1280, "height": 900})
                            page.goto(base_url)
                            page.get_by_text("Runtime online", exact=True).wait_for()
                            page.get_by_role("button", name="Vision", exact=True).click()
                            expect(page.get_by_role("combobox", name="Vision model")).to_have_value("vision-fixture")
                            expect(page.locator("select option")).to_have_text(["Vision fixture"])
                            ask = page.get_by_role("button", name="Ask image")
                            expect(ask).to_be_disabled()
                            upload = page.locator('input[type="file"]')
                            upload.set_input_files({"name": "sample.txt", "mimeType": "text/plain", "buffer": PNG})
                            expect(page.get_by_text("Choose a nonempty PNG or JPEG up to 4 MiB.")).to_be_visible()
                            upload.set_input_files({"name": "sample.png", "mimeType": "image/png", "buffer": PNG})
                            question = page.get_by_role("textbox", name="Question")
                            question.fill("界" * 400)
                            expect(ask).to_be_disabled()
                            expect(page.get_by_text("Shorten the question to 1,024 UTF-8 bytes.")).to_be_visible()
                            question.fill("What color is this image?")
                            requests = []
                            page.on("request", lambda req: requests.append(req) if req.url.endswith("/api/v1/vision") else None)
                            ask.click()
                            marker = root / "started"
                            deadline = time.monotonic() + 10
                            while not marker.exists() and time.monotonic() < deadline:
                                page.wait_for_timeout(50)
                            self.assertTrue(marker.exists(), "worker did not start")
                            page.get_by_role("button", name="Cancel", exact=True).click()
                            expect(page.get_by_text("Image question canceled.")).to_be_visible()
                            worker_pid = int(marker.read_text())
                            deadline = time.monotonic() + 10
                            while Path(f"/proc/{worker_pid}").exists() and time.monotonic() < deadline:
                                page.wait_for_timeout(50)
                            self.assertFalse(Path(f"/proc/{worker_pid}").exists(), "canceled worker was not reaped")
                            self.assertEqual(len(requests), 1)
                            page.set_viewport_size({"width": 390, "height": 844})
                            self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
                            ask.click()
                            expect(page.get_by_text("Fixture answer: red.", exact=True)).to_be_visible()
                            self.assertEqual(len(requests), 2)
                        finally:
                            browser.close()
                finally:
                    runtime.terminate()
                    runtime.wait(timeout=10)

    def prepare_store(self, root):
        worker = root / "fixture-vision-worker"
        worker.write_text(
            "#!/usr/bin/python3\n"
            "import os, pathlib, sys, time\n"
            "args = sys.argv[1:]\n"
            "assert '--offline' in args\n"
            "assert pathlib.Path(args[args.index('--file') + 1]).read_text() == 'What color is this image?'\n"
            "assert pathlib.Path(args[args.index('--image') + 1]).read_bytes().startswith(b'\\x89PNG')\n"
            f"marker = pathlib.Path({str(root / 'started')!r})\n"
            "if not marker.exists():\n"
            "    marker.write_text(str(os.getpid()))\n"
            "    time.sleep(30)\n"
            "print('Fixture answer: red.')\n"
        )
        worker.chmod(0o700)
        env = dict(os.environ, TINYDOT_HOME=str(root / "store"), TINYDOT_LLAMA_MTMD=str(worker))
        model = {
            "schemaVersion": 1, "id": "vision-fixture", "name": "Vision fixture",
            "publisher": "Fixture", "architecture": "llama", "task": "vision-language",
            "backend": "llama.cpp", "license": "Apache-2.0", "quantization": "fixture",
        }
        artifacts = []
        for name in ("artifact", "projector"):
            payload = ("GGUF" + name).encode()
            path = root / (name + ".gguf")
            path.write_bytes(payload)
            artifacts.append(str(path))
            model[name] = {"format": "gguf", "sha256": hashlib.sha256(payload).hexdigest(), "bytes": len(payload)}
        manifest = root / "fixture.json"
        manifest.write_text(json.dumps(model))
        subprocess.run([BINARY, "import", str(manifest), *artifacts], env=env, check=True)
        model.update(id="text-fixture", name="Text fixture", task="text-generation")
        del model["projector"]
        manifest.write_text(json.dumps(model))
        subprocess.run([BINARY, "import", str(manifest), artifacts[0]], env=env, check=True)
        return env

    def wait_for_runtime(self, base_url, runtime):
        for _ in range(100):
            self.assertIsNone(runtime.poll(), "runtime exited before startup")
            try:
                with urllib.request.urlopen(base_url + "/api/v1/health", timeout=1) as response:
                    self.assertTrue(json.load(response)["visionAvailable"])
                    return
            except urllib.error.URLError:
                time.sleep(0.05)
        self.fail("runtime did not start")
