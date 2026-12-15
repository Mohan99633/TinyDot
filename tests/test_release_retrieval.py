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
