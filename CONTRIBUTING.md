# Contributing to TinyDot

Read [STATUS.md](STATUS.md) and the [architecture overview](docs/architecture/overview.md) before proposing a scope change. Follow the [developer setup](docs/development/setup.md), run formatting and tests, and include reproduction steps for bug fixes. Changes to model support should identify the pinned model and engine, license, hardware, expected behavior, and validation evidence. Keep model weights out of changes.

Use [private reporting](SECURITY.md) for security issues. Contributions are licensed under Apache-2.0 and are subject to the [code of conduct](CODE_OF_CONDUCT.md).

## Propose a model preset

1. Start from a [manifest for the same task](examples). Give the model a distinct ID. Pin the repository commit, exact GGUF size and SHA-256 from the upstream file metadata. Include a separate projector for vision. Never include weights, credentials, or temporary download URLs.
2. Check the publisher, license, architecture, quantization and any chat template against the upstream model card and tokenizer. Link those sources in your pull request.
3. Place the JSON under `examples/`. Run `./bin/tinydot validate examples/*.json` from a source build. For a retrieval definition under `examples/pipelines/`, run `./bin/tinydot validate --pipeline examples/pipelines/NAME.json examples/*.json`. CI performs these checks without installing models.
4. Record your tested platform, backend version, commands, and results. Mark any untested behavior. To include a preset in release archives, add the reviewed filename to `scripts/stage-package.sh` and cover it with a real inference check. Passing offline validation alone does not establish that a model works.
