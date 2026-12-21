#!/usr/bin/env bash
set -euo pipefail

version=$1
package=$2
binary=$3
readme=$4
export CGO_ENABLED=1

shell_path() {
    if command -v cygpath >/dev/null; then
        cygpath -u "$1"
    else
        printf '%s\n' "$1"
    fi
}

mkdir -p -- "$package/licenses/go" "$package/licenses/npm" "$package/docs/development" "$package/schemas" "$package/examples" "$package/scripts"
go build -trimpath -ldflags "-X main.version=$version" -o "$package/$binary" ./cmd/tinydot
cp LICENSE NOTICE SECURITY.md CHANGELOG.md "$package/"
cp "$readme" "$package/README.md"
cp docs/development/{api,compatibility,dependencies,models,setup,troubleshooting}.md "$package/docs/development/"
cp schemas/model-v1.schema.json "$package/schemas/"
cp examples/{smollm2-135m-instruct-q4_0,bge-small-en-v1.5-q4_k_m,jina-reranker-v1-tiny-en-q4_k_m,smolvlm-256m-instruct-q8_0}.json "$package/examples/"
mkdir -p "$package/examples/pipelines"
cp examples/pipelines/reference.json "$package/examples/pipelines/"
cp examples/{qwen2.5-0.5b-instruct,qwen2.5-coder-0.5b-instruct,smollm2-360m-instruct}-q4_k_m.json "$package/examples/"
cp scripts/{verify-release-model,verify-embeddings}.py "$package/scripts/"

cp "$(shell_path "$(go env GOROOT)")/"{LICENSE,PATENTS} "$package/licenses/go/"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./cmd/tinydot | sort -u | while IFS= read -r module; do
    [[ -n $module ]] || continue
    source_dir=$(shell_path "$(go list -m -f '{{.Dir}}' "$module")")
    target_dir="$package/licenses/go/$module"
    mkdir -p -- "$target_dir"
    cp "$source_dir/LICENSE" "$target_dir/"
    for notice in NOTICE PATENTS; do
        if [[ -f $source_dir/$notice ]]; then
            cp "$source_dir/$notice" "$target_dir/"
        fi
    done
done

web_modules="$(shell_path "$PWD/web/node_modules")/"
npm --prefix web ls --omit=dev --all --parseable | while IFS= read -r source_dir; do
    source_dir=$(shell_path "${source_dir%$'\r'}")
    [[ $source_dir == "$web_modules"* ]] || continue
    target_dir="$package/licenses/npm/${source_dir#"$web_modules"}"
    mkdir -p -- "$target_dir"
    cp "$source_dir/LICENSE" "$target_dir/"
done
test -f "$package/licenses/npm/react/LICENSE"
