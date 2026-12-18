# TinyDot JavaScript SDK

Use the ESM client from Node.js 22 or later. It includes TypeScript declarations and uses built-in Fetch APIs. From the repository root, build a package and install the resulting tarball in your application.

```sh
mkdir -p bin
npm --prefix sdk/javascript ci
npm pack ./sdk/javascript --pack-destination "$PWD/bin"
npm install ./bin/tinydot-sdk-0.2.0-rc.4.tgz
```

The build needs TypeScript. The installed package has no dependencies. TinyDot still needs the model files and workers for each inference operation. [TinyDot setup](https://github.com/Mohan99633/TinyDot/blob/main/docs/development/setup.md)

```js
import { TinyDotClient } from "tinydot-sdk";

const client = new TinyDotClient();
console.log(await client.health());
console.log((await client.models()).map(model => model.id));

const passages = ["Bread dough rises.", "A compass points north."];
await client.savePipeline({
  schemaVersion: 1,
  id: "reference",
  task: "retrieval",
  embeddingModel: "bge-small-en-v1.5:q4_k_m",
  rerankingModel: "jina-reranker-v1-tiny-en:q4_k_m",
  candidateCount: 3,
  topN: 1,
});
const run = await client.runPipeline("reference", "What points north?", passages);
console.log(passages[run.results[0].index]);
```

To scan images with a saved pipeline, use `client.scanPipeline("reference", query, images)` with an array of PNG or JPEG `Blob` objects. Set each blob's media type. The response includes `documents`, the extracted text in upload order.

Use `client.voicePipeline("reference", audio, passages)` with a recording `Blob` to search text passages. The result includes the transcribed `query`. Pass `{ transcriptionModel: "whisper-tiny-en" }` as the final argument to select the configured Whisper worker.

The default origin is `http://127.0.0.1:8080`. Use the `baseURL` option to connect to another port or HTTPS origin. Set `password` for an authenticated remote runtime. The client refuses to send that password over remote HTTP and rejects redirects. Requests accept an `AbortSignal` through their final options argument. The default timeout is 150 seconds and can be set with `timeoutMs`.

Use a `Blob` with the appropriate media type for vision, OCR, and transcription inputs. Speech returns an `ArrayBuffer` with audio bytes. HTTP errors use `TinyDotError` with a `status` and `detail` field. Fetch errors retain their standard types. Streaming is available directly through the HTTP API. [HTTP API](https://github.com/Mohan99633/TinyDot/blob/main/docs/development/api.md)

## Edit a pipeline

Keep the original definition unchanged and pass a modified copy as the second argument. Both IDs must match. If the saved settings differ or the pipeline was deleted, the runtime returns HTTP 409. Review the latest definition before retrying.

```javascript
const original = await client.getPipeline("reference");
const updated = await client.updatePipeline(original, { ...original, topN: 1 });
```
