# Model and backend compatibility

| Model category | Backend | Current evidence |
| --- | --- | --- |
| Llama GGUF text and chat | llama.cpp `b8999` | Pinned SmolLM2-135M-Instruct Q4_0 passed on Linux x86-64 CPU, macOS arm64 CPU, and Windows x86-64 CPU. The native macOS and Windows checks covered download, checksum, CLI chat, streamed API chat, and recovery after a client disconnect. |
| Qwen2 GGUF chat | llama.cpp `b8999` | Linux quick start presets for Qwen2.5 0.5B Instruct and Qwen2.5 Coder 0.5B Instruct, both Q4_K_M with ChatML. The release check requires a nonempty chat reply and the expected F16 cache estimate on fresh and cached starts. |
| BERT GGUF embeddings | llama.cpp `b8999` | Pinned BGE Small English v1.5 Q4_K_M passed on Linux x86-64, macOS arm64, and Windows x86-64 CPU. Each check verified the download, ordered and normalized 384-dimensional vectors, and agreement between float and base64 responses. [Hosted embedding check](https://github.com/Mohan99633/TinyDot/actions/runs/48055988830) |
| Jina BERT GGUF reranking | llama.cpp `b8999` | Pinned Jina Reranker v1 Tiny English Q4_K_M passed artifact checksum and relevance ordering over HTTP on Linux x86-64, macOS arm64, and Windows x86-64 CPU. [Hosted reranking check](https://github.com/Mohan99633/TinyDot/actions/runs/48271375012) |
| SmolVLM GGUF image understanding | llama.cpp `b8999` | The pinned SmolVLM 256M Instruct Q8_0 model and projector passed checksums and identified separate red and blue images over HTTP on Linux x86-64, macOS arm64, and Windows x86-64 CPU. [Hosted SmolVLM check](https://github.com/Mohan99633/TinyDot/actions/runs/48271375012) |
| Optical character recognition | Tesseract 5.5.0 with English data | PNG and JPEG tested on Linux x86-64 CPU. The CLI, native API, and desktop and mobile Chromium recognized the same English fixture. |
| Speech synthesis | eSpeak NG 1.52.0 | US and UK English tested on Linux x86-64 CPU. WAV output uses rule-based synthesis. MP3 and FLAC encoding verified with optional FFmpeg 7.1.5. |
| Neural speech synthesis | Piper Amy VITS via sherpa-onnx 1.12.40 | Pinned 16 kHz US English model generated real PCM on Linux x86-64 CPU. |
| Speech recognition | PocketSphinx 5.0.4 | Bundled US English model transcribed the upstream goforward recording exactly on Linux x86-64 CPU from WAV, MP3, FLAC, Ogg Vorbis, and Ogg Opus. Compressed input used FFmpeg 7.1.5. Broader recognition accuracy is unverified. |
| Neural speech recognition | Quantized Whisper tiny.en via sherpa-onnx 1.12.40 | Two English speech recordings verified on Linux x86-64 CPU. Accepts recordings up to 60 seconds with quiet-point segmentation for audio longer than 30 seconds. |
| Other modalities | Pending | No validated adapter in this increment. |

Linux x86-64 has a published archive. The macOS arm64 `.pkg` and Windows x86-64 `.msi` passed clean-install checks on hosted runners with a fresh model store. Both installations passed pinned CPU chat and streaming, and Windows also passed MSI removal. Native CPU embeddings passed separately in source-build tests. Signing, macOS and Windows speech workers, and accelerator validation remain open. [Linux release verification](https://github.com/Mohan99633/TinyDot/actions/runs/47909034556) · [Native installer checks](https://github.com/Mohan99633/TinyDot/actions/runs/48058718640) · [Install guide](native-installers.md)
