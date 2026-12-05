# Model manifests

The [v1 JSON Schema](../../schemas/model-v1.schema.json) describes single-file Llama GGUF text-completion models. Other architectures and modalities are outside the current adapter contract. Declare the upstream publisher, license, quantization, and format. Confirm the model license and source independently. A filename or discovered Hub entry alone does not establish compatibility.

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

For local imports, compute the size and digest for a file you trust. For a remote install, obtain the size and SHA-256 independently from the trusted revision metadata. Add top-level `source` and a 40-character commit `revision`, and set `artifact.url` to the HTTPS Hugging Face repository’s `/resolve/<revision>/filename.gguf` path. Use `tinydot pull model.json`. The same command resumes a partial download when the host returns the requested byte range. A model ID already registered with a different manifest is rejected.

TinyDot verifies size, the GGUF signature, and SHA-256 before publishing the artifact. The worker validates the actual model at load. TinyDot currently does not ship bundled models, infer architecture from arbitrary files, select quantization automatically, or handle gated repositories. Always use the model’s terms to determine whether you may run or redistribute it.
