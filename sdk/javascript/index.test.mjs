import assert from "node:assert/strict";
import { createServer } from "node:http";
import { test } from "node:test";
import { TinyDotClient, TinyDotError } from "./dist/index.js";

async function fixture(t) {
  const requests = [];
  const replies = [];
  const server = createServer(async (req, res) => {
    const chunks = [];
    for await (const chunk of req) chunks.push(chunk);
    requests.push({ method: req.method, path: req.url, headers: req.headers, body: Buffer.concat(chunks) });
    const next = replies.shift();
    if (!next) {
      res.writeHead(500).end();
      return;
    }
    const [status, headers, body] = next;
    res.writeHead(status, headers).end(body);
  });
  await new Promise(resolve => server.listen(0, "127.0.0.1", resolve));
  t.after(() => new Promise(resolve => server.close(resolve)));
  return {
    requests, replies, baseURL: `http://127.0.0.1:${server.address().port}`,
    reply(payload, status = 200) {
      replies.push([status, { "Content-Type": "application/json" }, JSON.stringify(payload)]);
    },
  };
}

test("authenticates on native and compatible endpoints and returns HTTP errors", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL, password: "local-password" });
  server.reply({text: "Café"});
  server.reply({error: {message: "missing model"}}, 404);
  assert.equal(await client.generate("fixture:text", "¿Qué?", {maxTokens: 12}), "Café");
  await assert.rejects(client.chat("missing", [{role: "user", content: "Hello"}]), error =>
    error instanceof TinyDotError && error.status === 404 && error.detail === "missing model");
  const [native, compatible] = server.requests;
  assert.equal(native.headers.authorization, "Basic dGlueWRvdDpsb2NhbC1wYXNzd29yZA==");
  assert.deepEqual(JSON.parse(native.body), {model: "fixture:text", prompt: "¿Qué?", maxTokens: 12});
  assert.equal(compatible.headers.authorization, native.headers.authorization);
});

test("executes and deletes a saved pipeline and preserves citation indices", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL });
  const definition = {
    schemaVersion: 1, id: "docs:local", task: "retrieval", embeddingModel: "fixture:embed",
    rerankingModel: "fixture:rank", candidateCount: 2, topN: 1, answerModel: "fixture:text",
  };
  server.reply(definition);
  server.reply({results: [{ index: 1 }], answer: { status: "cited", citations: [1] }});
  server.replies.push([204, {}, ""]);
  assert.deepEqual(await client.savePipeline(definition), definition);
  assert.deepEqual((await client.runPipeline(definition.id, "compass", ["bread", "north"])).answer.citations, [1]);
  assert.equal(await client.deletePipeline(definition.id), undefined);
  assert.deepEqual(server.requests.map(r => [r.method, r.path]), [
    ["POST", "/api/v1/pipelines"],
    ["POST", "/api/v1/pipelines/docs%3Alocal/run"],
    ["DELETE", "/api/v1/pipelines/docs%3Alocal"],
  ]);
});

test("sends typed binary uploads and returns audio bytes", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL });
  server.replies.push([200, { "Content-Type": "audio/wav" }, Buffer.from("RIFF")]);
  server.reply({text: "Café"});
  assert.equal(Buffer.from(await client.speech("Café")).toString(), "RIFF");
  assert.equal(await client.transcribe(new Blob(["RIFF"], {type: "audio/wav"}), {model: "whisper-tiny-en"}), "Café");
  assert.equal(server.requests[1].path, "/api/v1/audio/transcriptions?model=whisper-tiny-en");
  assert.equal(server.requests[1].headers["content-type"], "audio/wav");
  assert.equal(server.requests[1].body.toString(), "RIFF");
});

test("encodes scanned pages in order and exposes the extracted text", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL });
  server.reply({ documents: ["bread", "compass"], results: [{ index: 1 }] });
  const result = await client.scanPipeline("docs:local", "north?", [
    new Blob(["png"], {type: "image/png"}),
    new Blob(["jpg"], {type: "image/jpeg"}),
  ]);
  assert.equal(result.documents[result.results[0].index], "compass");
  assert.equal(server.requests[0].path, "/api/v1/pipelines/docs%3Alocal/scan");
  assert.deepEqual(JSON.parse(server.requests[0].body), { query: "north?", pages: [
    { image: "cG5n", mediaType: "image/png" },
    { image: "anBn", mediaType: "image/jpeg" },
  ] });
  await assert.rejects(client.scanPipeline("docs:local", "north?", [], {signal: AbortSignal.abort()}),
    {name: "AbortError"});
  assert.equal(server.requests.length, 1);
});

test("rejects redirects, cancellation, and credentials on remote cleartext", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL, password: "local-password" });
  server.replies.push([302, {Location: "/redirect-target"}, ""]);
  await assert.rejects(client.health(), TypeError);
  await assert.rejects(client.health({signal: AbortSignal.abort()}), {name: "AbortError"});
  assert.equal(server.requests.length, 1);
  assert.throws(
    () => new TinyDotClient({baseURL: "http://127.example.com", password: "local-password"}),
    /requires HTTPS/,
  );
});

test("sends a spoken query and returns the transcript", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL });
  server.reply({ query: "north", results: [{ index: 1 }] });
  const reply = await client.voicePipeline("docs:local", new Blob(["RIFF"]), ["bread", "compass"],
    { transcriptionModel: "whisper-tiny-en" });
  assert.equal(reply.query, "north");
  assert.equal(reply.results[0].index, 1);
  assert.equal(server.requests[0].path, "/api/v1/pipelines/docs%3Alocal/voice");
  assert.deepEqual(JSON.parse(server.requests[0].body),
    { audio: "UklGRg==", documents: ["bread", "compass"], transcriptionModel: "whisper-tiny-en" });
});

test("updates a saved pipeline conditionally and surfaces stale writes", async t => {
  const server = await fixture(t);
  const client = new TinyDotClient({ baseURL: server.baseURL });
  const expected = { schemaVersion: 1, task: "retrieval", id: "docs:local", embeddingModel: "embed",
    rerankingModel: "rank", candidateCount: 4, topN: 1 };
  const definition = { ...expected, topN: 2 };
  server.reply(definition);
  server.replies.push([409, {}, '{"error":"pipeline changed"}']);
  assert.deepEqual(await client.updatePipeline(expected, definition), definition);
  assert.equal(server.requests[0].method, "PUT");
  assert.equal(server.requests[0].path, "/api/v1/pipelines/docs%3Alocal");
  assert.deepEqual(JSON.parse(server.requests[0].body), { expected, definition });
  await assert.rejects(client.updatePipeline(expected, definition), { status: 409 });
});
