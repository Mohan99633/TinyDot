# Local AI ecosystem survey

Reviewed public repository README and license files during the foundation work. This is a source review. Installation size, idle memory, performance, and supported-hardware comparisons require pinned builds and equivalent workloads.

| Project | Public scope reviewed | Relevance to TinyDot | Upstream license checked |
| --- | --- | --- | --- |
| [Ollama](https://github.com/ollama/ollama) | Packaged local runtime, CLI, libraries, and model workflows | Benchmark the install-to-first-response path and API ergonomics | MIT |
| [LocalAI](https://github.com/mudler/LocalAI) | Model gallery, API, and backend installation paths with documented accelerator options | Compare on-demand backend packaging and configuration | MIT |
| [Xinference](https://github.com/xorbitsai/inference) | Model serving with explicit model launch, worker deployment, and client APIs | Study model lifecycle, multi-model scheduling, and discovery | Apache-2.0 |
| [llama.cpp](https://github.com/ggml-org/llama.cpp) | GGUF inference, quantization, CPU and accelerator builds, API server | Reuse the CPU completion executable for the first slice | MIT |
| [vLLM](https://github.com/vllm-project/vllm) | Throughput-oriented LLM serving, scheduling, and serving APIs | Evaluate later for supported high-throughput accelerator workloads | Apache-2.0 |
| [Lemonade](https://github.com/lemonade-sdk/lemonade) | Model library, platform-specific backends, speech and image commands | Compare transparent device selection and multi-modality workflows | Apache-2.0 |
| [Jan](https://github.com/janhq/jan) | Desktop application, local inference setup, and cross-platform development | Compare local-first onboarding and desktop UX | Apache-2.0 |
| [GPT4All](https://github.com/nomic-ai/gpt4all) | Local desktop workflow, Python package, and integrations | Compare CPU usability and first-model experience | MIT |
| [Open WebUI](https://github.com/open-webui/open-webui) | Self-hosted UI, provider integration, and desktop and server installation | UI benchmark. Review branding and license requirements before any reuse | Open WebUI License |
| [Transformers](https://github.com/huggingface/transformers) | Model definitions, inference and serving, training, and optimization | Candidate isolated Python worker where runtime needs its broad model support | Apache-2.0 |
| [ONNX Runtime](https://onnxruntime.ai/docs/) | Candidate inference engine for portable graph-based audio and vision models | Evaluate per-model operators, execution providers, and distribution | Primary source unavailable in this environment; verify before integration |
| [whisper.cpp](https://github.com/ggml-org/whisper.cpp) | Local audio transcription, quantization, and CPU build instructions | Candidate for the first speech-to-text adapter | MIT |
| [MLX](https://github.com/ml-explore/mlx) | Apple silicon array and ML framework | Candidate architecture-specific worker, pending real Mac testing | MIT |
| [Diffusers](https://github.com/huggingface/diffusers) | Diffusion pipelines and PyTorch and Apple Silicon guidance | Candidate optional image-generation worker | Apache-2.0 |

## Decisions and research follow-up

Reuse existing tensor engines. Develop TinyDot’s model provenance, execution selection, and resource coordination in the control plane. Model discovery, quantization, and accelerator support already exist in parts of the ecosystem. Compare the clarity of decisions and recovery from failure with equivalent test cases before asserting a gap.

Future evaluation should measure compressed distribution size, installed footprint, startup, idle peak and steady-state RSS, time to first token, throughput, device support, concurrent model capacity, dependency friction, offline behavior, and security boundaries. Pin engine and model versions, use the same model and context where comparable, and record platform and license constraints. No comparative benchmark has been executed.
