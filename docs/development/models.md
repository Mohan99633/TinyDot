# Model manifests

The [v1 JSON Schema](../../schemas/model-v1.schema.json) covers text generation, BERT embeddings, Jina reranking, and vision-language GGUF models with a separate projector. Declare the upstream publisher, license, quantization, and format. Confirm the model license and source independently. A filename or discovered Hub entry alone does not establish compatibility.

## Built-in chat catalog

The executable embeds one pinned manifest per selected upstream checkpoint. Different sizes and fine-tunes count separately. A second quantization of the same checkpoint does not count again. Catalog entries are independent of the installed inventory. Listing and inspecting them require no network or data directory.

```sh
tinydot catalog
tinydot catalog qwen3-0.6b > qwen3.json
tinydot validate qwen3.json
tinydot pull --catalog qwen3-0.6b
tinydot estimate qwen3-0.6b
```

The listing shows the exact ID, category, rounded-up file size in MiB, quantization and upstream license label. A single ID prints its complete GGUF manifest. Review the upstream model card and the quantizer's source, including base-model terms. Some licenses restrict research or commercial use. Catalog inclusion grants no additional rights. The runtime ships no weights. A pull uses the same checks and resume behavior as a manifest file. On Linux x86-64, `bash quickstart.sh MODEL_ID` also configures the CPU worker and starts the local server.

Model hub filters the catalog locally, with the smallest downloads first. The separate Hugging Face search sends the query to the Hub. To see only installed IDs, use `tinydot list` or `GET /v1/models`.

The catalog exercises text chat only. A model trained for extraction, tools or code may require a specific prompt. TinyDot does not execute generated tool calls. The CPU worker uses a 2,048-token context and accepts up to 512 new tokens, even for models with longer training contexts. Reasoning may use the available tokens before a final answer appears. File size excludes KV cache, backend and operating system memory.

### Chat templates

| GGUF architecture | Allowed chat templates |
| --- | --- |
| `llama` | `chatml`, `llama3`, `zephyr` |
| `qwen2` | `chatml`, `deepseek` for the R1 Qwen distillations |
| `qwen3` | `qwen3` for direct answers on hybrid models, `chatml` for compatible instruction or thinking variants |
| `gemma2`, `gemma3` | `gemma` with any initial system instructions folded into the first user turn |
| `phi3` | `phi3` |
| `lfm2`, `smollm3` | `chatml` |

Templates are fixed in TinyDot. It never executes a template program supplied by a model repository.

## Check a contribution offline

Run `tinydot validate model.json` before importing or sharing a manifest. To check a saved pipeline against a set of models, pass its definition and the corresponding manifests from the repository or extracted package.

```sh
tinydot validate --pipeline examples/pipelines/reference.json \
  examples/bge-small-en-v1.5-q4_k_m.json \
  examples/jina-reranker-v1-tiny-en-q4_k_m.json \
  examples/smollm2-135m-instruct-q4_0.json
```

The CLI reads local JSON files without opening a store, downloading artifacts, or starting workers. It checks model IDs, the required tasks, and the answer model’s chat template. A duplicate model ID, inconsistent sizes for the same digest, or an invalid input fails the command. Each model manifest can be up to 64 KiB and the pipeline up to 4 KiB.

The JSON report includes the declared license, revision when present, and size of each model including any projector. `hasURL` means a download URL was supplied. `uniqueArtifactBytes` counts all supplied artifacts once per SHA-256, including any extra models. It does not account for cache contents, temporary files, or runtime RAM. Verify upstream licensing, file availability, actual hashes, and inference separately.

## Local import

The following is a local-import manifest template. Replace the zero digest and sample size with the actual values before use.

```json
{
  "schemaVersion": 1,
  "id": "example:local",
  "name": "Example local model",
  "publisher": "Upstream publisher",
  "architecture": "llama",
  "task": "text-generation",
  "backend": "llama.cpp",
  "license": "Refer to the upstream license",
  "quantization": "F32",
  "artifact": {
    "format": "gguf",
    "bytes": 4,
    "sha256": "0000000000000000000000000000000000000000000000000000000000000000"
  }
}
```

For local imports, compute the size and digest for a file you trust. For a remote install, obtain the size and SHA-256 independently from the trusted revision metadata. Add top-level `source` and a 40-character commit `revision`, and set `artifact.url` to the HTTPS Hugging Face repository’s `/resolve/<revision>/filename.gguf` path. Use `tinydot pull model.json`. It reports transferred bytes and percentage on stderr, followed by SHA-256 verification. Use Ctrl+C to stop a pull. Rerun the same command to resume any saved partial download when the host honors the requested byte range. If the host restarts the transfer, the displayed byte count starts from zero. A download at 100% still needs to pass verification before installation. A model ID already registered with a different manifest is rejected.

To repair a damaged cached artifact, rerun `pull` with the same pinned manifest or `import` with the same manifest and a verified local GGUF. TinyDot stages a replacement and checks its size, GGUF header, and SHA-256 before replacing the cached blob. Installed model IDs that share the digest use the repaired blob.

TinyDot verifies size, the GGUF signature, and SHA-256 before publishing the artifact. The worker validates the actual model at load. Bring a manifest and a local file, or use a public pinned download. Always use the model’s terms to determine whether you may run or redistribute it.

