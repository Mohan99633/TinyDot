# Model and backend compatibility

| Model category | Backend | Current evidence |
| --- | --- | --- |
| Llama GGUF text completion | llama.cpp `b8999` | Locally trained, 120,896-byte bigram GGUF executed on Linux x86-64 CPU. Public pretrained end-to-end validation is pending. |
| Speech synthesis | eSpeak NG 1.52.0 | US and UK English tested on Linux x86-64 CPU. WAV output uses rule-based synthesis. MP3 and FLAC encoding verified with optional FFmpeg 7.1.5. |
| Neural speech synthesis | Piper Amy VITS via sherpa-onnx 1.12.40 | Pinned 16 kHz US English model generated real PCM on Linux x86-64 CPU. |
| Speech recognition | PocketSphinx 5.0.4 | Bundled US English model transcribed the upstream goforward recording exactly on Linux x86-64 CPU from WAV, MP3, FLAC, Ogg Vorbis, and Ogg Opus. Compressed input used FFmpeg 7.1.5. Broader recognition accuracy is unverified. |
| Neural speech recognition | Quantized Whisper tiny.en via sherpa-onnx 1.12.40 | Two English speech recordings verified on Linux x86-64 CPU. Accepts recordings up to 60 seconds with quiet-point segmentation for audio longer than 30 seconds. |
| Other modalities | Pending | No validated adapter in this increment. |

Linux x86-64 CPU is the current validation target. The core reports platform basics on other targets. Native build CI is defined for macOS and Windows; its hosted runs must be checked before claiming compatibility. GPU capabilities remain unverified and the current worker always selects CPU.
