# Developer setup

Use Go 1.25+, GCC or Clang with CGO, and Node.js 24 with its npm. Use the patched Go 1.27.5 release toolchain for distribution builds. The build uses npm’s lockfile and Go checksums. From the repository root:

```sh
make install-web
make test
make race
make vet
make build
```

In Codex Cloud, activate the saved workspace tools with `source /workspace/.tinydot-tools/activate.sh`. If module verification cannot write the default Go workspace, set `GOPATH=/workspace/.tinydot-tools/gopath`.

The development Vite server uses port 5173 and proxies `/api` to loopback port 8090. In separate terminals, run:

```sh
./bin/tinydot serve --port 8090
npm --prefix web run dev -- --host 127.0.0.1
```

For a private Cloud preview of the production executable, bind it to `0.0.0.0:8090` with `--allow-remote --allowed-host EXACT_HOST` and set `TINYDOT_PASSWORD` in the process environment. Use a TLS-terminating ingress that preserves the allowed hostname. Authenticate as `tinydot`. Keep Vite on loopback for private iteration or tunnel it through an authenticated preview with an exact allowed hostname configured through `__VITE_ADDITIONAL_SERVER_ALLOWED_HOSTS`. Cloud reserves port 8080. Standard local production starts on loopback port 8080.

## Build the CPU worker

The adapter was exercised against llama.cpp tag `b8999` at commit `b97ebdc98f6053604a19d861c08d8087601b96e0`. Build the worker outside this checkout and keep its shared libraries beside the binary if the build emits them.

```sh
git clone --depth 1 --branch b8999 https://github.com/ggml-org/llama.cpp.git
cd llama.cpp
git rev-parse HEAD
cmake -S . -B build -DCMAKE_BUILD_TYPE=Release -DGGML_NATIVE=OFF -DGGML_OPENMP=OFF -DLLAMA_CURL=OFF -DLLAMA_BUILD_TESTS=OFF -DLLAMA_BUILD_EXAMPLES=OFF
cmake --build build --target llama-completion --parallel 4
```

Compare the printed revision with the pinned commit before using the result. This x86 build enables instruction extensions such as AVX2 by default. Build with CPU flags appropriate to the target machine. Set `TINYDOT_LLAMA` to the absolute trusted worker path. Configure `TINYDOT_HOME` for an independent model-data directory.

The opt-in test accepts an existing compatible GGUF file via `TINYDOT_TEST_GGUF` and a worker path via `TINYDOT_TEST_LLAMA`. It does not download models:

```sh
go test -v ./internal/backend -run TestRealLlama
```

To reproduce the adapter smoke check without downloading a pretrained model, use the optional trained bigram fixture. This checks real llama.cpp execution and local artifact handling. Its output is unsuitable for model quality comparisons.

```sh
PYTHONPATH=/path/to/llama.cpp/gguf-py uv run --with numpy==2.3.5 \
  python tests/fixtures/train_bigram.py /tmp/tinydot-fixture.gguf
TINYDOT_TEST_LLAMA=/path/to/llama-completion TINYDOT_TEST_GGUF=/tmp/tinydot-fixture.gguf \
  go test -v ./internal/backend -run TestRealLlama
```

## Optional resident CPU worker on Linux

Build `llama-server` from the same pinned llama.cpp checkout. Reuse the CPU build flags above and configure with `-DLLAMA_BUILD_WEBUI=OFF` before building the additional target.

```sh
cmake --build build --target llama-server --parallel 4
TINYDOT_LLAMA_SERVER=/absolute/path/to/llama-server ./bin/tinydot serve --keep-alive 30s
```

`serve` loads one installed artifact on its first text request. Requests for the same artifact reuse the loaded worker through a private Unix socket. TinyDot unloads the worker after the configured idle period, on an artifact switch, on cancellation during generation, or when the daemon shuts down. The idle timeout defaults to 30 seconds and accepts 1 second through 10 minutes. Completed requests restart the idle timer. Prompt-cache reuse is disabled. The standalone `run` command and the default daemon configuration use `llama-completion` with a fresh process for each request.

Run `tinydot unload` to release the idle worker immediately, or `tinydot unload MODEL` to release it only if the installed artifact matches. The command contacts the daemon at `127.0.0.1:8080` and accepts `--port` for a different local port. If text work is active or queued, retry after it finishes. Installed files remain available for the next request.

## Optional CPU embedding worker

Use the same pinned llama.cpp checkout as text inference. Configure it with `-DLLAMA_BUILD_EXAMPLES=ON` and build `llama-embedding`. Pull the pinned BGE model once, then run inference through `/v1/embeddings` using the downloaded local artifact.