In the Web UI, open **Installed models**, choose a trusted JSON manifest under **Pull a model**, and start the pull. The inventory refreshes after verification and installation. Cancel the pull or leave the view to stop the current request. Retry with the same manifest to resume any saved partial transfer. For detailed pull errors, use the CLI.

### Embedding manifests

Set `task` to `embeddings` and `architecture` to `bert` for a CLS-pooled BERT GGUF. Use the existing import and pull commands to verify and install the artifact. The pinned BGE model is available as a manifest example. [BGE Small English v1.5 Q4_K_M](../../examples/bge-small-en-v1.5-q4_k_m.json)

### Reranking manifests

Set `task` to `reranking` and `architecture` to `jina-bert-v2` for a compatible GGUF rank classifier. Use `tinydot pull` to verify and install the pinned example. [Jina Reranker v1 Tiny English Q4_K_M](../../examples/jina-reranker-v1-tiny-en-q4_k_m.json)

### Vision-language manifests

Set `task` to `vision-language` and `architecture` to `llama` for the supported SmolVLM GGUF pairing. Declare the text model in `artifact` and the vision projector in `projector`. Each needs its own size and SHA-256. URLs for a pull must point to the same pinned Hugging Face revision. The inventory registers the model after verifying both artifacts. Retry an interrupted pull to reuse verified or partial downloads. For offline installation use `tinydot import MANIFEST MODEL_GGUF PROJECTOR_GGUF`. [SmolVLM 256M Instruct Q8_0](../../examples/smolvlm-256m-instruct-q8_0.json)

### CPU memory estimates

Run `tinydot estimate MODEL` for the installed model's admission budget and available RAM, when the operating system reports it. The command reads local metadata without starting llama.cpp. It counts the full artifact size and a 512 MiB reserve. For little-endian GGUF v2 and v3 Llama, Qwen2, Qwen3, Phi3 and SmolLM3 models with supported scalar attention metadata, it also counts an F16 key/value cache at the worker's 2,048-token context length. For unsupported or incomplete metadata, `attentionCacheBytes` is omitted and the artifact and reserve still apply. `fits` compares the estimate with an available-memory snapshot. Actual peak memory can vary with the model and backend.

### Selecting an installed quantization

Give each verified variant a distinct model ID. To opt a set of variants into selection, set the same `variantGroup` on their manifests along with a matching Hugging Face `source` and full commit `revision`, including for local imports. Use one group per underlying model and tokenizer at that revision. Candidates must also match publisher, license, backend, task, architecture, and chat template, and have the same supported attention-cache estimate. For a previously installed artifact, use a new model ID with the group declaration to reuse its verified blob.

```sh
tinydot estimate --optimize auto model:f16
tinydot run --optimize low-memory model:f16 'Once upon a time'
tinydot serve --optimize low-memory
```

- `exact` uses the requested ID. It is the default for `run` and `serve`.
- `auto` keeps the requested variant if it fits. If the estimate exceeds available RAM, it selects the largest smaller variant that fits within the same group.
- `low-memory` selects the smallest fitting variant in the group. The requested variant can remain the selection if no smaller one qualifies.

When available RAM is unknown, the planner keeps the requested ID. If no variant fits a known budget, the existing memory admission check rejects the request. `estimate --optimize` reports the selection, pinned revision, reason, and memory budget as JSON. `run --optimize` reports automatic decisions on stderr and writes the generated text to stdout. Both use installed artifacts. Size determines the ranking within a group and provides no measurement of quality or speed.

On `serve`, the selected profile applies to text and chat requests from HTTP clients and the embedded Web UI. Responses continue to identify the requested model ID. The resident worker reuses the process when consecutive requests select the same artifact.

### Chat-capable models

Use `tinydot chat MODEL 'Your message'` for a single chat turn through the CLI. The command uses the model's declared template. Use `tinydot run MODEL PROMPT` for plain text completion.

For Qwen2.5 and Qwen2.5 Coder Instruct, use the GGUF architecture `qwen2` and template `chatml`. The [general chat](../../examples/qwen2.5-0.5b-instruct-q4_k_m.json) and [coding](../../examples/qwen2.5-coder-0.5b-instruct-q4_k_m.json) manifests each pin one 0.5B Q4_K_M file. Both use a 24 MiB estimated F16 attention cache at 2,048 tokens. Qwen2 base models can omit the template for plain completion.

Choose a [chat template](#chat-templates) matching the upstream tokenizer and training format. The native inventory returns this field for chat-capable entries. TinyDot supports these fixed templates and keeps the manifest attached to the selected model ID. Plain text generation remains available for manifests without a chat preset. If the blob is already installed without a chat preset, give the chat manifest a distinct model ID. Its verified artifact can be reused by digest.

Open **Chat** in the Web UI to select an installed chat-capable model. Add optional system instructions before sending the first message. The Conversation view sends completed turns with each new message and displays replies as they arrive. Cancel leaves partial text visible and the draft editable. Retrying sends the draft with only the completed history. The conversation stays in memory for the current page session. Use **New chat** to clear it or change models.
