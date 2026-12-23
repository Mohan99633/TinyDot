import os
from pathlib import Path
import subprocess
import tempfile
import unittest


class QuickStartTests(unittest.TestCase):
    script = Path(__file__).resolve().parents[1] / "quickstart.sh"

    def test_invalid_arguments_stop_before_download(self):
        for args, port in [(["missing"], "8080"), (["qwen", "extra"], "8080"), ([], "0"), ([], "65536"), ([], "08")]:
            with self.subTest(args=args, port=port):
                result = subprocess.run(["bash", self.script, *args], env=dict(os.environ, TINYDOT_PORT=port),
                                        capture_output=True)
                self.assertEqual(result.returncode, 2)
                self.assertNotIn(b"Downloading", result.stdout)

    def test_bad_worker_cache_stops_before_install(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "quickstart.sh").write_bytes(self.script.read_bytes())
            fake = root / "tinydot"
            fake.write_text('#!/bin/sh\necho "$1" >> "$XDG_CACHE_HOME/commands"\n')
            fake.chmod(0o700)
            cache = root / "cache" / "tinydot"
            cache.mkdir(parents=True)
            (cache / "llama-b8999-bin-ubuntu-x64.tar.gz").write_bytes(b"corrupted")
            env = dict(os.environ, XDG_CACHE_HOME=str(cache.parent), TINYDOT_LLAMA="")
            result = subprocess.run(["bash", root / "quickstart.sh"], env=env, capture_output=True)
            self.assertNotEqual(result.returncode, 0)
            self.assertIn(b"Worker checksum failed", result.stderr)
            self.assertEqual((cache.parent / "commands").read_text(), "validate\n")
            self.assertEqual(list(cache.glob("worker.*")), [])

    def test_catalog_id_passed_as_one_argument(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "quickstart.sh").write_bytes(self.script.read_bytes())
            fake = root / "tinydot"
            fake.write_text('#!/bin/sh\nprintf "%s\\n" "$*" >> "$TINYDOT_HOME/commands"\n')
            fake.chmod(0o700)
            env = dict(os.environ, TINYDOT_HOME=tmp, TINYDOT_LLAMA="/bin/true", TINYDOT_LLAMA_SERVER="")
            for option in ("list", "qwen3-0.6b"):
                subprocess.run(["bash", root / "quickstart.sh", option], env=env, capture_output=True, check=True)
            lines = (root / "commands").read_text().splitlines()
            self.assertEqual(lines[:-1], ["catalog", "catalog qwen3-0.6b", "pull --catalog qwen3-0.6b"])
            self.assertTrue(lines[-1].startswith("serve --host 127.0.0.1 --port "))
