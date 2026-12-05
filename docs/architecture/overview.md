# Runtime architecture

The Go control plane serves commands, management APIs, and embedded Vite assets. CLI and HTTP generation share the same application service. SQLite stores manifests, one row per model ID. The artifact store writes immutable blobs to `blobs/sha256/<digest>` under the configured data root. Downloads and local imports share verification and install boundaries.

- **Discovery** queries public Hugging Face metadata only on request. A search result is neither a curated manifest nor a compatibility guarantee.
- **Install** takes a versioned manifest supplied by the user. A per-digest lock coordinates concurrent writes. Incomplete HTTP downloads are retained for a validated Range resume. The verified blob is committed before SQLite registers the manifest. An interrupted registration can leave an unreferenced blob, which a later identical install reuses.
- **Generate** checks available memory when the OS reports it and submits a typed request to the version-1 text worker interface. The llama.cpp adapter starts one process at a time per runtime, limits output and generation parameters, terminates the process when its context is canceled, and keeps prompt text out of command-line arguments. A worker is started and reaped per request.
- **Hardware** reports OS, architecture, CPU visibility, and Go scheduler concurrency. Linux adds CPU flags, RAM, cgroup-v2 memory limits, capacity on the data volume, and accelerator device-node detection. Accelerator detection is independent of driver compatibility and performance validation.

The worker contract currently lives in Go as `backend.TextWorker` and `TextRequest`; the adapter translates that contract into pinned llama.cpp CLI arguments. There is no general worker IPC or plugin compatibility promise yet. Add separate typed contracts for speech and vision when their first real adapters are integrated.
