import hashlib
import io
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
import wave
from test_vision_web import PNG


BINARY = os.getenv("TINYDOT_TEST_BINARY")
CHROMIUM = os.getenv("TINYDOT_TEST_CHROMIUM")


@unittest.skipUnless(BINARY and CHROMIUM, "configure the Linux Chromium smoke test")
class PipelinesWebTests(unittest.TestCase):
    def test_create_cancel_retry_export_and_delete(self):
        from playwright.sync_api import expect, sync_playwright

        with tempfile.TemporaryDirectory(prefix="tinydot-pipelines-web-") as directory:
            root = Path(directory)
            env = self.prepare_store(root)
            with socket.socket() as listener:
                listener.bind(("127.0.0.1", 0))
                port = listener.getsockname()[1]
            base = f"http://127.0.0.1:{port}"
            with subprocess.Popen([BINARY, "serve", "--port", str(port)], env=env) as runtime:
                try:
                    deadline = time.monotonic() + 10
                    while time.monotonic() < deadline:
                        self.assertIsNone(runtime.poll())
                        try:
                            with urllib.request.urlopen(base + "/api/v1/health", timeout=1):
                                break
                        except urllib.error.URLError:
                            time.sleep(0.05)
                    else:
                        self.fail("runtime did not start")
                    with sync_playwright() as playwright:
                        browser = playwright.chromium.launch(executable_path=CHROMIUM)
                        try:
                            page = browser.new_page(viewport={"width": 1280, "height": 900})
                            self.check_workflow(page, root, base, expect)
                        finally:
                            browser.close()
                finally:
                    runtime.terminate()
                    runtime.wait(timeout=10)

    def check_workflow(self, page, root, base, expect):
        page.goto(base)
        page.get_by_text("Runtime online", exact=True).wait_for()
        navigation = page.get_by_role("button", name="Pipelines", exact=True)
        navigation.click()
        expect(page.get_by_text("Create or import a pipeline to rank passages by relevance.")).to_be_visible()
        page.get_by_role("textbox", name="Pipeline ID").fill("docs-1")
        expect(page.get_by_role("combobox", name="Embedding model")).to_have_value("fixture-embed")
        expect(page.get_by_role("combobox", name="Reranking model")).to_have_value("fixture-rank")
        page.get_by_role("combobox", name="Answer model").select_option("fixture-answer")
        page.get_by_role("button", name="Save pipeline").click()
        expect(page.get_by_role("combobox", name="Saved pipeline")).to_have_value("docs-1")

        page.get_by_role("textbox", name="Query").fill("compass")
        page.get_by_role("textbox", name="Passages").fill("Dough rises.\nA compass points north.")
        requests = []
        page.on("request", lambda req: requests.append(req) if req.url.endswith("/pipelines/docs-1/run") else None)
        run = page.get_by_role("button", name="Run pipeline")
        run.click()
        marker = root / "worker-started"
        deadline = time.monotonic() + 10
        while not marker.exists() and time.monotonic() < deadline:
            page.wait_for_timeout(50)
        self.assertTrue(marker.exists(), "embedding worker did not start")
        page.get_by_role("button", name="Cancel run").click()
        expect(page.get_by_text("Pipeline run canceled.")).to_be_visible()
        self.assertEqual(len(requests), 1)

        page.set_viewport_size({"width": 390, "height": 844})
        self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
        run.click()
        heading = page.get_by_role("heading", name="Ranked passages")
        expect(heading).to_be_visible()
        expect(page.locator(".pipeline-results li").first).to_contain_text("A compass points north.")
        expect(page.get_by_text("A compass points north [2].", exact=True)).to_be_visible()
        expect(page.get_by_text("Cited passages 2", exact=True)).to_be_visible()
        self.assertEqual(len(requests), 2)

        page.get_by_label("Input source").select_option("scans")
        page.get_by_label("Scanned pages", exact=True).set_input_files([
            {"name": "bread.png", "mimeType": "image/png", "buffer": PNG + b"bread"},
            {"name": "compass.png", "mimeType": "image/png", "buffer": PNG + b"compass"},
        ])
        scans = []
        page.on("request", lambda req: scans.append(req) if req.url.endswith("/pipelines/docs-1/scan") else None)
        run.click()
        marker = root / "ocr-started"
        deadline = time.monotonic() + 10
        while not marker.exists() and time.monotonic() < deadline:
            page.wait_for_timeout(50)
        self.assertTrue(marker.exists(), "OCR worker did not start")
        page.get_by_role("button", name="Cancel run").click()
        expect(page.get_by_text("Pipeline run canceled.")).to_be_visible()
        deadline = time.monotonic() + 10
        pid = int(marker.read_text())
        while Path(f"/proc/{pid}").exists() and time.monotonic() < deadline:
            page.wait_for_timeout(50)
        self.assertFalse(Path(f"/proc/{pid}").exists(), "canceled OCR worker is still running")
        self.assertEqual(len(scans), 1)
        run.click()
        expect(page.get_by_role("heading", name="Ranked pages")).to_be_visible()
        expect(page.locator(".pipeline-results li").first).to_contain_text("Page 2 · compass.png")
        expect(page.locator(".pipeline-results li").first).to_contain_text("A compass points north.")
        expect(page.get_by_text("Cited pages 2", exact=True)).to_be_visible()
        self.assertEqual(len(scans), 2)
        page.get_by_label("Input source").select_option("voice")
        expect(run).to_be_disabled()
        recording = io.BytesIO()
        with wave.open(recording, "wb") as audio:
            audio.setparams((1, 2, 16000, 0, "NONE", "not compressed"))
            audio.writeframes(bytes(3200))
        page.get_by_label("Query recording", exact=True).set_input_files({
            "name": "query.wav", "mimeType": "audio/wav", "buffer": recording.getvalue(),
        })
        with page.expect_response(lambda response: response.url.endswith("/pipelines/docs-1/voice")) as voice:
            run.click()
        self.assertEqual(voice.value.status, 200)
        self.assertEqual(voice.value.json()["query"], "compass")
        expect(page.get_by_role("heading", name="Transcribed query")).to_be_visible()
        expect(page.locator(".pipeline-results li").first).to_contain_text("A compass points north.")
        expect(page.get_by_text("Cited passages 2", exact=True)).to_be_visible()
        with page.expect_download() as transfer:
            page.get_by_role("link", name="Export JSON").click()
        definition = json.loads(Path(transfer.value.path()).read_text())
        self.assertEqual(definition["id"], "docs-1")
        self.assertEqual(definition["candidateCount"], 8)
        self.assertEqual(definition["answerModel"], "fixture-answer")
        self.assertNotIn("query", definition)
        self.assertNotIn("documents", definition)
        self.assertNotIn("audio", definition)

        page.reload()
        navigation.click()
        expect(page.get_by_role("combobox", name="Saved pipeline")).to_have_value("docs-1")
        expect(page.get_by_role("textbox", name="Query")).to_have_value("")
        page.get_by_role("button", name="Delete", exact=True).click()
        page.get_by_role("button", name="Confirm delete").click()
        expect(page.get_by_text("Create or import a pipeline to rank passages by relevance.")).to_be_visible()

        def choose_file(data):
            if isinstance(data, dict):
                data = json.dumps(data).encode()
            page.get_by_label("Definition file").set_input_files({
                "name": "definition.json", "mimeType": "application/json", "buffer": data,
            })

        import_button = page.get_by_role("button", name="Import JSON")
        choose_file(b"x" * 4097)
        expect(import_button).to_be_disabled()
        choose_file(b"{invalid")
        import_button.click()
        expect(page.get_by_text("expected one pipeline definition")).to_be_visible()
        choose_file(definition)
        import_button.click()
        expect(page.get_by_text("Imported docs-1.")).to_be_visible()
        expect(page.get_by_role("combobox", name="Saved pipeline")).to_have_value("docs-1")

        choose_file(dict(definition, candidateCount=4))
        import_button.click()
        expect(page.get_by_text("pipeline ID already has a different definition")).to_be_visible()
        with page.expect_download() as unchanged:
            page.get_by_role("link", name="Export JSON").click()
        self.assertEqual(json.loads(Path(unchanged.value.path()).read_text()), definition)

        pending = dict(definition, id="pending-models", embeddingModel="missing-embed", answerModel="missing-answer")
        choose_file(pending)
        import_button.click()
        expect(page.get_by_text("Imported pending-models.")).to_be_visible()
        expect(page.get_by_text("Model missing", exact=True)).to_have_count(2)
        expect(page.get_by_text("missing-embed", exact=True)).to_be_visible()
        expect(page.get_by_text("missing-answer", exact=True)).to_be_visible()
        page.get_by_role("textbox", name="Query").fill("compass")
        page.get_by_role("textbox", name="Passages").fill("A compass points north.")
        expect(run).to_be_disabled()
        page.get_by_role("button", name="Open model inventory").click()
        expect(page.get_by_role("heading", name="Model inventory")).to_be_visible()

    def prepare_store(self, root):
        worker = root / "pipeline-fixture-worker"
        worker.write_text(
            "#!/usr/bin/python3\n"
            "import pathlib, sys, time\n"
            "args = sys.argv[1:]\n"
            "assert '--offline' in args\n"
            "if '--pooling' not in args:\n"
            "    prompt = pathlib.Path(args[args.index('-f')+1]).read_text()\n"
            "    assert '[2]\\nA compass points north.' in prompt\n"
            "    assert 'citation ::=' in args[args.index('--grammar')+1]\n"
            "    print('A compass points north [2].')\n"
            "elif args[args.index('--pooling')+1] == 'cls':\n"
            f"    marker = pathlib.Path({str(root / 'worker-started')!r})\n"
            "    if not marker.exists():\n"
            "        marker.touch()\n"
            "        time.sleep(30)\n"
            "    print('[[1,0],[0,1],[1,0]]')\n"
            "else:\n"
            "    print('0.8\\n0.1')\n"
        )
        worker.chmod(0o700)
        ocr = root / "ocr-fixture-worker"
        ocr.write_text(
            "#!/usr/bin/python3\n"
            "import os, pathlib, sys, time\n"
            "page = sys.stdin.buffer.read()\n"
            "assert page.startswith(b'\\x89PNG')\n"
            f"marker = pathlib.Path({str(root / 'ocr-started')!r})\n"
            "if not marker.exists():\n"
            "    temporary = marker.with_suffix('.tmp')\n"
            "    temporary.write_text(str(os.getpid()))\n"
            "    temporary.rename(marker)\n"
            "    time.sleep(30)\n"
            "print('Dough rises.' if page.endswith(b'bread') else 'A compass points north.')\n"
        )
        ocr.chmod(0o700)
        stt = root / "stt-fixture-worker"
        stt.write_text(
            "#!/usr/bin/python3\n"
            "import sys\n"
            "assert sys.argv[-2] == 'pocketsphinx'\n"
            "assert sys.stdin.buffer.read().startswith(b'RIFF')\n"
            "print('{\"text\":\"compass\"}')\n"
        )
        stt.chmod(0o700)
        env = dict(os.environ, TINYDOT_HOME=str(root / "store"), TINYDOT_LLAMA_EMBEDDING=str(worker),
                   TINYDOT_LLAMA=str(worker), TINYDOT_TESSERACT=str(ocr), TINYDOT_STT_PYTHON=str(stt))
        for name, task, arch in (("fixture-embed", "embeddings", "bert"), ("fixture-rank", "reranking", "jina-bert-v2"),
                                 ("fixture-answer", "text-generation", "llama")):
            payload = ("GGUF" + name).encode()
            artifact = root / (name + ".gguf")
            artifact.write_bytes(payload)
            manifest = root / (name + ".json")
            manifest.write_text(json.dumps({
                "schemaVersion": 1, "id": name, "name": name, "publisher": "Fixture",
                "architecture": arch, "task": task, "backend": "llama.cpp",
                "license": "Apache-2.0", "quantization": "fixture",
                **({"chatTemplate": "chatml"} if task == "text-generation" else {}),
                "artifact": {"format": "gguf", "bytes": len(payload), "sha256": hashlib.sha256(payload).hexdigest()},
            }))
            subprocess.run([BINARY, "import", manifest, artifact], env=env, check=True)
        return env
