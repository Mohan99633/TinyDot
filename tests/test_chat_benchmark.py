import os
import platform
import subprocess
import sys
import unittest

from benchmarks.chat import process_tree_rss, stream_metrics


class ChatBenchmarkTests(unittest.TestCase):
    def test_stream_measures_output_bytes_after_role_frame(self):
        lines = [
            b": keepalive\n",
            b'data: {"choices":[{"delta":{"role":"assistant"}}]}\n',
            b'data: {"choices":[{"delta":{"content":"\\u00e9"}}]}\n',
            b'data: {"choices":[{"delta":{"content":"!"},"finish_reason":"stop"}]}\n',
            b"data: [DONE]\n",
        ]
        readings = iter([1.25, 1.5])
        self.assertEqual(stream_metrics(lines, 1.0, lambda: next(readings)), {
            "firstTextMs": 250.0, "completionMs": 500.0, "outputBytes": 3,
            "outputBytesPerSecond": 6.0, "finishReason": "stop",
        })

    def test_partial_response_is_not_a_successful_sample(self):
        with self.assertRaisesRegex(RuntimeError, "complete terminal event"):
            stream_metrics([b'data: {"choices":[{"delta":{"content":"hello"}}]}\n'], 0)

    def test_overload_is_not_counted_as_empty_inference(self):
        with self.assertRaisesRegex(RuntimeError, "queue is full"):
            stream_metrics([b'data: {"error":{"message":"queue is full"}}\n'], 0)

    @unittest.skipUnless(platform.system() == "Linux", "reads Linux procfs")
    def test_rss_includes_child_memory(self):
        before = process_tree_rss(os.getpid())
        code = "import time; data = bytearray(32 << 20); print('ready', flush=True); time.sleep(20)"
        with subprocess.Popen([sys.executable, "-c", code], stdout=subprocess.PIPE, text=True) as child:
            try:
                self.assertEqual(child.stdout.readline().strip(), "ready")
                self.assertGreater(process_tree_rss(os.getpid()), before + 16 * 1024)
            finally:
                child.terminate()
