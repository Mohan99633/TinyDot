# Security and privacy

Report security issues privately through GitHub’s private vulnerability reporting feature when enabled. Include affected versions, impact, and a minimal description that keeps secrets and local data private.

## Threat model

Model bytes and metadata, Hub results, HTTP requests, and worker outputs are untrusted. Install accepts a local manifest and verifies artifact length, GGUF signature, and SHA-256 before registration. Remote artifact pulls are HTTPS-only, require a pinned public Hub revision, and restrict redirect hosts and count. Provenance still depends on how the user obtained the manifest and checksum. TLS validation remains enabled.

Local API connections default to loopback and validate Host and browser Origin. Audio and generation requests enforce their documented media types and size limits. The server rejects cross-origin browser requests. Non-loopback mode requires explicit authorization, an exact Host allowlist, and HTTP Basic authentication. The OpenAI-compatible `/v1/` routes also accept the configured runtime password as a Bearer token. Use HTTPS ingress for remote access. The endpoint performs no credential persistence or telemetry.

llama.cpp runs as the same OS user with a restricted environment and native process cancellation. A process is a fault boundary, not an OS sandbox. Keep the worker updated, use vetted models, and run with OS-level restrictions when processing untrusted artifacts. Resource admission is a conservative estimate, without OS-enforced memory isolation. The private model data directory assumes the local OS user and account are trusted. Gated model access, third-party executable code, and archive extraction are outside the current runtime contract.

Compressed transcription uses an optional external FFmpeg process. TinyDot chooses from three input demuxers based on the file signature and restricts decoding to MP3, FLAC, Vorbis, and Opus. Input and output use pipes with other FFmpeg protocols disabled. Encoded size, decoded duration, output bytes, and wall time are bounded. Keep the external decoder patched like any parser for untrusted input.

Compressed speech output passes internally generated WAV audio through a restricted input pipe to an allowlisted FFmpeg encoder. Encoded output is capped and written to a private temporary directory for finalized stream metadata.

Piper Amy loads a fixed ONNX model and token file after SHA-256 verification. Set its Python and model paths only to a trusted environment and unpacked release. The speech endpoints select a model ID and never accept a caller-supplied filesystem path.

Whisper tiny.en follows the same pinned-file verification approach for its quantized ONNX encoder, decoder, and tokens. Transcription processes run in private temporary directories. The selected model ID maps to an operator-configured directory and supplies no filesystem path from the request.
