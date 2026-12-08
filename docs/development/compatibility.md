# Model and backend compatibility

| Model category | Backend | Current evidence |
| --- | --- | --- |
| Llama GGUF text and chat | llama.cpp `b8999` | Pinned SmolLM2-135M-Instruct Q4_0 passed on Linux x86-64 CPU, macOS arm64 CPU, and Windows x86-64 CPU. The native macOS and Windows checks covered download, checksum, CLI chat, streamed API chat, and recovery after a client disconnect. |
| BERT GGUF embeddings | llama.cpp `b8999` | Pinned BGE Small English v1.5 Q4_K_M passed on Linux x86-64, macOS arm64, and Windows x86-64 CPU. Each check verified the download, ordered and normalized 384-dimensional vectors, and agreement between float and base64 responses. [Hosted embedding check](https://github.com/Mohan99633/TinyDot/actions/runs/48055988830) |
| Speech synthesis | eSpeak NG 1.52.0 | US and UK English tested on Linux x86-64 CPU. WAV output uses rule-based synthesis. MP3 and FLAC encoding verified with optional FFmpeg 7.1.5. |
| Neural speech synthesis | Piper Amy VITS via sherpa-onnx 1.12.40 | Pinned 16 kHz US English model generated real PCM on Linux x86-64 CPU. |
| Speech recognition | PocketSphinx 5.0.4 | Bundled US English model transcribed the upstream goforward recording exactly on Linux x86-64 CPU from WAV, MP3, FLAC, Ogg Vorbis, and Ogg Opus. Compressed input used FFmpeg 7.1.5. Broader recognition accuracy is unverified. |
| Neural speech recognition | Quantized Whisper tiny.en via sherpa-onnx 1.12.40 | Two English speech recordings verified on Linux x86-64 CPU. Accepts recordings up to 60 seconds with quiet-point segmentation for audio longer than 30 seconds. |
| Other modalities | Pending | No validated adapter in this increment. |

Linux x86-64 has a published archive. The macOS and Windows checks built from source on hosted runners with a fresh model store. Those checks cover CPU text and embedding inference. Native installers, speech worker validation, and accelerator validation on macOS and Windows remain open. [Linux release verification](https://github.com/Mohan99633/TinyDot/actions/runs/47909034556) · [macOS and Windows text checks](https://github.com/Mohan99633/TinyDot/actions/runs/47914144283)
