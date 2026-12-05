# Troubleshooting

- **Go can’t find embedded assets:** run `npm --prefix web ci` and `npm --prefix web run build` from the repository root.
- **SQLite reports a CGO stub:** build or test with `CGO_ENABLED=1` and a working C compiler.
- **Model load fails:** check that the manifest describes a single-file Llama GGUF and that the pinned worker can load the artifact. Test its version and CPU instruction compatibility separately.
- **Public metadata works but the artifact fails:** follow HEAD redirects with a trusted client, logging hostnames only. Check every redirected host against the deployment egress policy. The Cloud test encountered a denial for `us.aws.cdn.hf.co`.
- **Local port conflict:** choose `serve --port` explicitly. Cloud’s backend development port is 8090.
- **Remote requests fail Host validation:** configure the exact ingress hostname with `--allowed-host` and ensure the TLS ingress preserves it.
