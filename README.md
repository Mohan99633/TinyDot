# TinyDot

**All AI. All Local.**

Run chat, speech, image understanding, OCR and document retrieval locally. TinyDot serves a browser workspace and HTTP API from one executable. The Linux quick start installs a verified CPU worker and your choice of chat model.

## Quick start for Linux x86-64

Start a local chat with a CPU and about 106 MB of downloads on first use, plus the TinyDot archive. Use Ubuntu 24.04 x86-64 or a compatible Linux system with Bash, curl, tar, gzip, sha256sum, OpenSSL 3 and libgomp. No account, API key, GPU, Docker, Go or Node.js is required.

Copy this block into a terminal in a fresh directory. It downloads the [Linux archive](https://github.com/Mohan99633/TinyDot/releases/download/v0.2.0/tinydot-0.2.0-linux-x86_64.tar.gz), checks its SHA-256 against the published digest and starts TinyDot.

```bash
file=tinydot-0.2.0-linux-x86_64.tar.gz
url=https://github.com/Mohan99633/TinyDot/releases/download/v0.2.0
curl -fLO "$url/$file" &&
echo "80096293faf21427599a4a51ded3de76cac816e5d5c16a15c018348a0cb2e4e5  $file" | sha256sum -c - &&
tar -xzf "$file" &&
cd tinydot-0.2.0-linux-x86_64 &&
bash quickstart.sh
```

Open **[127.0.0.1:8080](http://127.0.0.1:8080)** and select **Chat**. Try “Explain why the sky is blue in two sentences.” Press **Ctrl+C** to stop. Run `bash quickstart.sh` again from the extracted folder to restart. For a different port, use `TINYDOT_PORT=8090 bash quickstart.sh`.

### Choose a chat model

Run one command from the extracted directory, then select that model in Chat. Each command installs only its selected model. Model sizes are rounded decimal megabytes.

| Command | Model | Model download |
| --- | --- | ---: |
| `bash quickstart.sh` | [SmolLM2 135M Instruct](https://huggingface.co/bartowski/SmolLM2-135M-Instruct-GGUF) | 92 MB |
| `bash quickstart.sh small` | [SmolLM2 360M Instruct](https://huggingface.co/bartowski/SmolLM2-360M-Instruct-GGUF) | 271 MB |
| `bash quickstart.sh qwen` | [Qwen2.5 0.5B Instruct](https://huggingface.co/Qwen/Qwen2.5-0.5B-Instruct-GGUF) | 491 MB |
| `bash quickstart.sh coder` | [Qwen2.5 Coder 0.5B Instruct](https://huggingface.co/Qwen/Qwen2.5-Coder-0.5B-Instruct-GGUF) | 491 MB |

The [launcher](https://github.com/Mohan99633/TinyDot/blob/v0.2.0/quickstart.sh) fetches the [llama.cpp b8999 CPU worker](https://github.com/ggml-org/llama.cpp/releases/tag/b8999) from GitHub and a pinned GGUF from Hugging Face. It checks both downloads with SHA-256. Subsequent starts reuse verified files offline. The default worker uses a private local socket and unloads the model after 30 seconds idle. Small models can make mistakes. Review generated code before running it.

For a download-free first look at the UI, run `./tinydot serve` instead of the launcher. Optional features such as speech, vision, and retrieval require separate workers and models.

![TinyDot overview displaying the local runtime and detected hardware](docs/development/tinydot-overview.png)

### Try the local API

Leave the default quick start running. In a second terminal, send a message to SmolLM2 135M.

```sh
curl -sS http://127.0.0.1:8080/v1/chat/completions \
  -H 'Content-Type: application/json' \
  -d '{"model":"smollm2-135m-instruct:q4_0","messages":[{"role":"user","content":"What is a compass?"}],"max_tokens":64}'
```

Read the reply in `choices[0].message.content`. For another model, get its exact ID with `curl -sS http://127.0.0.1:8080/v1/models`. [Release notes and checksum](https://github.com/Mohan99633/TinyDot/releases/tag/v0.2.0) · [Troubleshooting](docs/development/troubleshooting.md)

## Browse the model catalog in a development build

The [source build](#build-from-source) includes a searchable, offline catalog of 100+ chat models. The published v0.2.0 archive above has the original four presets. From this checkout, build the binary and try a model on Linux x86-64.

```sh
make install-web && make build
bash quickstart.sh list
bash quickstart.sh qwen3-0.6b
```

Open **Model hub → Chat model catalog** to choose a quick pick or filter by model, publisher or category. Select a model to see its file size, license label and source links. **Pull model** downloads just that GGUF. Choose the installed model in **Chat**.

| Starting point | Model ID | Download |
| --- | --- | ---: |
| Small chat model | `gemma-3-270m-it` | 242 MiB |
| General chat | `qwen3-0.6b` | 610 MiB |
| Coding | `qwen2.5-coder-1.5b-instruct` | 1,066 MiB |
| Reasoning | `deepseek-r1-distill-qwen-1.5b` | 1,066 MiB |
| Larger instruction model | `qwen3-4b-instruct-2507` | 2,382 MiB |

Sizes are rounded up. RAM requirements are higher. Review the model and GGUF terms before downloading. [Catalog details and limits](docs/development/models.md#built-in-chat-catalog) · [Verification evidence](docs/development/compatibility.md)

## Build from source

Build from source with Go 1.25+, a C compiler with CGO support, and Node.js 24 with npm. The compiled runtime serves the API and Web UI without Node.js.

```sh
make install-web
make build
./bin/tinydot doctor
./bin/tinydot serve
```

Open `http://localhost:8080`. Change the local address with `serve --host` and `--port`. The Model Hub searches public Hugging Face metadata when requested. The runtime status and model inventory work offline.

For local generation, build or obtain a trusted `llama-completion` compatible with [the pinned adapter version](docs/development/setup.md), and configure it with `TINYDOT_LLAMA`:

```sh
./bin/tinydot search tinyllama
./bin/tinydot import model.json model.gguf
./bin/tinydot list
TINYDOT_LLAMA=/absolute/path/to/llama-completion ./bin/tinydot run model-id 'Once upon a time'
```

See the [model manifest guide](docs/development/models.md) for creating a manifest or pulling a verified, revision-pinned public artifact from the CLI or **Installed models** view. The Web UI’s **Generate** view streams text from the same configured worker and supports cancellation. This adapter performs text completion with a single local GGUF file. Open **Chat** to keep a conversation with an installed model that declares a compatible template.

## Retrieval and cited answers

Use **Pipelines** to rank text or scanned pages, search with a spoken query, and optionally read a cited answer aloud. The [reference definition](examples/pipelines/reference.json) connects BGE, Jina, and SmolLM2. [Check the model set offline](docs/development/models.md#check-a-contribution-offline) and [try the workflow](docs/development/linux-release.md#try-the-included-retrieval-workflow).

## Speech synthesis

Install [eSpeak NG](https://github.com/espeak-ng/espeak-ng) and its voice data, or set `TINYDOT_ESPEAK` to a trusted executable. The **Speech** view generates playable, downloadable audio. eSpeak NG offers US or UK English. The optional Piper Amy model adds a neural US English voice. WAV is the default. Set `TINYDOT_FFMPEG` to a trusted FFmpeg executable with MP3 and FLAC encoders to enable those output formats. The CLI writes audio to standard output:

```sh
./bin/tinydot speak --voice en-gb 'All AI. All Local.' > speech.wav
./bin/tinydot speak --format mp3 'All AI. All Local.' > speech.mp3
./bin/tinydot speak --model piper-amy 'All AI. All Local.' > amy.wav
```

See [Piper Amy setup](docs/development/setup.md#optional-neural-speech-worker) for the pinned model and worker installation.

## Speech recognition

Configure the optional [PocketSphinx worker](docs/development/setup.md#optional-transcription-worker), then upload a recording in the **Speech** view or use:

```sh
./bin/tinydot transcribe recording.wav
./bin/tinydot transcribe --model whisper-tiny-en recording.wav
```

PocketSphinx and Whisper tiny.en accept PCM WAV uploads up to 60 seconds and 12 MiB. Whisper splits recordings longer than 30 seconds and joins segment transcripts in order. See the [Whisper setup](docs/development/setup.md#optional-whisper-tinyen-worker). Set `TINYDOT_FFMPEG` to a trusted FFmpeg executable to also accept MP3, FLAC, and Ogg (Vorbis or Opus).

## Runtime and API

```sh
curl http://localhost:8080/api/v1/health
curl http://localhost:8080/api/v1/hardware
curl http://localhost:8080/api/v1/models
```

The service default is loopback. Remote binds require explicit authorization, an exact HTTP Host, and authentication. Clients can also use [OpenAI-compatible text and chat endpoints](docs/development/api.md#openai-compatible-text) or [audio endpoints](docs/development/api.md#openai-compatible-audio). See the [API reference](docs/development/api.md), [architecture](docs/architecture/overview.md), and [security model](SECURITY.md).

Dependency-free clients for buffered inference and saved retrieval pipelines are available for [Python](sdk/python/README.md) and [JavaScript and TypeScript](sdk/javascript/README.md).

Linux x86-64 is the platform validated in the current development environment. See [project status](STATUS.md) for the current model, hardware, and platform evidence, and the [roadmap](ROADMAP.md) for planned capabilities. Contributions are welcome under the [contribution guide](CONTRIBUTING.md).

Apache License 2.0. [License](LICENSE)
