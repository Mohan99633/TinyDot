"""Verify a pinned TinyDot model from a fresh store through the CLI, chat API, and optional Web UI."""

import argparse
from contextlib import nullcontext
import hashlib
import http.client
import io
import json
import math
import os
from pathlib import Path
import platform
import socket
import subprocess
import tempfile
import time
import wave

RETRIEVAL_DOCUMENTS = [
    "Bread dough rises in a warm room.",
    "A compass needle aligns with the Earth's magnetic field and points north.",
    "Oceans cover most of the Earth.",
]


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


def check_web_chat(port, model, chromium):
    from playwright.sync_api import expect, sync_playwright

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=str(chromium), headless=True)
        try:
            page = browser.new_page()
            page.goto(f"http://127.0.0.1:{port}/")
            page.get_by_role("navigation").get_by_role("button", name="Chat", exact=True).click()
            page.locator(".chat-settings select").select_option(model)
            composer = page.get_by_role("textbox", name="Message", exact=True)
            composer.fill("Explain how a compass works.")
            page.get_by_role("button", name="Send", exact=True).click()
            expect(composer).to_have_value("", timeout=130_000)
            reply = page.locator('.chat-message[data-role="assistant"] p').last.inner_text().strip()
            if not reply:
                raise RuntimeError("The Web UI displayed an empty chat reply")
            return len(reply)
        finally:
            browser.close()


def check_chat_stream(port, model, cancel_after_text=False):
    request = {
        "model": model,
        "messages": [{"role": "user", "content": "Explain how a compass works."}],
        "max_tokens": 512 if cancel_after_text else 48,
        "stream": True,
    }
    conn = http.client.HTTPConnection("127.0.0.1", port, timeout=130)
    try:
        conn.request("POST", "/v1/chat/completions", json.dumps(request), {"Content-Type": "application/json"})
        with conn.getresponse() as response:
            if response.status != 200 or response.headers.get_content_type() != "text/event-stream":
                raise RuntimeError(f"Chat stream returned HTTP {response.status} without a valid event stream")
            characters = 0
            finished = False
            while line := response.readline(512 << 10):
                if not line.startswith(b"data:"):
                    continue
                payload = line[5:].strip()
                if payload == b"[DONE]":
                    if characters and finished:
                        return characters
                    break
                event = json.loads(payload)
                if "error" in event:
                    raise RuntimeError(f"Chat stream failed: {event['error']['message']}")
                choice = event["choices"][0]
                characters += len(choice["delta"].get("content", ""))
                if cancel_after_text and characters:
                    return characters
                finished = finished or choice["finish_reason"] is not None
            raise RuntimeError("Chat stream ended before a complete text reply")
    finally:
        conn.close()


def scan_pages(chromium):
    from playwright.sync_api import sync_playwright

    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=str(chromium), headless=True)
        try:
            page = browser.new_page()
            return page.evaluate("""documents => documents.map((text, index) => {
                const canvas = document.createElement('canvas');
                canvas.width = 2600;
                canvas.height = 280;
                const ctx = canvas.getContext('2d');
                ctx.fillStyle = '#fff';
                ctx.fillRect(0, 0, canvas.width, canvas.height);
                ctx.fillStyle = '#000';
                ctx.font = '56px sans-serif';
                ctx.fillText(text, 64, 140);
                const mediaType = index === 1 ? 'image/jpeg' : 'image/png';
                return {mediaType, image: canvas.toDataURL(mediaType, 0.98).split(',')[1]};
            })""", RETRIEVAL_DOCUMENTS)
        finally:
            browser.close()


