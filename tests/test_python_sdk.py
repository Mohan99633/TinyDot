import json
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from pathlib import Path
import sys
from threading import Thread
import unittest

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "sdk" / "python"))
from tinydot import TinyDotClient, TinyDotError


class PythonSDKTests(unittest.TestCase):
    def setUp(self):
        requests = []
        responses = []

        class Handler(BaseHTTPRequestHandler):
            def respond(self):
                body = self.rfile.read(int(self.headers.get("Content-Length", "0")))
                requests.append((self.command, self.path, self.headers, body))
                status, headers, data = responses.pop(0)
                self.send_response(status)
                for name, value in headers.items():
                    self.send_header(name, value)
                self.end_headers()
                self.wfile.write(data)

            do_GET = do_POST = do_PUT = do_DELETE = respond

            def log_message(self, *args):
                pass

        server = ThreadingHTTPServer(("127.0.0.1", 0), Handler)
        thread = Thread(target=server.serve_forever, kwargs={"poll_interval": 0.01})
        thread.start()
        self.addCleanup(server.server_close)
        self.addCleanup(thread.join)
        self.addCleanup(server.shutdown)
        self.requests = requests
        self.responses = responses
        self.client = TinyDotClient(f"http://127.0.0.1:{server.server_port}")
        self.password_client = TinyDotClient(
            f"http://127.0.0.1:{server.server_port}/", password="local-password",
        )

    def reply(self, payload, status=200):
        self.responses.append((status, {"Content-Type": "application/json"}, json.dumps(payload).encode()))

    def test_buffered_routes_encode_options_and_scope_credentials(self):
        self.reply({"text": "A compass."})
        self.reply({"data": []})
        self.assertEqual(self.password_client.generate("fixture:text", "¿Qué?"), "A compass.")
        self.assertEqual(self.password_client.embeddings("fixture:embed", ("north", "south")), {"data": []})
        _, path, headers, body = self.requests[0]
        self.assertEqual(path, "/api/v1/generate")
        self.assertEqual(headers["Authorization"], "Basic dGlueWRvdDpsb2NhbC1wYXNzd29yZA==")
        self.assertEqual(json.loads(body), {"model": "fixture:text", "prompt": "¿Qué?"})
        _, path, headers, body = self.requests[1]
        self.assertEqual(path, "/v1/embeddings")
        self.assertEqual(headers["Authorization"], "Bearer local-password")
        self.assertEqual(json.loads(body)["input"], ["north", "south"])

    def test_audio_upload_download_and_errors(self):
        self.responses.append((200, {"Content-Type": "audio/wav"}, b"RIFF"))
        self.reply({"text": "Café"})
        self.reply({"error": {"message": "model missing"}}, status=404)
        self.assertEqual(self.client.speech("Café"), b"RIFF")
        self.assertEqual(self.client.transcribe(b"RIFF", model="whisper-tiny-en"), "Café")
        _, path, headers, body = self.requests[1]
        self.assertEqual(path, "/api/v1/audio/transcriptions?model=whisper-tiny-en")
        self.assertIsNone(headers["Authorization"])
        self.assertEqual(headers["Content-Type"], "audio/wav")
        self.assertEqual(body, b"RIFF")
        with self.assertRaises(TinyDotError) as result:
            self.client.rerank("missing", "query", ["passage"])
        self.assertEqual((result.exception.status, result.exception.message), (404, "model missing"))

    def test_saved_pipeline_lifecycle(self):
        definition = {
            "schemaVersion": 1, "id": "docs:local", "task": "retrieval",
            "embeddingModel": "fixture:embed", "rerankingModel": "fixture:rank",
            "candidateCount": 2, "topN": 1, "answerModel": "fixture:text",
        }
        run = {
            "embeddingModel": "fixture:embed", "rerankingModel": "fixture:rank",
            "results": [{"index": 1, "embeddingScore": 0.9, "relevanceScore": 0.8}],
            "answer": {"model": "fixture:text", "status": "cited", "text": "North", "citations": [1]},
        }
        self.reply(definition)
        self.reply([definition])
        self.reply(definition)
        self.reply(run)
        self.responses.append((204, {}, b""))
        self.reply({"error": "pipeline is not saved"}, status=404)
        self.assertEqual(self.client.save_pipeline(definition), definition)
        self.assertEqual(self.client.list_pipelines(), [definition])
        self.assertEqual(self.client.get_pipeline("docs:local"), definition)
        self.assertEqual(self.client.run_pipeline("docs:local", "compass", ["bread", "north"]), run)
        self.assertIsNone(self.client.delete_pipeline("docs:local"))
        with self.assertRaisesRegex(TinyDotError, "404: pipeline is not saved"):
            self.client.get_pipeline("docs:local")
        self.assertEqual(json.loads(self.requests[0][3]), definition)
        self.assertEqual(self.requests[3][1], "/api/v1/pipelines/docs%3Alocal/run")
        self.assertEqual(self.requests[4][:2], ("DELETE", "/api/v1/pipelines/docs%3Alocal"))

    def test_conditional_pipeline_update(self):
        expected = {"schemaVersion": 1, "task": "retrieval", "id": "docs:local", "embeddingModel": "embed",
                    "rerankingModel": "rank", "candidateCount": 4, "topN": 1}
        changed = dict(expected, topN=2)
        self.reply(changed)
        self.reply({"error": "pipeline changed"}, status=409)
        self.assertEqual(self.client.update_pipeline(expected, changed), changed)
        self.assertEqual(self.requests[0][:2], ("PUT", "/api/v1/pipelines/docs%3Alocal"))
        self.assertEqual(json.loads(self.requests[0][3]), {"expected": expected, "definition": changed})
        with self.assertRaisesRegex(TinyDotError, "409: pipeline changed"):
            self.client.update_pipeline(expected, changed)

    def test_does_not_follow_redirects_or_send_password_to_remote_http(self):
        self.responses.append((302, {"Location": "/redirect-target"}, b""))
        with self.assertRaisesRegex(TinyDotError, "302"):
            self.password_client.health()
        self.assertEqual(len(self.requests), 1)
        with self.assertRaisesRegex(ValueError, "requires HTTPS"):
            TinyDotClient("http://example.com", password="local-password")
        with self.assertRaisesRegex(ValueError, "origin"):
            TinyDotClient("https://example.com/v1")

    def test_scan_encodes_pages_and_maps_results_to_upload_order(self):
        self.reply({"documents": ["bread", "compass"], "results": [{"index": 1}]})
        result = self.client.scan_pipeline("docs:local", "north?", [
            {"image": b"png", "media_type": "image/png"},
            {"image": b"jpg", "media_type": "image/jpeg"},
        ])
        self.assertEqual(result["documents"][result["results"][0]["index"]], "compass")
        method, path, _, body = self.requests[0]
        self.assertEqual((method, path), ("POST", "/api/v1/pipelines/docs%3Alocal/scan"))
        self.assertEqual(json.loads(body), {"query": "north?", "pages": [
            {"image": "cG5n", "mediaType": "image/png"},
            {"image": "anBn", "mediaType": "image/jpeg"},
        ]})

    def test_spoken_query_upload_returns_transcript_and_results(self):
        self.reply({"query": "north", "results": [{"index": 1}]})
        result = self.client.voice_pipeline("docs:local", b"RIFF", ["bread", "compass"], transcription_model="whisper-tiny-en")
        self.assertEqual(result["query"], "north")
        self.assertEqual(result["results"][0]["index"], 1)
        method, path, _, body = self.requests[0]
        self.assertEqual((method, path), ("POST", "/api/v1/pipelines/docs%3Alocal/voice"))
        self.assertEqual(json.loads(body), {
            "audio": "UklGRg==", "documents": ["bread", "compass"], "transcriptionModel": "whisper-tiny-en",
        })
