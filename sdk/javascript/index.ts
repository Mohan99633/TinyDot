export interface ChatMessage {
  role: "system" | "user" | "assistant";
  content: string;
}

export interface PipelineDefinition {
  schemaVersion: 1;
  id: string;
  task: "retrieval";
  embeddingModel: string;
  rerankingModel: string;
  candidateCount: number;
  topN: number;
  answerModel?: string;
}

interface CitedAnswer {
  model: string;
  status: "cited";
  text: string;
  citations: number[];
}

interface WithheldAnswer {
  model: string;
  status: "insufficient_context" | "unverified";
}

export interface RetrievalResult {
  embeddingModel: string;
  rerankingModel: string;
  results: { index: number; embeddingScore: number; relevanceScore: number }[];
  answer?: CitedAnswer | WithheldAnswer;
}

export interface ScannedRetrievalResult extends RetrievalResult {
  documents: string[];
}

export interface SpokenRetrievalResult extends RetrievalResult {
  query: string;
}

export interface ClientOptions {
  baseURL?: string;
  password?: string;
  timeoutMs?: number;
}

export interface RequestOptions {
  signal?: AbortSignal;
}

export class TinyDotError extends Error {
  constructor(readonly status: number, readonly detail: string) {
    super(`TinyDot HTTP ${status}: ${detail}`);
    this.name = "TinyDotError";
  }
}

export class TinyDotClient {
  readonly #origin: string;
  readonly #password?: string;
  readonly #timeoutMs: number;

  constructor({ baseURL = "http://127.0.0.1:8080", password, timeoutMs = 150_000 }: ClientOptions = {}) {
    const url = new URL(baseURL);
    if (!["http:", "https:"].includes(url.protocol) || url.username || url.password ||
        url.pathname !== "/" || url.search || url.hash) {
      throw new TypeError("baseURL must be a TinyDot HTTP or HTTPS origin");
    }
    if (password !== undefined && url.protocol === "http:" &&
        !["localhost", "[::1]"].includes(url.hostname) && !/^127(?:\.\d{1,3}){3}$/.test(url.hostname)) {
      throw new TypeError("sending a TinyDot password to a remote host requires HTTPS");
    }
    this.#origin = url.origin;
    this.#password = password;
    this.#timeoutMs = timeoutMs;
  }

  health(options?: RequestOptions): Promise<{ status: string; version: string } & Record<string, unknown>> {
    return this.#request("GET", "/api/v1/health", options);
  }

  hardware(options?: RequestOptions): Promise<Record<string, unknown>> {
    return this.#request("GET", "/api/v1/hardware", options);
  }

  models(options?: RequestOptions): Promise<({ id: string } & Record<string, unknown>)[]> {
    return this.#request("GET", "/api/v1/models", options);
  }

