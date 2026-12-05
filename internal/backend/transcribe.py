"""Decode bounded WAV input and transcribe it with an explicitly selected English worker."""

from array import array
import io
import json
from pathlib import Path
import struct
import sys
import wave


def pcm16(raw):
    if len(raw) < 12 or raw[:4] != b"RIFF" or struct.unpack_from("<I", raw, 4)[0] + 8 != len(raw):
        raise ValueError("invalid WAV container")
    with wave.open(io.BytesIO(raw), "rb") as audio:
        rate = audio.getframerate()
        channels = audio.getnchannels()
        frames = audio.getnframes()
        if audio.getsampwidth() != 2 or channels not in (1, 2) or not 8000 <= rate <= 48000:
            raise ValueError("expected 16-bit PCM WAV at 8–48 kHz with one or two channels")
        if not 0 < frames <= rate * 60:
            raise ValueError("audio must contain up to 60 seconds of samples")
        pcm = audio.readframes(frames)
        if len(pcm) != frames * channels * 2:
            raise ValueError("truncated WAV samples")

    if rate == 16000 and channels == 1:
        return pcm
    samples = array("h")
    samples.frombytes(pcm)
    if sys.byteorder != "little":
        samples.byteswap()
    if channels == 2:
        samples = array("h", ((left + right) // 2 for left, right in zip(samples[::2], samples[1::2])))
    # Box-filter downsampling or linear interpolation when upsampling.
    result = array("h")
    for offset in range(max(1, frames * 16000 // rate)):
        start, fraction = divmod(offset * rate, 16000)
        if rate > 16000:
            end = min(frames, ((offset + 1) * rate) // 16000)
            value = sum(samples[start:end]) // (end - start)
        else:
            following = samples[min(start + 1, frames - 1)]
            value = (samples[start] * (16000 - fraction) + following * fraction) // 16000
        result.append(value)
    if sys.byteorder != "little":
        result.byteswap()
    return result.tobytes()



def pocketsphinx_text(samples):
    try:
        from pocketsphinx import Decoder
    except ImportError:
        sys.exit(3)
    if not any(samples):
        return ""
    decoder = Decoder(samprate=16000, loglevel="ERROR")
    decoder.start_utt()
    decoder.process_raw(samples, False, True)
    decoder.end_utt()
    hypothesis = decoder.hyp()
    return hypothesis.hypstr if hypothesis else ""



def whisper_segments(values):
    """Partition samples into at most 30-second chunks, preferring quiet cuts."""
    sample_rate = 16000
    max_samples = 30 * sample_rate
    step = sample_rate // 50
    start = 0
    while len(values) - start > max_samples:
        target = start + min(max_samples, (len(values) - start) // 2)
        first = target - 2 * sample_rate
        last = min(target + 2 * sample_rate, start + max_samples)
        # Compare 40 ms windows. Tie-break near the target to keep chunks balanced.
        cut = min(
            range(first, last + 1, step),
            key=lambda position: (
                sum(abs(sample) for sample in values[position - step:position + step]),
                abs(position - target),
            ),
        )
        yield values[start:cut]
        start = cut
    yield values[start:]


def trim_digital_silence(values):
    """Keep a short margin around nonzero samples in segmented recordings."""
    first = next((i for i, sample in enumerate(values) if sample), None)
    if first is None:
        return values[:0]
    last = len(values) - next(i for i, sample in enumerate(reversed(values)) if sample)
    margin = 1600
    return values[max(0, first - margin):last + margin]

def whisper_text(samples, root):
    try:
        from sherpa_onnx import OfflineRecognizer
    except ImportError:
        sys.exit(3)
    if not any(samples):
        return ""
    recognizer = OfflineRecognizer.from_whisper(
        encoder=str(root / "tiny.en-encoder.int8.onnx"),
        decoder=str(root / "tiny.en-decoder.int8.onnx"),
        tokens=str(root / "tiny.en-tokens.txt"),
        language="en",
        provider="cpu",
        num_threads=2,
    )
    values = array("h")
    values.frombytes(samples)
    if sys.byteorder != "little":
        values.byteswap()
    texts = []
    segmented = len(values) > 30 * 16000
    for chunk in whisper_segments(values):
        if segmented:
            chunk = trim_digital_silence(chunk)
        if not chunk:
            continue
        stream = recognizer.create_stream()
        stream.accept_waveform(16000, [sample / 32768.0 for sample in chunk])
        recognizer.decode_stream(stream)
        text = stream.result.text.strip()
        if text:
            texts.append(text)
    return " ".join(texts)


def main():
    try:
        if sys.argv[1] == "pcm16":
            limit = 60 * 16000 * 2
            samples = sys.stdin.buffer.read(limit + 1)
            if not samples or len(samples) > limit or len(samples) % 2:
                raise ValueError("invalid normalized PCM input")
        else:
            samples = pcm16(sys.stdin.buffer.read(12 * 1024 * 1024 + 1))
    except (wave.Error, EOFError, ValueError, struct.error):
        sys.exit(2)

    model = sys.argv[2]
    # Both recognizers may emit tokens for an all-zero signal; each checks silence after import.
    if model == "pocketsphinx":
        text = pocketsphinx_text(samples)
    elif model == "whisper-tiny-en":
        text = whisper_text(samples, Path(sys.argv[3]))
    else:
        sys.exit(3)
    print(json.dumps({"text": text}))


if __name__ == "__main__":
    main()
