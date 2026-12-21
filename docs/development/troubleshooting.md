# Troubleshooting

## Linux quick start

- **The default port is busy.** Run `TINYDOT_PORT=8090 bash quickstart.sh` and visit http://127.0.0.1:8090.
- **The worker download fails verification.** Stop and check that you are using the official release. If the cached archive is damaged, move only the file named in the error out of the cache and rerun the launcher. Keep checksum verification enabled.
- **The GGUF download was interrupted.** Rerun the same preset. TinyDot can resume partial downloads when the host supports byte ranges. On HTTP 429, wait before retrying. Use `./tinydot serve` to inspect the UI without downloading a model.
- **The chat uses a previous model.** Select the newly installed model in Chat. Use `./tinydot list` to confirm the model ID. Additional presets share the same store.
- **The worker cannot start.** Check that the cache directory permits execution and that OpenSSL 3 and libgomp are available. For a custom worker, point `TINYDOT_LLAMA` at a compatible trusted executable. The one-shot adapter can return empty output with very small fixtures. The standard launcher uses the resident server.

## Development

- **Go can’t find embedded assets:** run `npm --prefix web ci` and `npm --prefix web run build` from the repository root.
- **SQLite reports a CGO stub:** build or test with `CGO_ENABLED=1` and a working C compiler.
- **Model load fails** — Run `./tinydot validate MANIFEST` and `./tinydot estimate MODEL` for an installed text model. Check that the worker supports its GGUF architecture. Test its version and CPU instruction compatibility separately.
- **Public metadata works but the artifact fails:** follow HEAD redirects with a trusted client, logging hostnames only. Check every redirected host against the deployment egress policy. The Cloud test encountered a denial for `us.aws.cdn.hf.co`.
- **Local port conflict:** choose `serve --port` explicitly. Cloud’s backend development port is 8090.
- **Remote requests fail Host validation:** configure the exact ingress hostname with `--allowed-host` and ensure the TLS ingress preserves it.
