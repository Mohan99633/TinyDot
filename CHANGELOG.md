# Changelog

## Unreleased

- Added the local CLI and HTTP runtime, Linux hardware diagnostics, SQLite model inventory, manifest validation, and verified GGUF install with resumable downloads.
- Added an opt-in CPU llama.cpp worker and an embedded React workspace for inventory, hardware, public model discovery, and text generation.
- Added test coverage and native build CI for Linux, macOS, and Windows.
- Added offline WAV speech synthesis using eSpeak NG, available through the CLI, native HTTP API, and Web UI.
- Added offline English PCM WAV transcription via PocketSphinx, available through the CLI, native HTTP API, and Web UI.
- Added OpenAI-compatible audio synthesis and transcription using the configured offline workers.
- Added opt-in MP3, FLAC, and Ogg Vorbis or Opus transcription through FFmpeg.
- Added optional MP3 and FLAC synthesis output through FFmpeg to the CLI, native and OpenAI-compatible APIs, and Web UI.
- Added optional offline CPU neural speech with the pinned Piper Amy model via sherpa-onnx.
- Added optional offline English transcription with pinned quantized Whisper tiny.en via sherpa-onnx.
- Extended Whisper tiny.en to 60-second recordings with quiet-point segmentation and a single ordered transcript.
