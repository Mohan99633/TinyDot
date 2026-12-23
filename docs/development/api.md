# Native HTTP API

The UI and these endpoints share the runtime origin. The native API is versioned under `/api/v1`. JSON errors use `{"error":"message"}`.

| Method and path | Purpose |
| --- | --- |
| `GET /api/v1/health` | Runtime readiness, version, and whether the worker executable was found |
| `GET /api/v1/hardware` | OS, CPU, and available memory and storage information where reported |
| `GET /api/v1/catalog` | Offline array of `{category, upstream, manifest}` entries. Submit the selected `manifest` to the pull endpoint to install. |
| `GET /api/v1/models` | Local model manifests |
| `POST /api/v1/models/pull` | Install a pinned GGUF manifest and stream progress as newline-delimited JSON. |
| `DELETE /api/v1/models/resident` | Release the idle resident CPU worker and reclaim its memory. |
| `GET /api/v1/registry/search?q=…` | Up to 16 public Hugging Face metadata results. Sends the search term to Hugging Face. |
| `POST /api/v1/audio/speech` | Offline speech synthesis. Accepts `{"text":"…","voice":"en-us","format":"wav"}` and returns audio bytes. |
| `POST /api/v1/audio/transcriptions` | Offline English transcription. Accepts a raw audio body and returns `{"text":"…"}`. |
| `POST /api/v1/ocr` | Offline English text recognition from a raw PNG or JPEG. |
| `POST /api/v1/generate` | Buffered local text completion. Returns `{"text":"…"}`. |
| `POST /api/v1/generate/stream` | Local text completion with live newline-delimited JSON events. |

On Linux, `GET /api/v1/hardware` lists visible character-device interfaces in `acceleratorDevices` when detected. Entries include the device `path` and interface `kind`, with `vendor` or `driver` where identifiable. A single accelerator can expose multiple interfaces. Detection does not validate device access or inference. `tinydot doctor` returns the same profile.

```sh
curl --json '{"model":"example:local","prompt":"Once upon a time","maxTokens":64}' \
  http://localhost:8080/api/v1/generate
```

Generation accepts an 8 KiB UTF-8 prompt and 1–512 new tokens. Native generation, OpenAI-compatible completions, and chat share one CPU text slot and a first-in, first-out queue of up to four waiting requests per server process. A request can wait up to 20 seconds for the slot and then run for up to two minutes. A full queue or an expired wait produces status 429 in a buffered response or a terminal error event after streaming has begun. A memory estimate above the reported available RAM produces 503 or a terminal error. Client disconnect cancels queued or running work. Remote access requires the configured credentials and exact Host, and browser requests must stay same-origin. See the compatibility surface below for OpenAI client usage.

The streaming endpoint accepts the same JSON body:

```sh
curl --no-buffer --json '{"model":"example:local","prompt":"Once upon a time","maxTokens":64}' \
  http://localhost:8080/api/v1/generate/stream
```

The stream starts with `{"stage":"starting"}`. Append the `text` in each `delta` event for a live preview. A terminal `completed` event carries the full normalized `text`, including any tail held back during streaming. A terminal `error` event carries a message in `error` and the corresponding buffered API status in `status`. Ignore `heartbeat` events. Closing the connection cancels generation. The buffered endpoint remains available for clients needing a single JSON response.

Speech defaults to the configured `espeak-ng` worker with voice `en-us` or `en-gb`. Set `model: "piper-amy"` and voice `amy` to use the configured neural worker. Each model uses its default voice when the native request omits `voice`. The optional `format` field accepts `wav` (default), `mp3`, or `flac`. MP3 and FLAC require a configured FFmpeg encoder. The response media types are `audio/wav`, `audio/mpeg`, and `audio/flac` respectively. The endpoint accepts up to 4096 UTF-8 bytes and cancels on client disconnect. It returns 503 when the worker is unavailable and 429 when the speech worker is busy.

```sh
curl --json '{"text":"TinyDot speaks locally.","voice":"en-us"}' \
  http://localhost:8080/api/v1/audio/speech --output speech.wav
```

## Transcription

