# Changelog

## Unreleased

- Added an offline chat catalog to the CLI, Linux quick start, HTTP API and Model hub. Downloads remain opt-in and checksum-verified.
- Added GGUF chat support for Qwen3, Gemma 2 and 3, Phi-3, LFM2 and SmolLM3, plus DeepSeek R1 Qwen and Zephyr prompt formats.

## 0.2.0

- Added a Linux x86-64 chat launcher with verified CPU worker and model downloads and offline restarts.
- Added Qwen2 GGUF text generation with ChatML and attention memory estimates. New pinned presets cover Qwen2.5 0.5B Instruct, Qwen2.5 Coder 0.5B Instruct and SmolLM2 360M Instruct.

- Added offline model and pipeline validation with `tinydot validate` and a reference pipeline for cited retrieval.
- Added conditional edits to saved retrieval pipelines in the Web UI, native API, and both SDKs. Conflicting edits can be saved as a separate copy in the UI.
- Added CPU embeddings for installed BERT GGUF models through `/v1/embeddings` with string and batch input.
- Added a bounded recovery path for malformed output from the macOS CPU embedding worker.
- Added offline CPU reranking for installed Jina BERT GGUF models through `/v1/rerank`.
- Added a local retrieval pipeline that shortlists passages with embeddings and refines their order with a reranker.
- Added versioned JSON definitions for saving, exporting, and running retrieval pipelines by ID.
- Added an embedded Pipelines workspace for configuring and running saved retrieval workflows.
- Added JSON import and missing-model indicators to the Pipelines workspace.
- Added an optional local answer stage with checked passage references for saved retrieval pipelines.
- Added local OCR as an input stage for saved retrieval pipelines through the API and embedded Web UI.
- Added scanned-page retrieval to the Python and JavaScript SDKs.
- Added spoken queries for saved retrieval through the API, Web UI, and developer SDKs.
- Added local read-aloud playback for cited answers in the Pipelines workspace.
- Constrained saved retrieval answers to supplied passage labels and an explicit abstention format.
- Added dependency-free Python and JavaScript SDKs for buffered inference and saved retrieval pipelines, with typings for both clients.
- Added Linux accelerator device diagnostics to `tinydot doctor`, the hardware API, and the Web UI overview.
- Added single-image CPU vision requests through `/api/v1/vision` with checksum-pinned GGUF model and projector pairs.
- Added a Vision workspace in the embedded Web UI for asking questions about local images.
- Added optional offline English OCR for PNG and JPEG through the CLI, native API, and Web UI.
- Added native macOS arm64 `.pkg` and Windows x86-64 `.msi` builds with checksums and hosted clean-install CPU chat verification.

## 0.1.1 (2026-12-07)

- Added daemon CPU optimization profiles and explicit resident model unloading through the CLI and native API.
- Fixed resident worker socket reuse failures, preserved loaded models after valid empty completions, and reused the worker across requests that select the same artifact.
- Fixed memory admission so the runtime rechecks available RAM and selects the execution plan again after evicting a resident model.
- Fixed model installation so verified replacements repair damaged cached GGUF files and existing model ID conflicts are rejected before artifact transfer.

## 0.1.0 (2026-12-07)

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
- Added byte progress, resume offsets, checksum verification, and cache-hit reporting to `tinydot pull`.
- Added Web UI model pulls with progress, cancellation, checksum verification, and inventory refresh.
- Added live text generation in the Web UI and a native streaming endpoint with request cancellation.
- Added OpenAI-compatible local model listing and retrieval, plus buffered and streamed text completions.
- Added OpenAI-compatible chat completions for explicitly configured ChatML and Llama 3 models, with buffered and streamed replies.
- Added a Web UI Chat workspace with model selection, streamed replies, and in-memory conversation history.
- Added a shared bounded CPU text queue for generation, completions, and chat, with cancellation, a queue deadline, and a memory check at dispatch.
- Added `tinydot estimate` and included the F16 attention cache in CPU admission estimates for supported Llama GGUF metadata.
- Added opt-in `auto` and `low-memory` CLI profiles for installed GGUF variants explicitly grouped at a pinned source revision.
- Added an opt-in Linux `llama-server` worker with artifact reuse, configurable idle unloading, and private Unix-socket transport.
- Added a Linux x86-64 archive build with release versioning, SHA-256 checksums, and bundled license notices.
- Fixed speech synthesis and transcription cancellation in the Web UI so the form stays ready for an explicit retry.
- Added `tinydot chat` for a single CLI conversation turn using the model's declared template.