def check_retrieval(port, model, embedding, reranker, scan_chromium=None):
    starter = Path(__file__).resolve().parents[1] / "examples" / "pipelines" / "reference.json"
    definition = json.loads(starter.read_text(encoding="utf-8"))
    # Keep the shipped stages and limits when verifying alternate pinned model sets.
    definition.update(embeddingModel=embedding, rerankingModel=reranker, answerModel=model)
    if json.loads(request(port, "/api/v1/pipelines", definition)) != definition:
        raise RuntimeError("Pipeline save did not preserve the model identities and limits")
    path = "/api/v1/pipelines/" + definition["id"]
    if json.loads(request(port, path)) != definition:
        raise RuntimeError("Saved pipeline could not be read back")
    query = "How does a compass find north?"
    result = json.loads(request(port, path + "/run", {"query": query, "documents": RETRIEVAL_DOCUMENTS}))
    report = check_retrieval_result(result, model, embedding, reranker)
    if scan_chromium is not None:
        scanned = json.loads(request(port, path + "/scan", {"query": query, "pages": scan_pages(scan_chromium)}))
        scanned_report = check_retrieval_result(scanned, model, embedding, reranker)
        documents = scanned["documents"]
        normalized = [" ".join(text.replace("’", "'").split()) for text in documents]
        if normalized != RETRIEVAL_DOCUMENTS:
            raise RuntimeError("OCR did not return the expected text in upload order")
        report["scanned"] = {**scanned_report, "pageCount": len(documents)}
    return report


def check_retrieval_result(result, model, embedding, reranker):
    matches = result["results"]
    if (result["embeddingModel"] != embedding or result["rerankingModel"] != reranker or len(matches) != 1 or
            matches[0]["index"] != 1 or not all(math.isfinite(matches[0][key]) for key in ("embeddingScore", "relevanceScore"))):
        raise RuntimeError("The saved pipeline did not rank the second passage first")
    answer = result["answer"]
    status = answer["status"]
    if answer["model"] != model:
        raise RuntimeError("The saved pipeline returned an unexpected answer model")
    if status == "cited":
        if answer["citations"] != [1] or not answer["text"].strip():
            raise RuntimeError("The answer did not cite the supplied second passage")
    elif status not in {"unverified", "insufficient_context"} or answer.get("text") or answer.get("citations"):
        raise RuntimeError("The answer stage returned an invalid uncited response")
    return {"topPassageIndex": matches[0]["index"], "answerStatus": status}


def voice_recording(raw_path):
    samples = raw_path.read_bytes()
    if hashlib.sha256(samples).hexdigest() != "f15c60ec54059d8b66e410d0064945a0b0a04ea56e1ddca1958e493c0cf70e71":
        raise RuntimeError("Unexpected PocketSphinx goforward recording checksum")
    recording = io.BytesIO()
    with wave.open(recording, "wb") as audio:
        audio.setparams((1, 2, 16000, 0, "NONE", "not compressed"))
        audio.writeframes(samples)
    return recording.getvalue()


def check_spoken_result(result, model, embedding, reranker):
    if result.get("query") != "go forward ten meters":
        raise RuntimeError("PocketSphinx did not return the expected transcript")
    return check_retrieval_result(result, model, embedding, reranker)