Transcription accepts mono or stereo 16-bit PCM WAV at 8–48 kHz. With FFmpeg explicitly configured, it also accepts MP3 (`audio/mpeg`), FLAC (`audio/flac`), and Ogg Vorbis or Opus (`audio/ogg`). Audio is limited to 12 MiB per file. PocketSphinx and Whisper tiny.en accept up to 60 decoded seconds. Whisper divides recordings longer than 30 seconds at quiet points when possible, then returns one transcript in recording order. The native endpoint defaults to PocketSphinx. To select Whisper, use `?model=whisper-tiny-en` on the transcription path. Empty recognition returns an empty string. Invalid audio returns 400, oversized bodies 413, and an unavailable worker or required decoder 503. The API cancels the worker on disconnect and caps a transcription at 60 seconds.

```sh
curl -H 'Content-Type: audio/wav' --data-binary @recording.wav \
  http://localhost:8080/api/v1/audio/transcriptions
```

## Resident model unloading

Send `DELETE /api/v1/models/resident` to unload the current resident CPU model. Add `?model=MODEL` to unload only if the resident artifact matches the installed ID. If the daemon selected a smaller variant, use that variant's ID or omit the filter.

The response is `{"unloaded":true}` after the worker exits, or `{"unloaded":false}` if there is no matching resident worker. An unknown model ID returns 404. Active or queued text generation returns 409. The installed files stay on disk, and the next request can load the model again.

## Optical character recognition

Send a PNG or JPEG as the raw request body and set the matching `Content-Type`. The image may be up to 8 MiB and 4,096 pixels per side. TinyDot returns `{"text":"…"}`. A blank image can produce an empty string.

```sh
curl -H 'Content-Type: image/png' --data-binary @page.png http://localhost:8080/api/v1/ocr
```

