# TinyDot status

**Current milestone:** CPU text runtime and initial Phase 2 speech synthesis and recognition. The Phase 2 release criteria require real public model validation, speech adapters, and broader runtime functionality.

## Implemented

- Go CLI and configurable HTTP runtime, Linux CPU/RAM/storage detection, loopback defaults, and authenticated remote opt-in.
- Public Hugging Face search, v1 Llama GGUF manifests, SQLite inventory, and SHA-256 content-addressed storage. Local import and public artifact pulls share verification. Downloads support bounded HTTPS redirect handling and validated Range resumption.
- CPU llama.cpp text generation with a typed adapter, per-process admission and timeout, cancellation, and offline model execution using local assets. The worker accepts a pinned external executable.
- Embedded React/Vite UI for overview, inventory, public model search, and text generation. The Go executable serves both API and UI.
- Offline speech synthesis through eSpeak NG with US and UK English voices, WAV output, and CLI, API, and Web UI entry points.
- Offline English transcription through PocketSphinx with typed requests, bounded PCM WAV input, and CLI, API, and Web UI entry points.
- Optional FFmpeg decoding for MP3, FLAC, Ogg Vorbis, and Ogg Opus transcription, with PCM WAV available independently.
- Optional pinned Whisper tiny.en English transcription on CPU, selected explicitly through the CLI, native REST, OpenAI-compatible API, or Web UI.
- Optional pinned Piper Amy neural speech through sherpa-onnx, with explicit model selection on CLI, native API, OpenAI-compatible API, and Web UI.
- Optional MP3 and FLAC synthesis output with FFmpeg. The CLI, APIs, and Web UI retain WAV by default.
- OpenAI-compatible audio endpoints for speech synthesis and JSON or text transcription. Remote clients can authenticate the compatible API with the configured runtime password as a Bearer token.
- Unit and integration tests, three-platform GitHub Actions builds, and an opt-in real-worker smoke test.

## Validation

Linux x86-64 Debian 13 Cloud environment, four Go runtime threads, 32 GiB effective RAM, no accelerator device nodes detected. Go 1.27.4, GCC 14.2.0, Node.js 24.22.3. llama.cpp tag `b8999`, commit `b97ebdc98f6053604a19d861c08d8087601b96e0`.

- Go tests, race detector, vet, formatting check, module verification, and production build passed locally.
- Vite production build and npm audit passed. A Chromium test exercised runtime data, Hub search, importing and refreshing the inventory, generating actual text, switching theme, and mobile layout.
- Built llama.cpp from the pinned revision and ran CLI and API-backed inference with a locally trained 120,896-byte bigram GGUF. This checks the real CPU backend and offline artifact path. It provides no pretrained LLM output-quality evidence.
- eSpeak NG 1.52.0 produced valid mono PCM audio via the CLI and HTTP API. Chromium loaded the returned audio and downloaded the WAV.
- PocketSphinx 5.0.4 transcribed the upstream 16 kHz recording as “go forward ten meters” through the CLI, HTTP API, and Chromium UI. Tests also exercised silence and malformed audio. Accuracy outside that fixture is unverified.
- The Piper Amy release archive matched the published SHA-256. The pinned voice produced 16 kHz WAV through the CLI, native API, OpenAI Python client, and Chromium. Browser playback and download passed, and the Go race suite exercised neural MP3 output.
- Whisper segmentation preserved two distinct utterances in source order through the CLI, native API, OpenAI SDK (Opus), and Chromium (WAV) on a 48-second fixture. The CLI also handled the exact 60-second boundary. Tests verified quiet-cut selection, no sample loss during partitioning, and rejection above the duration limit.
- Quantized Whisper tiny.en matched the three pinned file digests. CPU tests transcribed the same upstream recording as “Go forward 10 meters.” through the CLI, native API, OpenAI-compatible API, and Chromium. The SDK also exercised Ogg Opus input. The existing PocketSphinx default and digital silence checks passed.
- FFmpeg 7.1.5 normalized four compressed versions of the upstream fixture. CLI, native REST, and OpenAI client runs returned the expected transcript for each. Chromium verified Ogg Opus upload. Tests reject malformed audio and input longer than 60 decoded seconds.
- eSpeak NG and FFmpeg 7.1.5 produced valid MP3 and FLAC through the CLI, native REST, and OpenAI client. Chromium played and downloaded both formats. The Go race suite exercised both encoders and the WAV fallback.
- OpenAI Python SDK 1.109.1 produced valid 22.05 kHz WAV audio and returned the expected fixture transcript in JSON and text through the loopback service. The SDK decoded unsupported-model errors, and handler tests verified scoped Bearer authentication.
- Public Hugging Face search passed. The public GGUF artifact HEAD request followed a redirect to `us.aws.cdn.hf.co`, where the cloud egress proxy returned HTTP 403. A rule is saved in the environment draft for owner review.
- `govulncheck` launched but could not fetch `vuln.go.dev`. The npm audit returned zero vulnerabilities. Hosted CI, macOS and Windows native runtime behavior, and GPU performance were not exercised from this checkout.

## Core baseline

`python3 benchmarks/core.py bin/tinydot`, five Linux runs of the text-only milestone, with an empty SQLite store and no worker configured. Release-style `-trimpath` binary size: 15,470,520 bytes. Median readiness: 6.53 ms, maximum: 11.67 ms. Median idle RSS: 10,576 KiB, maximum: 10,756 KiB. Readiness is polled every 5 ms and includes process startup and the first successful HTTP request. Initial review thresholds on this same configuration are 24 ms maximum observed readiness and 22 MiB maximum observed idle RSS, approximately twice the baseline maxima. These are control-plane measurements and review thresholds, without portability or performance guarantees.

## Next implementation priorities

1. Apply the Cloud CDN rule, retry public artifact metadata and a pinned, independently verified GGUF download, and run the real worker integration test against the selected model. Validate the model’s license and report the measured result.
2. Evaluate speech-boundary accuracy on longer continuous recordings and additional individually licensed voices.
3. Extend the early memory guard and single-worker slot into resource-aware scheduling. Add adaptive selection, download progress, persistent loading/unloading, and streaming.
4. Validate native build pipelines and installer distribution on Windows, Linux, and macOS. Profile representative workloads before publishing performance claims.

See the [compatibility matrix](docs/development/compatibility.md), [threat model](SECURITY.md), and [roadmap](ROADMAP.md).