def check_spoken_pipeline(port, chromium, raw_path, model, embedding, reranker):
    from playwright.sync_api import expect, sync_playwright

    recording = voice_recording(raw_path)
    passage = "The robot must go forward ten meters along the marked path."
    with sync_playwright() as playwright:
        browser = playwright.chromium.launch(executable_path=str(chromium), headless=True)
        try:
            page = browser.new_page()
            page.add_init_script("""document.addEventListener('playing', event => {
                if (event.target.matches('audio[aria-label="Answer audio"]')) event.target.dataset.played = "yes"
            }, true)""")
            page.goto(f"http://127.0.0.1:{port}/")
            page.get_by_role("button", name="Pipelines", exact=True).click()
            expect(page.get_by_role("combobox", name="Saved pipeline")).to_have_value("reference")
            page.get_by_label("Input source").select_option("voice")
            page.get_by_label("Query recording", exact=True).set_input_files({
                "name": "goforward.wav", "mimeType": "audio/wav", "buffer": recording,
            })
            page.get_by_role("textbox", name="Passages").fill("Bread dough rises in a warm room.\n" + passage)
            with page.expect_response("**/pipelines/reference/voice", timeout=130_000) as voice:
                page.get_by_role("button", name="Run pipeline").click()
            if voice.value.status != 200:
                raise RuntimeError(f"Spoken retrieval returned HTTP {voice.value.status}")
            result = voice.value.json()
            report = check_spoken_result(result, model, embedding, reranker)
            expect(page.get_by_text(result["query"], exact=True)).to_be_visible()
            expect(page.locator(".pipeline-results li").first).to_contain_text(passage)
            playback_source = "voice"
            if report["answerStatus"] != "cited":
                expect(page.get_by_role("button", name="Read aloud")).to_have_count(0)
                expect(page.locator("audio")).to_have_count(0)
                playback_source = "text"
                page.get_by_label("Input source").select_option("text")
                page.get_by_role("textbox", name="Query").fill("How does a compass find north?")
                page.get_by_role("textbox", name="Passages").fill("\n".join(RETRIEVAL_DOCUMENTS))
                with page.expect_response("**/pipelines/reference/run", timeout=130_000) as text:
                    page.get_by_role("button", name="Run pipeline").click()
                if text.value.status != 200:
                    raise RuntimeError(f"Text retrieval returned HTTP {text.value.status}")
                result = text.value.json()
                if check_retrieval_result(result, model, embedding, reranker)["answerStatus"] != "cited":
                    raise RuntimeError("Neither the spoken nor the text query produced a cited answer for playback")
            expect(page.get_by_text("Cited passages 2", exact=True)).to_be_visible()
            with page.expect_response("**/api/v1/audio/speech") as speech:
                page.get_by_role("button", name="Read aloud").click()
            payload = speech.value.request.post_data_json
            if (speech.value.status != 200 or payload["model"] != "espeak-ng" or
                    payload["text"] != result["answer"]["text"].replace("[2]", "").strip()):
                raise RuntimeError("Expected eSpeak NG narration of the cited answer without reference markers")
            expect(page.locator('audio[aria-label="Answer audio"]')).to_have_attribute("data-played", "yes", timeout=10_000)
            return {**report, "transcriptionModel": "pocketsphinx", "playedWith": "espeak-ng",
                    "playbackSource": playback_source}
        finally:
            browser.close()


def check_chat(binary, env, model, chromium, streaming, retrieval_models=None, scan=False, voice=None):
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
            result = {"version": health["version"]}
            if streaming:
                result["streamedChatCharacters"] = check_chat_stream(port, model)
                result["disconnectedAfterCharacters"] = check_chat_stream(port, model, cancel_after_text=True)
            answer = json.loads(request(port, "/v1/chat/completions", {
                "model": model,
                "messages": [{"role": "user", "content": "Explain how a compass works."}],
                "max_tokens": 48,
            }))
            choice = answer["choices"][0]
            if answer["model"] != model or not choice["message"]["content"].strip():
                raise RuntimeError("The chat API did not return a reply from the installed model")
            result["chatFinishReason"] = choice["finish_reason"]
            if streaming:
                result["chatRecoveredAfterDisconnect"] = True
            if chromium is not None:
                result["browserChatCharacters"] = check_web_chat(port, model, chromium)
            if retrieval_models is not None:
                if not health.get("embeddingsAvailable") or not health.get("rerankingAvailable"):
                    raise RuntimeError("Configure the pinned CPU encoder via TINYDOT_LLAMA_EMBEDDING")
                if scan and not health.get("ocrAvailable"):
                    raise RuntimeError("Configure Tesseract and English language data via TINYDOT_TESSERACT")
                result["retrieval"] = check_retrieval(port, model, *retrieval_models, scan_chromium=chromium if scan else None)
                if voice is not None:
                    result["retrieval"]["spoken"] = check_spoken_pipeline(port, chromium, voice, model, *retrieval_models)
            return result
        finally:
            server.terminate()
            try:
                server.wait(timeout=6)
            except subprocess.TimeoutExpired:
                server.kill()
                server.wait()