The endpoint handles one OCR request at a time and ends the worker when the client disconnects or the 30-second deadline expires. It returns 429 while busy and 503 when `TINYDOT_TESSERACT` is unavailable. [OCR worker setup](setup.md#optional-ocr-worker)

## Model pulls

Send the complete v1 model manifest as the JSON request body. The runtime validates the URL and digest and uses the same artifact store and redirect constraints as the CLI. The response is `application/x-ndjson` after the pull has started. Read each line as a JSON object until the terminal `installed` or `error` event. A successful HTTP status indicates that the stream started. The `installed` event confirms checksum verification and inventory registration.

```sh
curl --no-buffer --json @model.json http://localhost:8080/api/v1/models/pull
```

Progress events include `stage`, `model`, `received` bytes, and `total` bytes. Stages include `starting`, `downloading`, `verifying`, and `cached`. Ignore `heartbeat` events. A second active HTTP pull returns 429. Disconnecting cancels the pull; retry with the same manifest to resume any saved partial transfer.

## Image understanding

`POST /api/v1/vision` answers one text prompt about one image with an installed vision-language model. Send `application/json` with `model`, `prompt`, and `image` as a standard base64 string. Use PNG or JPEG up to 4 MiB and 1,024 pixels per side. Prompts are limited to 1,024 UTF-8 bytes. `maxTokens` defaults to 64 and accepts 1 through 128. The response contains `model` and `text`.

```sh
python3 -c 'import base64,json,pathlib,sys; print(json.dumps({"model":"smolvlm-256m-instruct:q8_0","prompt":"What color is the object?","image":base64.b64encode(pathlib.Path(sys.argv[1]).read_bytes()).decode()}))' sample.png |
  curl --json @- http://127.0.0.1:8080/api/v1/vision
```

The local model and projector run in an isolated CPU subprocess. Image requests share the CPU queue with chat, embeddings, and reranking. Client disconnect cancels pending or running inference. [Vision worker setup](setup.md#optional-cpu-vision-worker)

## Local retrieval pipeline

`POST /api/v1/pipelines/retrieval` ranks an in-memory batch of passages using an installed embedding model and an installed reranker. TinyDot embeds the query and passages in one batch, ranks their normalized vectors by cosine similarity, and passes the highest-scoring candidates to the reranker. The response gives both scores and each result's zero-based index in the original `documents` array. An embedding tie preserves input order. A reranking tie preserves shortlist order.

```sh
curl --json '{"embeddingModel":"bge-small-en-v1.5:q4_k_m","rerankingModel":"jina-reranker-v1-tiny-en:q4_k_m","query":"What tool points north?","documents":["Bread dough rises.","A compass points north.","Rain falls from clouds."],"candidateCount":2,"topN":1}' \
  http://127.0.0.1:8080/api/v1/pipelines/retrieval
```

Send 1 to 15 documents of up to 1,536 UTF-8 bytes and a query of up to 512 UTF-8 bytes. Text must fit the selected workers' contexts. `candidateCount` defaults to the smaller of 8 and the document count. `topN` defaults to the smaller of 3 and the shortlist size. Each stage uses the existing CPU queue, and the whole request has a two-minute deadline. A disconnect cancels the current stage. The runtime keeps the passages in request memory and uses the verified local model assets offline. [CPU worker setup](setup.md#optional-cpu-embedding-worker)

### Saved retrieval pipelines

Save a version 1 JSON definition to reuse the same model pair and limits. `candidateCount` can be 1 through 15 and `topN` can be 1 through `candidateCount`. TinyDot stores the definition in the local SQLite database. You can import it before installing its referenced models. Running it requires both models and the configured CPU worker.

```sh
curl --json '{"schemaVersion":1,"id":"docs","task":"retrieval","embeddingModel":"bge-small-en-v1.5:q4_k_m","rerankingModel":"jina-reranker-v1-tiny-en:q4_k_m","candidateCount":8,"topN":3}' \
  http://127.0.0.1:8080/api/v1/pipelines
curl --json '{"query":"What tool points north?","documents":["Bread dough rises.","A compass points north."]}' \
  http://127.0.0.1:8080/api/v1/pipelines/docs/run
```

`GET /api/v1/pipelines` lists definitions by ID. `GET /api/v1/pipelines/docs` returns a definition you can export and save on another TinyDot instance. Repeating the same save succeeds. A different definition with the same ID returns HTTP 409. `DELETE /api/v1/pipelines/docs` removes the definition and returns HTTP 204, including on repeat requests. Runs accept `query` and `documents` and return the same results as ad hoc retrieval. Saved limits act as caps when fewer passages are supplied. Query text and passages stay in request memory.

Open **Pipelines** in the embedded Web UI to select the installed models, set the shortlist and result limits, and save a definition. Select a saved pipeline, enter a query and one passage per line, then run it to see the ranked passages and both scores. The workspace can cancel an active run, download definition JSON, and delete a saved definition.

Choose **Edit** to change a saved pipeline’s models, shortlist size, or result count. **Save changes** keeps the same ID. **Keep as copy** lets you enter another ID without changing the original. If someone else saves a different definition or deletes the pipeline, TinyDot keeps your draft and refreshes the saved list. Cancel the edit to review the current settings or save your draft as a copy.

For programmatic edits, send `PUT /api/v1/pipelines/{id}` with a JSON object containing two full definitions. Set `expected` to the definition returned by GET and `definition` to the replacement. Both IDs must match the path. The request is limited to 8 KiB. A successful update returns the replacement with HTTP 200. Comparison and replacement are atomic. A missing pipeline or different stored settings return HTTP 409. Fetch the latest definition and review the differences before retrying. The comparison uses settings, so a change followed by a revert to identical settings still matches.

Choose **Duplicate** to copy a saved pipeline’s models and limits into a separate form. Enter an unused ID and adjust the settings, then choose **Save pipeline**. Replace any missing models or select **Retrieval only** to omit a missing answer model. Saving or canceling the copy restores your previous creation draft. The original definition stays unchanged.

Use **Import pipeline** to load an exported JSON definition up to 4 KiB. TinyDot checks it with the same validation as an API save. A different definition with an existing ID reports a conflict. Each stage shows its required model ID and marks missing models. You can save the definition first, then open the model inventory to install its dependencies.

#### Optional answer stage

Add `"answerModel":"smollm2-135m-instruct:q4_0"` to a saved definition or choose an installed **Answer model** in the workspace. It must be a local text-generation model with a supported chat template. TinyDot sends the query and up to three top-ranked passages to the configured text worker. The answer budget is 96 tokens, and the two-minute deadline covers all stages.

The run response includes `answer.model` and `answer.status`. A `cited` answer includes `text` and `citations`, a list of zero-based indices into the original input passages. The answer worker uses an output grammar that allows a short answer with leading bracketed references or an explicit abstention. The references are one-based for display and limited to passages supplied to the answer stage. TinyDot validates them again before returning the text. The model can still draw inaccurate conclusions from a cited passage. `insufficient_context` reports explicit abstention. `unverified` withholds output with missing or out-of-range references or missing answer text. Ranked passages remain available in either case.

In the Pipelines workspace, select **Read aloud** on a cited answer to synthesize a local WAV and open the playback controls. The narration omits bracketed reference markers, while the answer keeps its visible citations. TinyDot uses eSpeak NG when available and Piper Amy when it is the only configured engine. Speech synthesis starts on demand and has its own cancel control.

#### Retrieve from scanned pages

`POST /api/v1/pipelines/{id}/scan` runs OCR on one to four PNG or JPEG pages before running the saved retrieval pipeline. Send JSON with a `query` and an ordered `pages` array. Each page contains `mediaType` (`image/png` or `image/jpeg`) and `image` (standard base64). The combined decoded images can be up to 8 MiB. The JSON request can be up to 12 MiB. Each image can be up to 4,096 pixels per side.

Each page supplies one passage. The OCR stage uses the configured Tesseract worker and English language data. If a page yields no text or its text exceeds the retrieval limit of 1,536 UTF-8 bytes, the request returns 400 with the one-based page number. Crop long pages into smaller images if needed. An unsuccessful OCR stage stops the run before retrieval. Only one scanned retrieval request runs at a time. A concurrent request returns 429. The full run has a two-minute deadline after request validation and a disconnect cancels the current stage.

The response has the same fields as `/run` plus `documents`, the recognized text in upload order. Result indices and optional answer citations point to this array. TinyDot handles images and queries in request memory and sends the image bytes to the local OCR worker over standard input. In the Web UI, choose **Scanned pages** as the input source in **Pipelines**, then select the images and run the pipeline.

#### Retrieve with a spoken query

`POST /api/v1/pipelines/{id}/voice` accepts JSON with `audio` (standard base64), `documents` (one to 15 text passages), and an optional `transcriptionModel`. The default is `pocketsphinx`. Select `whisper-tiny-en` to use the pinned Whisper worker. The recording follows the [transcription endpoint's audio limits](#transcription). The JSON body can be up to 17 MiB.

TinyDot transcribes the recording locally and uses the resulting text as the query. A recording with no recognized speech or a query over 512 UTF-8 bytes returns 400 before retrieval. The response adds `query` to the standard retrieval result. Ranking and optional citations use the original document indices. One spoken retrieval request runs at a time across saved pipelines, with a two-minute deadline for transcription and retrieval together. Disconnecting cancels the active stage.

In the Web UI, choose **Spoken query** as the input source, select a recording, and enter the text passages. The workspace shows the query it recognized above the results.

## OpenAI-compatible text

The compatible routes use the same loopback base URL and remote Bearer authentication as the audio routes below.

| Path | Supported operation |
| --- | --- |
| `GET /v1/models` | Lists installed GGUF text models. IDs are exactly the manifest IDs. |
| `GET /v1/models/{model}` | Returns one installed text model's metadata. |
| `POST /v1/completions` | Completes one string prompt using the requested installed model. Set `stream: true` for server-sent events. |
| `POST /v1/chat/completions` | Completes text chat with a model whose local manifest declares `chatTemplate`. Supports buffered replies and SSE. |
| `POST /v1/embeddings` | Returns normalized vectors from an installed BERT embeddings model. |

### Embeddings

Send one text string or an array of up to 16 text strings. Each string accepts up to 2,048 UTF-8 bytes and must fit the worker's 512-token context. The response preserves input order and model ID. Set `encoding_format` to `float` for numeric arrays or `base64` for encoded little-endian float32 vectors. BGE Small English v1.5 returns 384 dimensions. Token-array inputs, output dimension overrides, and token usage counts are outside this subset.

```sh
curl --json '{"model":"bge-small-en-v1.5:q4_k_m","input":["A compass points north.","Bread dough rises."],"encoding_format":"float"}' \
  http://localhost:8080/v1/embeddings
```

Embeddings share the bounded CPU inference queue with text generation. Client disconnect cancels queued or running work. The runtime uses local assets and starts the worker in offline mode. Configure the worker before sending requests. [Embedding worker setup](setup.md#optional-cpu-embedding-worker)

### Reranking

`POST /v1/rerank` scores documents against a query with an installed reranking model. Send a query of up to 512 UTF-8 bytes and 1 to 16 documents of up to 1,536 UTF-8 bytes each. Each query and document pair must fit the worker's 512-token context.

```sh
curl --json '{"model":"jina-reranker-v1-tiny-en:q4_k_m","query":"What tool points north?","documents":["Bread dough rises.","A compass points north."],"top_n":1}' \
  http://localhost:8080/v1/rerank
```

The response contains the model ID and `results` sorted by descending `relevance_score`. Each result's `index` is its zero-based position in the original input. Ties preserve input order. Omit `top_n` for all results or set it to an integer from 1 through the number of documents. Scores depend on the model. The request uses the shared CPU queue, and the worker processes the installed artifact offline. [CPU worker setup](setup.md#optional-cpu-embedding-worker)

### Text completions and chat

The completion request accepts `model`, a string `prompt`, optional `max_tokens` (1–512, default 128), optional `n: 1`, and optional `stream`. Unsupported fields are rejected. The plain completion endpoint accepts one string prompt. Sampling overrides and token usage counts are outside the current text API subset. Model `created` is zero when the local inventory has no creation timestamp.

In streaming mode, append each choice's `text` in order. The final choice includes the last text and a `finish_reason`. A successful stream ends with `data: [DONE]`. A stream that already started can emit a structured error as its final event. Disconnect to cancel the worker.

```python
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:8080/v1", api_key="local-only")
print([model.id for model in client.models.list()])
with client.completions.create(
    model="example:local", prompt="Once upon a time", max_tokens=64, stream=True
) as stream:
    for event in stream:
        print(event.choices[0].text, end="", flush=True)
```

### Chat completions

Choose a model with a manifest declaring the [chat template](models.md#chat-templates) its tokenizer and training expect. Send up to 32 messages with one optional first `system` message, alternating `user` and `assistant` turns, and a final `user` message. Each `content` is a UTF-8 string. The rendered prompt is limited to 8192 bytes. The API rejects reserved template tokens in message content.

Chat accepts either `max_tokens` or `max_completion_tokens` (1–512, default 128), optional `n: 1`, and `stream`. Text content and the three roles above are supported. Tools, multimodal message parts, and sampling overrides are outside this subset. Inspect a model's manifest through the native inventory to see its configured `chatTemplate`.

```python
messages = [
    {"role": "system", "content": "Be concise."},
    {"role": "user", "content": "Name a small planet."},
    {"role": "assistant", "content": "Mercury."},
    {"role": "user", "content": "What makes it small?"},
]
with client.chat.completions.create(
    model="example:chat", messages=messages, max_completion_tokens=64, stream=True
) as stream:
    for event in stream:
        print(event.choices[0].delta.content or "", end="", flush=True)
```

A successful streamed chat begins with an assistant-role delta, sends content deltas, and ends with a finish reason and `[DONE]`. Disconnection cancels generation. The server never selects a different model or template for the request.

## OpenAI-compatible audio

Use `http://127.0.0.1:8080/v1` as the client base URL. A loopback server requires no credential. SDKs that insist on an API key can pass a placeholder such as `local-only`; the SDK sends requests to the configured TinyDot URL. For an explicitly authorized remote bind, pass the configured `TINYDOT_PASSWORD` as the Bearer token over HTTPS. Native routes still use their existing remote authentication.

| Path | Supported request and response |
| --- | --- |
| `POST /v1/audio/speech` | JSON body with `input` and an explicit model and voice. Use `espeak-ng` with `en-us` or `en-gb`, or `piper-amy` with `amy`. Returns WAV by default. Set `response_format` to `wav`, `mp3`, or `flac`. Compressed output requires a configured FFmpeg encoder. Supports normal speed only. |
| `POST /v1/audio/transcriptions` | Multipart `file` and model `pocketsphinx` or `whisper-tiny-en`. English (`language: "en"`), with JSON or plain-text output and optional zero temperature. Input formats and limits match the native endpoint. |

The audio compatibility surface covers the two operations above. Alternative model IDs, formats outside those listed above, timestamps, and SSE are outside the supported subset. Errors on these routes follow the OpenAI error envelope.

```python
from pathlib import Path
from openai import OpenAI

client = OpenAI(base_url="http://127.0.0.1:8080/v1", api_key="local-only")
audio = client.audio.speech.create(
    model="espeak-ng", voice="en-us", input="All AI. All Local.", response_format="wav"
)
Path("speech.wav").write_bytes(audio.content)

transcript = client.audio.transcriptions.create(
    model="pocketsphinx", file=Path("recording.wav"), response_format="json"
)
print(transcript.text)
```
