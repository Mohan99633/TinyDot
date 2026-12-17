import importlib.util
import json
from pathlib import Path
import unittest
from unittest.mock import patch


spec = importlib.util.spec_from_file_location(
    "verify_release_model", Path(__file__).resolve().parents[1] / "scripts" / "verify-release-model.py",
)
release = importlib.util.module_from_spec(spec)
spec.loader.exec_module(release)


class ReleaseRetrievalTests(unittest.TestCase):
    def test_saved_retrieval_verifies_ranking_and_answer_contract(self):
        for index, answer, expected in [
            (1, {"model": "chat", "status": "cited", "citations": [1], "text": "North [2]."}, "cited"),
            (1, {"model": "chat", "status": "unverified"}, "unverified"),
            (0, {"model": "chat", "status": "unverified"}, None),
            (1, {"model": "chat", "status": "cited", "citations": [0], "text": "North [1]."}, None),
            (1, {"model": "chat", "status": "unverified", "text": "Invalid answer."}, None),
        ]:
            with self.subTest(index=index, answer=answer):
                saved = {}

                def request(_port, path, body=None):
                    if path == "/api/v1/pipelines":
                        saved.update(body)
                        return json.dumps(body).encode()
                    if path == "/api/v1/pipelines/release-retrieval":
                        return json.dumps(saved).encode()
                    self.assertEqual(path, "/api/v1/pipelines/release-retrieval/run")
                    self.assertEqual(len(body["documents"]), 3)
                    return json.dumps({
                        "embeddingModel": "embed", "rerankingModel": "rank",
                        "results": [{"index": index, "embeddingScore": 0.8, "relevanceScore": 0.9}],
                        "answer": answer,
                    }).encode()

                with patch.object(release, "request", side_effect=request):
                    if expected is None:
                        with self.assertRaises(RuntimeError):
                            release.check_retrieval(8090, "chat", "embed", "rank")
                    else:
                        self.assertEqual(release.check_retrieval(8090, "chat", "embed", "rank"),
                                         {"topPassageIndex": 1, "answerStatus": expected})

    def test_scanned_release_checks_extraction_order_and_citations(self):
        pages = [{"mediaType": media_type, "image": "fixture"}
                 for media_type in ("image/png", "image/jpeg", "image/png")]
        run = {
            "embeddingModel": "embed", "rerankingModel": "rank",
            "results": [{"index": 1, "embeddingScore": 0.8, "relevanceScore": 0.9}],
            "answer": {"model": "chat", "status": "cited", "text": "North [2].", "citations": [1]},
        }
        for documents in [release.RETRIEVAL_DOCUMENTS, release.RETRIEVAL_DOCUMENTS[::-1]]:
            with self.subTest(documents=documents):
                def request(_port, path, body=None):
                    if path == "/api/v1/pipelines":
                        return json.dumps(body).encode()
                    if path.endswith("/run"):
                        return json.dumps(run).encode()
                    if path.endswith("/scan"):
                        self.assertEqual(body["pages"], pages)
                        return json.dumps({**run, "documents": documents}).encode()
                    return json.dumps({
                        "schemaVersion": 1, "id": "release-retrieval", "task": "retrieval",
                        "embeddingModel": "embed", "rerankingModel": "rank", "answerModel": "chat",
                        "candidateCount": 2, "topN": 1,
                    }).encode()

                with patch.object(release, "request", side_effect=request), patch.object(release, "scan_pages", return_value=pages):
                    if documents == release.RETRIEVAL_DOCUMENTS:
                        report = release.check_retrieval(8090, "chat", "embed", "rank", scan_chromium=Path("chromium"))
                        self.assertEqual(report["scanned"], {"topPassageIndex": 1, "answerStatus": "cited", "pageCount": 3})
                    else:
                        with self.assertRaisesRegex(RuntimeError, "expected text in upload order"):
                            release.check_retrieval(8090, "chat", "embed", "rank", scan_chromium=Path("chromium"))

    def test_spoken_release_requires_expected_transcript_and_valid_answer_status(self):
        run = {
            "query": "go forward ten meters",
            "embeddingModel": "embed", "rerankingModel": "rank",
            "results": [{"index": 1, "embeddingScore": 0.8, "relevanceScore": 0.9}],
            "answer": {"model": "chat", "status": "cited", "text": "[2] Go forward ten meters.", "citations": [1]},
        }
        self.assertEqual(release.check_spoken_result(run, "chat", "embed", "rank"),
                         {"topPassageIndex": 1, "answerStatus": "cited"})
        abstention = {**run, "answer": {"model": "chat", "status": "insufficient_context"}}
        self.assertEqual(release.check_spoken_result(abstention, "chat", "embed", "rank")["answerStatus"],
                         "insufficient_context")
        for change in [
            {"query": "go forward two meters"},
            {"answer": {"model": "chat", "status": "insufficient_context", "text": "Invalid."}},
            {"answer": {**run["answer"], "citations": [0]}},
            {"rerankingModel": "other"},
        ]:
            with self.subTest(change=change), self.assertRaises(RuntimeError):
                release.check_spoken_result({**run, **change}, "chat", "embed", "rank")

    def test_spoken_release_rejects_modified_recording(self):
        with self.assertRaisesRegex(RuntimeError, "checksum"):
            release.voice_recording(Path(__file__))
