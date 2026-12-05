# ADR 0001 — Single Go control plane and process-per-request CPU workers

**Status** Accepted for the first implementation increment.

The initial API and asset server share a Go process. Vite compiles the UI, and Go embeds the production output. SQLite provides transactional model inventory and local metadata with a small operational footprint. The CGO driver uses bundled SQLite sources, so builds require a C compiler. Evaluate compile and binary overhead alongside portability before changing drivers.

Use plain CSS tokens for the initial UI to avoid a utility framework dependency while the component set is small.

Use standard Go flags and HTTP handlers for the initial command and API surface. Keep the llama.cpp executable separate. A pinned, CPU-only build can be installed explicitly, and the runtime remains useful for discovery and inventory without a worker installed. Process-per-request bounds idle usage and makes cleanup straightforward, with repeated model load overhead. Introduce persistent workers after measuring that overhead with representative models.

Use versioned manifests with trusted digests and a bounded allowlist for artifact URLs. Download compatibility checks and local inference remain separate. A future backend must declare and validate task and architecture support with evidence.
