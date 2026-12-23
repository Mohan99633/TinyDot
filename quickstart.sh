#!/usr/bin/env bash
# Start a loopback chat session with one pinned model and a verified CPU worker.
set -euo pipefail
umask 077

usage() {
    printf '%s\n' 'Usage: bash quickstart.sh [tiny|small|qwen|coder|list|MODEL_ID]' \
        'Use list to browse catalog IDs offline. Review the model license before downloading.' \
        'Linux x86-64. First use downloads llama.cpp b8999 and the selected GGUF.' \
        'Set TINYDOT_PORT to change port 8080, or TINYDOT_HOME for a separate model store.'
}
if (( $# > 1 )); then usage >&2; exit 2; fi
catalog=false
case ${1-tiny} in
    tiny)  model=smollm2-135m-instruct-q4_0 ;;
    small) model=smollm2-360m-instruct-q4_k_m ;;
    qwen)  model=qwen2.5-0.5b-instruct-q4_k_m ;;
    coder) model=qwen2.5-coder-0.5b-instruct-q4_k_m ;;
    --help|-h) usage; exit 0 ;;
    *) model=$1; catalog=true ;;
esac
port=${TINYDOT_PORT:-8080}
if [[ ! $port =~ ^[1-9][0-9]{0,4}$ ]] || (( port > 65535 )); then
    echo 'TINYDOT_PORT must be between 1 and 65535.' >&2
    exit 2
fi
if [[ $(uname -s) != Linux || $(uname -m) != x86_64 ]]; then
    echo 'This quick start requires Linux x86-64. See docs/development/setup.md for other platforms.' >&2
    exit 1
fi
root=$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd -P)
binary="$root/tinydot"
if [[ ! -x $binary ]]; then binary="$root/bin/tinydot"; fi
if [[ ! -x $binary ]]; then
    echo 'Extract the Linux archive or run make install-web && make build in the repository first.' >&2
    if $catalog; then exit 2; fi
    exit 1
fi
if $catalog; then
    if [[ $model == list ]]; then exec "$binary" catalog; fi
    "$binary" catalog "$model" >/dev/null || exit 2
    pull=(--catalog "$model")
else
    manifest="$root/examples/$model.json"
    "$binary" validate "$manifest"
    pull=("$manifest")
fi
if [[ -z ${TINYDOT_LLAMA:-} ]]; then
    cache="${XDG_CACHE_HOME:-$HOME/.cache}/tinydot"
    mkdir -p -- "$cache"
    cache=$(cd -- "$cache" && pwd -P)
    work=$(mktemp -d "$cache/worker.XXXXXXXX")
    trap 'rm -rf -- "$work"' EXIT
    archive=llama-b8999-bin-ubuntu-x64.tar.gz
    digest=eb4fe0f1c978abe01115141e9fe1220da36f0435d2d1916131ae760a0fee98ce
    if [[ -f "$cache/$archive" ]]; then
        cp -- "$cache/$archive" "$work/$archive"
    else
        echo 'Downloading the llama.cpp CPU worker from GitHub (14 MB)...'
        curl --fail --location --proto '=https' --retry 3 --output "$work/$archive" \
            "https://github.com/ggml-org/llama.cpp/releases/download/b8999/$archive"
    fi
    if ! (cd "$work" && printf '%s  %s\n' "$digest" "$archive" | sha256sum -c -); then
        printf 'Worker checksum failed. Check the download and remove any damaged cache file at %s\n' "$cache/$archive" >&2
        exit 1
    fi
    tar --no-same-owner -xzf "$work/$archive" -C "$work"
    if [[ ! -f "$cache/$archive" ]]; then mv -T -- "$work/$archive" "$cache/$archive"; fi
    export TINYDOT_LLAMA="$work/llama-b8999/llama-completion"
    export TINYDOT_LLAMA_SERVER="${TINYDOT_LLAMA_SERVER:-$work/llama-b8999/llama-server}"
fi
"${TINYDOT_LLAMA_SERVER:-$TINYDOT_LLAMA}" --version
"$binary" pull "${pull[@]}"
printf '\nOpen http://127.0.0.1:%s and choose Chat. Select %s. Press Ctrl+C to stop.\n' "$port" "$model"
"$binary" serve --host 127.0.0.1 --port "$port"
