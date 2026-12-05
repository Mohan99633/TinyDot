# TinyDot development

Read [STATUS.md](STATUS.md) and inspect the relevant code, tests, and working tree before changing this repository. Use the existing isolated checkout. Preserve user changes, the Git SHA-1 repository format, and existing remote configuration.

- Deliver a coherent, working increment. Keep the Go control plane small and start isolated inference workers on demand. Keep the native API and production UI on the same HTTP server.
- Bind to loopback by default. Require explicit authorization and authentication for a non-loopback bind. Treat model manifests, artifacts, URLs, and worker outputs as untrusted.
- Verify artifacts with SHA-256. Preserve requested model identity and revision. Keep dependency installation opt-in or conditional on the relevant manifest and lockfile.
- Keep the runtime offline after assets are installed. Avoid paid requirements, mandatory accounts, and hidden telemetry. Review dependency and model licenses before bundling or redistribution.
- Add or update regression tests, run applicable formatting, tests, vet, and builds, and document consequential design decisions. Report any failed, skipped, or unexecuted validation.
- Separate deterministic test fixtures from real-model and hardware validation. Report only measured performance. Update STATUS.md after meaningful changes.
- Keep credentials, weights, logs with sensitive data, and generated builds out of Git. Never reinitialize the repository, change its object format, discard user changes, force-push, or publish a release without authorization.
