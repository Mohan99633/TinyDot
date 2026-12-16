# Roadmap

## Seven-day v0.1 release plan

**Target date:** December 13, 2026. **First supported platform:** Linux x86-64 CPU.

The release scope is local text generation and chat, text-to-speech, and speech-to-text through the CLI, embedded Web UI, and documented HTTP endpoints. Validate one supported public model for each modality and keep the runtime usable offline after model installation. Use the existing memory checks, GGUF variant selection, cancellation, and idle unloading. Take only release-blocking fixes during this sprint.

| Day | Work | Exit evidence |
| --- | --- | --- |
| 1 | Freeze the release scope, rerun the local checks, and pin a small public instruction-tuned GGUF. | Build and tests passed. The [SmolLM2-135M-Instruct Q4_0 manifest](examples/smollm2-135m-instruct-q4_0.json) records upstream metadata. Cloud blocks the artifact CDN. |
| 2 | Pull the pinned GGUF through TinyDot. Verify the digest against upstream metadata and run the real CPU worker through the CLI, Web UI, and compatible chat API. | [Hosted verification](https://github.com/Mohan99633/TinyDot/actions/runs/47668084230) passed the pinned SmolLM2 download, checksum, CLI chat, chat API, and Chromium UI checks. |
| 3 | Retest the pinned Piper Amy and Whisper tiny.en workflows. Check offline text and speech inference after installation, including CLI and API errors. | Piper produced valid WAV and Whisper transcribed a recorded fixture. The CLI worker processes made no IPv4 or IPv6 connection attempts in the local smoke test. |
| 4 | Exercise stream cancellation, queue backpressure, memory admission, variant selection, idle unloading, and HTTP access controls. Fix failures that block the release. | Targeted regression tests and documented results on the supported platform. |
| 5 | Prepare a Linux x86-64 binary archive with SHA-256, license notices, and concise setup instructions. Document how to obtain the worker binaries and model assets separately. | `0.1.0-rc.1` builds reproducibly on Debian 13. The archive passed text and speech checks in a separate Linux 6.1 guest with Debian 12 glibc. The [manual hosted workflow](.github/workflows/verify-linux-release.yml) prepares the two-runner package and public-model check. |
| 6 | Freeze a release candidate. Run the production build, Go race tests and vet, Python tests, and end-to-end CLI and browser checks. Record known limitations. | The local suites and [hosted CI matrix](https://github.com/Mohan99633/TinyDot/actions/runs/47668083244) passed at `f484fd9`. |
| 7 | Review the release gates and prepare release notes. Publish after the gates pass and publication is authorized. | [v0.1.0 shipped](https://github.com/Mohan99633/TinyDot/releases/tag/v0.1.0) on December 7, 2026, with the Linux x86-64 archive and SHA-256 file. |

### Release gates

- A public instruction-tuned GGUF passes TinyDot download, SHA-256 verification, and real CPU inference. Validate the model license and pin the exact artifact revision. If Cloud egress blocks the route, use an approved Cloud policy change or run the complete pull on an authorized environment. A local import can validate inference while access is pending.
- Pinned TTS and STT produce valid audio and a genuine transcript. Text and speech run offline once installed.
- The executable serves the API and Web UI on the same loopback port. The supported workflows pass their release checks, including cancellation, model unloading, and HTTP access controls.
- The Linux archive starts from a clean environment and includes checksums, license notices, and setup instructions.

## Remaining engineering phases

The Linux CPU MVP and its v0.1.1 update have shipped. The current review work covers the v0.2 CPU increment. Finish its distribution and verification before expanding the supported release scope. [Current evidence](STATUS.md) · [Platform and model compatibility](docs/development/compatibility.md)

| Phase | Evidence so far | Remaining completion gates |
| --- | --- | --- |
| 3. Hardware intelligence | CPU admission, memory pressure recovery, installed quantization selection, resident worker unloading, a pinned CPU chat benchmark, and Linux accelerator device diagnostics | Validate accelerator detection and offloading on supported devices. Measure resource use and document the behavior of each supported execution profile. |
| 4. Multimodal expansion | Offline speech, OCR, embeddings, reranking, and single-image understanding with pinned models | Exercise supported workflows on their release platforms. Add real-model image generation, voice cloning, and broader audio coverage with licensed fixtures and reproducible checks. |
| 5. Universal ecosystem | Pinned model manifests, documented local HTTP endpoints, Python and JavaScript developer SDKs, and an embedded workspace for saved retrieval with scanned pages, spoken queries, and optional cited answers | Add orchestration for additional typed stages and a general workflow editor, a backend plugin SDK, and community manifest workflows. |
| 6. Advanced computation | CPU baseline for comparing future backends | Implement and validate video and music generation, advanced audio processing, additional accelerators, and multi-GPU inference. |
| 7. Production maturity | Published Linux archives and unsigned macOS and Windows installers tested on hosted runners | Complete release packaging and signing, compatibility testing on real hardware, stable API coverage, security review, performance comparisons, and release documentation. |
