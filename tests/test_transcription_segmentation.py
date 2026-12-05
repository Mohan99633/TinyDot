import importlib.util
from array import array
from pathlib import Path
import unittest


spec = importlib.util.spec_from_file_location(
    "transcription_worker", Path(__file__).resolve().parents[1] / "internal/backend/transcribe.py"
)
worker = importlib.util.module_from_spec(spec)
spec.loader.exec_module(worker)


class WhisperSegmentationTest(unittest.TestCase):
    def test_short_audio_is_unchanged(self):
        audio = array("h", [20]) * (30 * 16000)
        self.assertEqual(list(worker.whisper_segments(audio)), [audio])

    def test_prefers_quiet_boundary_and_preserves_samples(self):
        audio = array("h", [100]) * (40 * 16000)
        quiet = 19 * 16000
        audio[quiet - 320:quiet + 320] = array("h", [0]) * 640
        chunks = list(worker.whisper_segments(audio))
        self.assertEqual(len(chunks[0]), quiet)
        self.assertEqual(chunks[0] + chunks[1], audio)

    def test_continuous_audio_stays_within_per_chunk_limit(self):
        audio = array("h", [100]) * (60 * 16000)
        chunks = list(worker.whisper_segments(audio))
        self.assertEqual([len(chunk) for chunk in chunks], [30 * 16000, 30 * 16000])
        self.assertEqual(chunks[0] + chunks[1], audio)

    def test_trim_preserves_nonzero_samples_and_a_margin(self):
        audio = array("h", [0]) * 3200 + array("h", [1, 0, -1]) + array("h", [0]) * 3200
        trimmed = worker.trim_digital_silence(audio)
        self.assertEqual(trimmed, audio[1600:-1600])
        self.assertEqual(worker.trim_digital_silence(array("h", [0]) * 3200), array("h"))
