# TinyDot for Linux x86-64

The archive contains the TinyDot executable, embedded Web UI, pinned model manifests, and license notices. The executable needs a Linux x86-64 system with a compatible glibc. Obtain the optional inference executables and model files separately using `docs/development/setup.md` from the archive.

## Start a local chat

From the extracted directory, run `bash quickstart.sh` for SmolLM2 135M. Use `bash quickstart.sh small` for SmolLM2 360M, `bash quickstart.sh qwen` for Qwen2.5 0.5B, or `bash quickstart.sh coder` for Qwen2.5 Coder 0.5B. Open **Chat** at http://127.0.0.1:8080 and select the installed model. To change the port run `TINYDOT_PORT=8090 bash quickstart.sh`. Stop with Ctrl+C.

To browse the full catalog offline, run `bash quickstart.sh list`. Pass an exact ID, for example `bash quickstart.sh qwen3-0.6b`. Use `./tinydot catalog qwen3-0.6b` to inspect the pinned manifest. Review the model card and license before downloading. In the browser, **Model hub** lets you filter and pull additional chat models. See the catalog guide in `docs/development/models.md`.

The launcher uses Bash, curl, tar, gzip and sha256sum. The default llama.cpp b8999 Linux x86-64 CPU worker needs a compatible glibc, OpenSSL 3 and libgomp. On first use, the launcher downloads a checksum-pinned archive from GitHub into `$XDG_CACHE_HOME/tinydot` (default `~/.cache/tinydot`). It checks the archive again on each start, extracts the worker into a temporary directory under this cache and removes the temporary directory on exit. Model downloads come from pinned Hugging Face revisions. TinyDot checks the local model cache before downloading. The default worker uses a private socket and a 30-second keep-alive.

For an existing trusted worker, set `TINYDOT_LLAMA` to its absolute path to skip the worker download. To start without any downloads, follow the manual steps below.

## Verify and start

Run `sha256sum -c` with the `.tar.gz.sha256` file beside the archive. Extract the archive and run these commands from the extracted directory.

```sh
./tinydot version
./tinydot doctor
./tinydot serve
```

Open `http://127.0.0.1:8080` to access the Web UI and API. `serve --port PORT` selects a different port. Set `TINYDOT_HOME` to use a separate local model store.

## Install a text model

Set `TINYDOT_LLAMA` to the absolute path of the trusted `llama-completion` worker. The pinned example manifest records the expected artifact size, SHA-256, and source revision.

```sh
./tinydot pull examples/smollm2-135m-instruct-q4_0.json
./tinydot chat smollm2-135m-instruct:q4_0 'Explain how a compass works.'
```

See `docs/development/setup.md` for Piper Amy and Whisper tiny.en installation, `docs/development/api.md` for the local API, and `licenses/` for the compiled runtime and embedded UI notices.

## Try the included retrieval workflow

Check the three manifests without downloading anything. From the extracted directory, run

```sh
./tinydot validate --pipeline examples/pipelines/reference.json \
  examples/bge-small-en-v1.5-q4_k_m.json examples/jina-reranker-v1-tiny-en-q4_k_m.json \
  examples/smollm2-135m-instruct-q4_0.json
```

These three artifacts total 149,959,488 bytes. Review their licenses, then use `./tinydot pull` with each manifest you still need. Configure `TINYDOT_LLAMA_EMBEDDING` and `TINYDOT_LLAMA` as described in the [worker setup guide](docs/development/setup.md) before starting the server.

In **Pipelines**, import `examples/pipelines/reference.json`. Ask “How does a compass find north?” and enter the following passages, one per line.

```text
Bread dough rises in a warm room.
A compass needle aligns with the Earth's magnetic field and points north.
Oceans cover most of the Earth.
```

Run the pipeline and check whether passage two ranks first. The model may abstain. A citation identifies a source and does not guarantee factual accuracy.

## Verify the release model

With Python 3.11 or later and the compatible worker configured, run the release check from the extracted archive:

```sh
python3 scripts/verify-release-model.py ./tinydot examples/smollm2-135m-instruct-q4_0.json
```

The check uses a fresh temporary store. It downloads the pinned artifact, measures its size and SHA-256 independently, and checks CLI inference and the local chat API. The JSON result records the install method, exact revision, and digest. Use `--local-artifact /path/to/model.gguf` to verify inference from a supplied file. With Playwright installed, `--chromium /path/to/chromium` also exercises a chat turn in the embedded Web UI. `--streaming` checks streaming, cancellation, and request recovery.

For the saved retrieval check, configure `TINYDOT_LLAMA_EMBEDDING` and add `--retrieval examples/bge-small-en-v1.5-q4_k_m.json examples/jina-reranker-v1-tiny-en-q4_k_m.json`. The check verifies both downloads, the ranked result, and the answer stage against the packaged daemon.

To include scanned retrieval, configure `TINYDOT_TESSERACT` with English language data and add `--scan` to the command with both `--retrieval` and `--chromium`. Chromium renders the input pages. The check verifies extracted text in upload order, the top-ranked page, and the answer citation contract.

To check spoken retrieval and playback, configure `TINYDOT_STT_PYTHON` with PocketSphinx 5.0.4 and `TINYDOT_ESPEAK` with eSpeak NG. Add `--voice /path/to/goforward.raw` alongside `--retrieval` and `--chromium`. Use the [original raw recording](https://github.com/cmusphinx/pocketsphinx/blob/v5.0.4/test/data/goforward.raw). The verifier checks its SHA-256 and wraps it in a WAV file in memory. Chromium uploads the recording and checks the transcript, top passage, citation, narration request, and playback event. If the spoken command yields no verified answer, the check requires the playback controls to be absent, then runs the compass question separately for playback. The report records the spoken answer status and which input produced the narrated answer. At least one answer must be cited and play in Chromium. The check measures neither speech quality nor general answer accuracy.

## Build the archive from source

From a source checkout on Linux x86-64, prepare the Go, CGO, and Node.js toolchain, then run `make install-web` followed by `make package-linux VERSION=0.1.1`. The archive and SHA-256 file appear in `bin/`. Build on the oldest glibc version you plan to support and verify the archive on that target.

To stage assets on GitHub, create a draft targeting the full source commit SHA. Run `Verify Linux release candidate` at that commit with the draft tag in `draft_release_tag`. The workflow builds the version from the tag, runs the archive, chat, retrieval, and CPU benchmark checks, and uploads the checked archive and checksum to the draft for review.
