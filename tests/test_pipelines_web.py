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
    speech_model = "espeak-ng"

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
        page.add_init_script("""(() => {
            const revoke = URL.revokeObjectURL.bind(URL)
            window.revokedAudioURLs = []
            URL.revokeObjectURL = url => {
                window.revokedAudioURLs.push(url)
                revoke(url)
            }
        })()""")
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
        read_aloud = page.get_by_role("button", name="Read aloud")
        audio = page.locator('audio[aria-label="Answer audio"]')
        expect(audio).to_have_count(0)
        speech_path = "**/api/v1/audio/speech"
        pending_audio = []
        page.route(speech_path, lambda route: pending_audio.append(route))
        with page.expect_request(lambda request: request.url.endswith("/api/v1/audio/speech")):
            read_aloud.click()
        page.get_by_role("button", name="Cancel audio").click()
        expect(page.get_by_text("Synthesis canceled.")).to_be_visible()
        expect(audio).to_have_count(0)
        pending_audio[0].abort()
        page.unroute(speech_path)
        page.route(speech_path, lambda route: route.fulfill(status=503, json={"error": "Speech worker unavailable."}))
        read_aloud.click()
        expect(page.get_by_text("Speech worker unavailable.")).to_be_visible()
        expect(page.get_by_text("Cited passages 2", exact=True)).to_be_visible()
        page.unroute(speech_path)
        with page.expect_response(lambda response: response.url.endswith("/api/v1/audio/speech")) as speech:
            read_aloud.click()
        self.assertEqual(speech.value.status, 200)
        self.assertEqual(speech.value.request.post_data_json, {
            "text": "A compass points north.", "model": self.speech_model, "format": "wav",
        })
        expect(audio).to_be_visible()
        expect(audio).to_have_js_property("readyState", 4)
        blob_url = audio.get_attribute("src")
        (root / "abstain").touch()
        run.click()
        expect(page.get_by_text("The model reported insufficient context.")).to_be_visible()
        expect(read_aloud).to_have_count(0)
        expect(audio).to_have_count(0)
        self.assertTrue(page.evaluate("url => window.revokedAudioURLs.includes(url)", blob_url))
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
        pipeline_id = page.get_by_role("textbox", name="Pipeline ID")
        limit = page.get_by_role("spinbutton", name="Shortlist size")
        save = page.get_by_role("button", name="Save pipeline")
        duplicate = page.get_by_role("button", name="Duplicate", exact=True)
        pipeline_id.fill("draft")
        limit.fill("6")
        duplicate.click()
        expect(pipeline_id).to_be_focused()
        expect(limit).to_have_value("8")
        expect(page.get_by_label("Embedding model")).to_have_value("missing-embed")
        expect(page.get_by_label("Answer model")).to_have_value("missing-answer")
        pipeline_id.fill("copy")
        expect(save).to_be_disabled()
        page.get_by_role("button", name="Cancel copy").click()
        expect(pipeline_id).to_have_value("draft")
        expect(limit).to_have_value("6")
        duplicate.click()
        page.get_by_label("Embedding model").select_option("fixture-embed")
        page.get_by_label("Answer model").select_option("fixture-answer")
        pipeline_id.fill("docs-1")
        expect(save).to_be_disabled()
        expect(page.get_by_text("This ID is already in use. Choose a new pipeline ID.")).to_be_visible()
        pipeline_id.fill("copy")
        limit.fill("5")
        with page.expect_request(lambda req: req.method == "POST" and req.url.endswith("/api/v1/pipelines")) as copied:
            save.click()
        self.assertEqual(copied.value.post_data_json, dict(definition, id="copy", candidateCount=5))
        saved = page.get_by_role("combobox", name="Saved pipeline")
        expect(saved).to_have_value("copy")
        expect(pipeline_id).to_have_value("draft")
        expect(limit).to_have_value("6")
        self.assertTrue(page.evaluate("document.documentElement.scrollWidth <= innerWidth"))
        edit = page.get_by_role("button", name="Edit", exact=True)
        apply = page.get_by_role("button", name="Save changes", exact=True)
        edit.click()
        expect(pipeline_id).to_have_attribute("readonly", "")
        expect(limit).to_have_value("5")
        limit.fill("4")
        page.get_by_label("Answer model").select_option("")
        with page.expect_response("**/api/v1/pipelines/copy") as updated:
            apply.click()
        self.assertEqual(updated.value.status, 200)
        current = dict(definition, id="copy", candidateCount=4)
        del current["answerModel"]
        self.assertEqual(updated.value.json(), current)
        expect(pipeline_id).to_have_value("draft")
        edit.click()
        expect(limit).to_have_value("4")
        expect(page.get_by_label("Answer model")).to_have_value("")
        limit.fill("7")
        newer = dict(current, candidateCount=9)
        other = page.request.put(base + "/api/v1/pipelines/copy", data={"expected": current, "definition": newer})
        self.assertEqual(other.status, 200)
        apply.click()
        expect(page.get_by_text("This pipeline changed or was deleted.", exact=False)).to_be_visible()
        expect(limit).to_have_value("7")
        page.get_by_role("button", name="Keep as copy").click()
        pipeline_id.fill("recovered")
        save.click()
        expect(saved).to_have_value("recovered")
        self.assertEqual(page.request.get(base + "/api/v1/pipelines/recovered").json(), dict(current, id="recovered", candidateCount=7))
        self.assertEqual(page.request.get(base + "/api/v1/pipelines/copy").json(), newer)
        saved.select_option("copy")
        edit.click()
        expect(limit).to_have_value("9")
        page.get_by_role("button", name="Cancel edit").click()
        expect(pipeline_id).to_have_value("draft")
        saved.select_option("pending-models")
        with page.expect_download() as original:
            page.get_by_role("link", name="Export JSON").click()
        self.assertEqual(json.loads(Path(original.value.path()).read_text()), pending)
        page.get_by_role("button", name="Open model inventory").click()
        expect(page.get_by_role("heading", name="Model inventory")).to_be_visible()

        page.get_by_role("button", name="Speech", exact=True).click()
        page.get_by_role("textbox", name="Text").fill("A compass points north.")
        page.get_by_role("button", name="Synthesize", exact=True).click()
        expect(page.locator('audio[aria-label="Synthesized speech"]')).to_be_visible()
        expect(page.get_by_role("link", name="Download WAV")).to_be_visible()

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
            f"    abstain = pathlib.Path({str(root / 'abstain')!r})\n"
            "    print('Insufficient context.' if abstain.exists() else 'A compass points north [2].')\n"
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
        tts = root / "tts-fixture-worker"
        tts.write_text(
            "#!/usr/bin/python3\n"
            "import sys, wave\n"
            "assert sys.stdin.read() == 'A compass points north.'\n"
            "with wave.open(sys.argv[sys.argv.index('-w')+1], 'wb') as audio:\n"
            "    audio.setparams((1, 2, 16000, 0, 'NONE', 'not compressed'))\n"
            "    audio.writeframes(bytes(3200))\n"
        )
        tts.chmod(0o700)
        env = dict(os.environ, TINYDOT_HOME=str(root / "store"), TINYDOT_LLAMA_EMBEDDING=str(worker),
                   TINYDOT_LLAMA=str(worker), TINYDOT_TESSERACT=str(ocr), TINYDOT_STT_PYTHON=str(stt),
                   TINYDOT_ESPEAK=str(tts))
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