  async generate(model: string, prompt: string, options?: RequestOptions & { maxTokens?: number }): Promise<string> {
    const response = await this.#post<{ text: string }>(
      "/api/v1/generate", { model, prompt, maxTokens: options?.maxTokens }, options,
    );
    return response.text;
  }

  chat(model: string, messages: readonly ChatMessage[], options?: RequestOptions & { maxTokens?: number })
      : Promise<{ model: string; choices: { message: ChatMessage; finish_reason: string }[] }> {
    return this.#post("/v1/chat/completions", { model, messages, max_tokens: options?.maxTokens }, options);
  }

  embeddings(model: string, input: string | readonly string[], options?: RequestOptions)
      : Promise<{ model: string; data: { index: number; embedding: number[] }[] }> {
    return this.#post("/v1/embeddings", { model, input }, options);
  }

  rerank(model: string, query: string, documents: readonly string[], options?: RequestOptions & { topN?: number })
      : Promise<{ model: string; results: { index: number; relevance_score: number }[] }> {
    return this.#post("/v1/rerank", { model, query, documents, top_n: options?.topN }, options);
  }

  async vision(model: string, prompt: string, image: Blob, options?: RequestOptions & { maxTokens?: number })
      : Promise<string> {
    const response = await this.#post<{ text: string }>(
      "/api/v1/vision", { model, prompt, image: base64(new Uint8Array(await image.arrayBuffer())),
        maxTokens: options?.maxTokens }, options,
    );
    return response.text;
  }

  async ocr(image: Blob, options?: RequestOptions): Promise<string> {
    const response = await this.#request<{ text: string }>("POST", "/api/v1/ocr", options, image, image.type);
    return response.text;
  }

  speech(text: string, options?: RequestOptions & { model?: string; voice?: string; format?: "wav" | "mp3" | "flac" })
      : Promise<ArrayBuffer> {
    return this.#request("POST", "/api/v1/audio/speech", options, JSON.stringify({
      text, model: options?.model, voice: options?.voice, format: options?.format,
    }), "application/json", true);
  }

  async transcribe(audio: Blob, options?: RequestOptions & { model?: string }): Promise<string> {
    const query = options?.model === undefined ? "" : "?" + new URLSearchParams({ model: options.model });
    const response = await this.#request<{ text: string }>(
      "POST", "/api/v1/audio/transcriptions" + query, options, audio, audio.type,
    );
    return response.text;
  }

  retrieve(embeddingModel: string, rerankingModel: string, query: string, documents: readonly string[],
    options?: RequestOptions & { candidateCount?: number; topN?: number }): Promise<RetrievalResult> {
    return this.#post("/api/v1/pipelines/retrieval", {
      embeddingModel, rerankingModel, query, documents,
      candidateCount: options?.candidateCount, topN: options?.topN,
    }, options);
  }

  listPipelines(options?: RequestOptions): Promise<PipelineDefinition[]> {
    return this.#request("GET", "/api/v1/pipelines", options);
  }

  savePipeline(definition: PipelineDefinition, options?: RequestOptions): Promise<PipelineDefinition> {
    return this.#post("/api/v1/pipelines", definition, options);
  }

  /** Replace a saved pipeline only if the supplied snapshot is still current. */
  updatePipeline(expected: PipelineDefinition, definition: PipelineDefinition, options?: RequestOptions)
      : Promise<PipelineDefinition> {
    return this.#request("PUT", pipelinePath(expected.id), options, JSON.stringify({ expected, definition }), "application/json");
  }

  getPipeline(id: string, options?: RequestOptions): Promise<PipelineDefinition> {
    return this.#request("GET", pipelinePath(id), options);
  }

  runPipeline(id: string, query: string, documents: readonly string[], options?: RequestOptions)
      : Promise<RetrievalResult> {
    return this.#post(pipelinePath(id) + "/run", { query, documents }, options);
  }

  /** Search uploaded images. Result and citation indices follow the page order. */
  async scanPipeline(id: string, query: string, images: readonly Blob[], options?: RequestOptions)
      : Promise<ScannedRetrievalResult> {
    const path = pipelinePath(id) + "/scan";
    options?.signal?.throwIfAborted();
    const pages = await Promise.all(images.map(async image => ({
      image: base64(new Uint8Array(await image.arrayBuffer())),
      mediaType: image.type,
    })));
    return this.#post(path, { query, pages }, options);
  }

  /** Search documents using a recording. The result includes the transcribed query. */
  async voicePipeline(id: string, audio: Blob, documents: readonly string[],
    options?: RequestOptions & { transcriptionModel?: "pocketsphinx" | "whisper-tiny-en" })
      : Promise<SpokenRetrievalResult> {
    const path = pipelinePath(id) + "/voice";
    options?.signal?.throwIfAborted();
    return this.#post(path, {
      audio: base64(new Uint8Array(await audio.arrayBuffer())), documents, transcriptionModel: options?.transcriptionModel,
    }, options);
  }

  deletePipeline(id: string, options?: RequestOptions): Promise<void> {
    return this.#request("DELETE", pipelinePath(id), options);
  }

  #post<T>(path: string, body: object, options?: RequestOptions): Promise<T> {
    return this.#request("POST", path, options, JSON.stringify(body), "application/json");
  }

  async #request<T>(
    method: string, path: string, options?: RequestOptions, body?: string | Blob, contentType?: string, raw = false,
  ): Promise<T> {
    const headers = new Headers();
    if (contentType) headers.set("Content-Type", contentType);
    if (this.#password !== undefined) {
      const credentials = base64(new TextEncoder().encode("tinydot:" + this.#password));
      headers.set("Authorization", "Basic " + credentials);
    }
    const timeout = AbortSignal.timeout(this.#timeoutMs);
    const signal = options?.signal ? AbortSignal.any([options.signal, timeout]) : timeout;
    const response = await fetch(this.#origin + path, { method, headers, body, signal, redirect: "error" });
    if (!response.ok) {
      const detail = await response.text();
      throw new TinyDotError(response.status, errorMessage(detail) ?? (response.statusText || "request failed"));
    }
    if (response.status === 204) return undefined as T;
    return raw ? await response.arrayBuffer() as T : await response.json() as T;
  }
}

function pipelinePath(id: string): string {
  if (!id || id === "." || id === "..") throw new TypeError("expected a saved pipeline ID");
  return "/api/v1/pipelines/" + encodeURIComponent(id);
}

function base64(bytes: Uint8Array): string {
  let binary = "";
  for (let start = 0; start < bytes.length; start += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(start, start + 0x8000));
  }
  return btoa(binary);
}

function errorMessage(detail: string): string | undefined {
  try {
    const error = JSON.parse(detail)?.error;
    if (typeof error === "string") return error;
    if (typeof error?.message === "string") return error.message;
  } catch {
    return undefined;
  }
}
