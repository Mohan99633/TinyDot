"""Run a pinned single-speaker Piper voice through sherpa-onnx on CPU."""

from pathlib import Path
import sys

try:
    import sherpa_onnx as sherpa
except ImportError:
    sys.exit(3)

root = Path(sys.argv[1])
output = sys.argv[2]
text = sys.stdin.buffer.read(4097).decode("utf-8")
vits = sherpa.OfflineTtsVitsModelConfig(
    model=str(root / "en_US-amy-low.onnx"),
    tokens=str(root / "tokens.txt"),
    data_dir=str(root / "espeak-ng-data"),
)
model = sherpa.OfflineTtsModelConfig(vits=vits, provider="cpu", num_threads=1)
config = sherpa.OfflineTtsConfig(model=model, max_num_sentences=1)
if not config.validate():
    sys.exit(3)
audio = sherpa.OfflineTts(config).generate(text)
if audio.sample_rate != 16000 or not 0 < len(audio.samples) <= (16 * 1024 * 1024 - 44) // 2:
    sys.exit(4)
if not sherpa.write_wave(output, audio.samples, audio.sample_rate):
    sys.exit(4)
