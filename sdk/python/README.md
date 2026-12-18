# TinyDot Python SDK

Use the standard-library client to call a running TinyDot instance from Python 3.11 or later. Install from the repository root in a virtual environment.

```sh
python -m pip install ./sdk/python
```

The installed client has no dependencies. Building from source needs setuptools 77 or later. To install offline, use a wheel built in advance. TinyDot still needs the worker and model files for each inference operation. [TinyDot setup](https://github.com/Mohan99633/TinyDot/blob/main/docs/development/setup.md)

```python
from tinydot import PipelineDefinition, TinyDotClient

client = TinyDotClient()
print(client.health()["status"])
print([model["id"] for model in client.models()])

definition: PipelineDefinition = {
    "schemaVersion": 1,
    "id": "reference",
    "task": "retrieval",
    "embeddingModel": "bge-small-en-v1.5:q4_k_m",
    "rerankingModel": "jina-reranker-v1-tiny-en:q4_k_m",
    "candidateCount": 3,
    "topN": 1,
}
passages = ["Bread dough rises.", "A compass points north."]
client.save_pipeline(definition)
run = client.run_pipeline("reference", "What points north?", passages)
print(passages[run["results"][0]["index"]])
```

To run the same saved pipeline with scanned pages, call `client.scan_pipeline("reference", query, pages)`. Each page has a byte string in `image` and either `image/png` or `image/jpeg` in `media_type`. The result includes `documents`, the extracted text in upload order.

Use `client.voice_pipeline("reference", audio, passages)` with recording bytes to search text passages. The result includes the transcribed `query`. Pass `transcription_model="whisper-tiny-en"` to select the configured Whisper worker.

The client also supports buffered text generation, chat, embeddings, reranking, image understanding, OCR, speech, and transcription. Chat, embeddings, and reranking return the API's JSON response. Generation, image understanding, OCR, and transcription return text. Speech returns audio bytes. Streaming is available directly through the HTTP API. [HTTP API](https://github.com/Mohan99633/TinyDot/blob/main/docs/development/api.md)

The default origin is `http://127.0.0.1:8080`. To use a different port, pass its complete origin to `TinyDotClient`. For an authenticated remote runtime, pass its HTTPS origin and the configured runtime password via the `password` argument. The client applies native Basic or compatible Bearer authentication as appropriate and does not follow redirects.

Catch `TinyDotError` to inspect a response's HTTP `status` and `message`. Connection and timeout failures use Python's standard exceptions. The default socket timeout is 150 seconds and can be changed via the `timeout` argument.

## Edit a pipeline

Keep the original definition unchanged and pass a modified copy as the second argument. Both IDs must match. If the saved settings differ or the pipeline was deleted, the runtime returns HTTP 409. Review the latest definition before retrying.

```python
original = client.get_pipeline("reference")
updated = client.update_pipeline(original, {**original, "topN": 1})
```