```sh
cmake -S . -B build -DLLAMA_BUILD_EXAMPLES=ON -DGGML_METAL=OFF -DGGML_BLAS=OFF -DGGML_ACCELERATE=OFF
cmake --build build --target llama-embedding --parallel 4
./bin/tinydot pull examples/bge-small-en-v1.5-q4_k_m.json
TINYDOT_LLAMA_EMBEDDING=/absolute/path/to/llama-embedding ./bin/tinydot serve
```

The opt-in worker runs on CPU and uses CLS pooling with L2 normalization for the BERT embeddings model. The CPU verification build disables BLAS and Apple's Accelerate framework to use the default GGML kernels across platforms. TinyDot also disables weight repacking when launching the worker. [Embedding request format](api.md#embeddings)

The pinned macOS worker can exit successfully with incomplete JSON. If batch output is malformed, TinyDot retries the inputs individually and preserves their original order. Each individual input can make up to three attempts within the original request deadline. Every returned vector still has to pass the shape and normalization checks.

The same executable supports reranking. Pull the pinned Jina model into the local store before using `/v1/rerank`. [Reranking request format](api.md#reranking)

```sh
./bin/tinydot pull examples/jina-reranker-v1-tiny-en-q4_k_m.json
```

## Optional CPU vision worker

From the same pinned llama.cpp checkout, build `llama-mtmd-cli`. TinyDot pulls the pinned SmolVLM model and its vision projector, about 279 MB combined. Inference uses the installed pair offline. [Image understanding API](api.md#image-understanding)

```sh
cmake --build build --target llama-mtmd-cli --parallel 4
./bin/tinydot pull examples/smolvlm-256m-instruct-q8_0.json
TINYDOT_LLAMA_MTMD=/absolute/path/to/llama-mtmd-cli ./bin/tinydot serve
```

In the embedded Web UI, open **Vision**, select an installed vision model, choose a PNG or JPEG, and enter a question. You can cancel an active request and retry with the same image and question.

## Optional OCR worker

Install Tesseract and its English language data using your OS package manager. Set `TINYDOT_TESSERACT` to the absolute path of the executable. TinyDot reads the image locally and returns the recognized text as JSON.

```sh
TINYDOT_TESSERACT=/usr/bin/tesseract ./bin/tinydot ocr page.png
TINYDOT_TESSERACT=/usr/bin/tesseract ./bin/tinydot serve
```

In the Web UI, open **OCR** and upload a PNG or JPEG. The API accepts the same image formats. [OCR endpoint](api.md#optical-character-recognition)

## Optional speech worker

Install eSpeak NG and its matching voice data from your OS package manager. TinyDot uses `espeak-ng` on PATH by default and accepts an explicit `TINYDOT_ESPEAK` executable path. Linux validation used eSpeak NG 1.52.0. To run the optional real worker test, set `TINYDOT_TEST_ESPEAK` to the executable path and run `go test -v ./internal/backend -run TestRealSpeech`.

## Optional transcription worker

Create an isolated Python environment for PocketSphinx. TinyDot starts this worker only when `TINYDOT_STT_PYTHON` is set.

```sh
uv venv --python 3.12 /path/to/tinydot-stt
uv pip install --python /path/to/tinydot-stt/bin/python pocketsphinx==5.0.4
export TINYDOT_STT_PYTHON=/path/to/tinydot-stt/bin/python
```

The wheel includes the US English model and needs no model download at inference time. For the opt-in test, use the [PocketSphinx v5.0.4 goforward fixture](https://github.com/cmusphinx/pocketsphinx/blob/v5.0.4/test/data/goforward.raw). Its raw SHA-256 is `f15c60ec54059d8b66e410d0064945a0b0a04ea56e1ddca1958e493c0cf70e71`. Wrap its samples in a 16 kHz, mono, 16-bit PCM WAV. Set `TINYDOT_TEST_STT_WAV` to that WAV and `TINYDOT_TEST_STT_PYTHON` to the worker Python executable, then run `go test -v ./internal/backend -run TestRealTranscription`.

### Optional compressed audio

Set `TINYDOT_FFMPEG` to a trusted FFmpeg executable with MP3, FLAC, Vorbis, and Opus decoding support. TinyDot sends recognized audio containers through an offline pipe and normalizes them to mono 16 kHz PCM for PocketSphinx. PCM WAV transcription stays available without FFmpeg. For synthesized MP3 and FLAC, the FFmpeg executable must also include the `libmp3lame` and `flac` encoders. Restart the server after configuring FFmpeg. CLI invocations read the current environment.

Linux validation used Debian FFmpeg 7.1.5. To repeat the compressed fixture test, also set `TINYDOT_TEST_FFMPEG` to FFmpeg with the libmp3lame, libopus, and libvorbis encoders, then run `go test -v ./internal/backend -run TestRealCompressedTranscription` with the same fixture and Python variables as the WAV test.

To repeat the compressed synthesis test, set `TINYDOT_TEST_FFMPEG` and `TINYDOT_TEST_ESPEAK` and run `go test -v ./internal/backend -run TestRealCompressedSpeech`.

## Optional neural speech worker

Piper Amy is a single-speaker US English VITS voice. The worker runs on CPU through sherpa-onnx. In a directory outside this checkout, install the pinned Python wheel and download the pinned upstream model archive:

```sh
uv venv --python 3.12 piper-worker
uv pip install --python piper-worker/bin/python sherpa-onnx==1.12.40
curl -fL https://github.com/k2-fsa/sherpa-onnx/releases/download/tts-models/vits-piper-en_US-amy-low.tar.bz2 -o amy.tar.bz2
printf '%s  %s\n' c70f5284a09a7fd4ed203b39b2ff51cac1432b422b852eb647b481dade3cf639 amy.tar.bz2 | sha256sum -c -
```

Extract only after the checksum matches. `piper-worker/bin/python -m tarfile --filter=data -e amy.tar.bz2` applies the data-only extraction filter. Keep the model files and `espeak-ng-data` together in the extracted directory.

```sh
export TINYDOT_PIPER_PYTHON="$PWD/piper-worker/bin/python"
export TINYDOT_PIPER_MODEL_DIR="$PWD/vits-piper-en_US-amy-low"
```

Restart the server to show the Piper Amy model in the Speech view, or pass `speak --model piper-amy` on the CLI. TinyDot verifies the pinned ONNX model and token file before launching the worker. Synthesis uses local assets. See the upstream archive's model card and dataset terms before any redistribution. To repeat the opt-in test, set `TINYDOT_TEST_PIPER_PYTHON` and `TINYDOT_TEST_PIPER_MODEL_DIR`, then run `go test -v ./internal/backend -run TestRealPiperSpeech`.

## Optional Whisper tiny.en worker

Use Python 3.12 with `sherpa-onnx==1.12.40`, the same package version as the Piper worker. Create the environment and download the archive outside the TinyDot checkout. The archive is approximately 118 MB. TinyDot uses only its quantized ONNX encoder, decoder, and token file.

```sh
uv venv --python 3.12 whisper-worker
uv pip install --python whisper-worker/bin/python sherpa-onnx==1.12.40
curl -fL https://github.com/k2-fsa/sherpa-onnx/releases/download/asr-models/sherpa-onnx-whisper-tiny.en.tar.bz2 -o tiny.en.tar.bz2
printf '%s  %s\n' 2bd6cf965c8bb3e068ef9fa2191387ee63a9dfa2a4e37582a8109641c20005dd tiny.en.tar.bz2 | sha256sum -c -
whisper-worker/bin/python - <<'PYTHON'
import tarfile
root = "sherpa-onnx-whisper-tiny.en/"
names = ("tiny.en-encoder.int8.onnx", "tiny.en-decoder.int8.onnx", "tiny.en-tokens.txt")
with tarfile.open("tiny.en.tar.bz2") as archive:
    entries = [archive.getmember(root + name) for name in names]
    if not all(entry.isfile() for entry in entries):
        raise ValueError("unexpected model archive entries")
    archive.extractall(members=entries, filter="data")
PYTHON
export TINYDOT_WHISPER_PYTHON="$PWD/whisper-worker/bin/python"
export TINYDOT_WHISPER_MODEL_DIR="$PWD/sherpa-onnx-whisper-tiny.en"
```

The archive hash pins the tested GitHub release asset. TinyDot separately verifies each model file against the encoder and decoder LFS SHA-256 values and token bytes from the [pinned upstream Hub revision](https://huggingface.co/csukuangfj/sherpa-onnx-whisper-tiny.en/tree/d026532c022fa99fd789d6b32446a1df7b6bfc43) before running the worker. Use `tinydot transcribe --model whisper-tiny-en recording.wav` or restart the server and select Whisper tiny.en in the Speech view. The model runs in English on CPU. Recordings up to 60 seconds are accepted. TinyDot divides audio longer than 30 seconds into segments of at most 30 seconds, preferring a quiet split near the midpoint. It trims only digital silence at segment edges and joins text in order. Continuous speech that crosses a cut can lose words; no timestamps are returned.

For the opt-in test, set `TINYDOT_TEST_WHISPER_PYTHON`, `TINYDOT_TEST_WHISPER_MODEL_DIR`, and `TINYDOT_TEST_STT_WAV` (the goforward fixture above), then run `go test -v ./internal/backend -run TestRealWhisper`. Review upstream Whisper, sherpa-onnx, and model distribution terms before redistributing assets.