def install_verified(binary, manifest_path, directory, env, local_artifact=None):
    manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
    artifact = manifest["artifact"]
    install = ["pull", manifest_path] if local_artifact is None else ["import", manifest_path, local_artifact]
    subprocess.run([binary, *install], env=env, check=True, timeout=600)
    blob = Path(directory) / "blobs" / "sha256" / artifact["sha256"]
    with blob.open("rb") as source:
        digest = hashlib.file_digest(source, "sha256").hexdigest()
    if digest != artifact["sha256"] or blob.stat().st_size != artifact["bytes"]:
        raise RuntimeError("The installed artifact did not match the manifest")
    return {"model": manifest["id"], "revision": manifest.get("revision"), "installation": "download" if local_artifact is None else "local import",
            "verifiedArtifactBytes": artifact["bytes"], "verifiedSHA256": digest}


def verify(binary, manifest_path, local_artifact, chromium, store=None, streaming=False, retrieval=None, scan=False, voice=None):
    if store is not None:
        store.mkdir(mode=0o700)
    store_context = tempfile.TemporaryDirectory(prefix="tinydot-release-model-") if store is None else nullcontext(store)
    with store_context as directory:
        env = {**os.environ, "TINYDOT_HOME": str(directory)}
        env.pop("TINYDOT_LLAMA_SERVER", None)
        receipt = install_verified(binary, manifest_path, directory, env, local_artifact)
        model = receipt["model"]
        retrieval_receipts = [install_verified(binary, path, directory, env) for path in retrieval or ()]
        text = subprocess.check_output(
            [binary, "chat", "--max-tokens", "48", model, "Explain how a compass works."],
            env=env, timeout=130, text=True,
        )
        if not text.strip():
            raise RuntimeError("The CLI returned no model output")
        models = [item["model"] for item in retrieval_receipts]
        chat = check_chat(binary, env, model, chromium, streaming, models or None, scan=scan, voice=voice)
        if retrieval_receipts:
            chat["retrieval"]["artifacts"] = retrieval_receipts
    return {
        **chat,
        "platform": platform.system(),
        "architecture": platform.machine(),
        **receipt,
        "cliResponseCharacters": len(text.strip()),
    }


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("binary", type=Path)
    parser.add_argument("manifest", type=Path)
    parser.add_argument("--local-artifact", type=Path, help="import a supplied file to verify inference only")
    parser.add_argument("--chromium", type=Path, help="check a Web UI chat turn with Playwright and this browser")
    parser.add_argument("--store", type=Path, help="create a new store at this path and retain the artifact for follow-up checks")
    parser.add_argument("--streaming", action="store_true", help="check streamed chat and a new request after disconnect")
    parser.add_argument("--retrieval", nargs=2, type=Path, metavar=("EMBEDDING_MANIFEST", "RERANKER_MANIFEST"),
                        help="pull two pinned models and check a saved retrieval and answer workflow")
    parser.add_argument("--scan", action="store_true", help="check the same pipeline with scanned PNG and JPEG pages")
    parser.add_argument("--voice", type=Path, metavar="GOFORWARD_RAW", help="check spoken retrieval and answer playback")
    args = parser.parse_args()
    if args.voice and not (args.retrieval and args.chromium):
        parser.error("--voice requires --retrieval and --chromium")
    if args.scan and not (args.retrieval and args.chromium):
        parser.error("--scan requires --retrieval and --chromium")
    try:
        result = verify(args.binary.resolve(), args.manifest.resolve(), args.local_artifact, args.chromium,
                        args.store.resolve() if args.store is not None else None, streaming=args.streaming,
                        retrieval=[path.resolve() for path in args.retrieval] if args.retrieval else None, scan=args.scan, voice=args.voice)
    except (AssertionError, OSError, ValueError, KeyError, IndexError, ImportError, RuntimeError, subprocess.SubprocessError) as error:
        parser.exit(1, f"Release model check failed: {error}\n")
    print(json.dumps(result, indent=2))


if __name__ == "__main__":
    main()
