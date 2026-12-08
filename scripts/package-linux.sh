#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 1 || ! $1 =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9]+([.-][a-zA-Z0-9]+)*)?$ ]]; then
    printf 'Usage: make package-linux VERSION=0.1.0-rc.1\n' >&2
    exit 2
fi
if [[ $(uname -s) != Linux || $(uname -m) != x86_64 ]]; then
    printf 'The package must be built on Linux x86-64.\n' >&2
    exit 2
fi

cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
export GOOS=linux GOARCH=amd64 GOAMD64=v1 CGO_ENABLED=1
version=$1
name="tinydot-${version}-linux-x86_64"
staging=$(mktemp -d)
trap 'rm -rf -- "$staging"' EXIT
package="$staging/$name"
mkdir -p -- "$package/licenses/go" "$package/licenses/npm" "$package/docs/development" "$package/schemas" "$package/examples" "$package/scripts"

go build -trimpath -ldflags "-X main.version=$version" -o "$package/tinydot" ./cmd/tinydot
cp LICENSE NOTICE SECURITY.md CHANGELOG.md "$package/"
cp docs/development/linux-release.md "$package/README.md"
cp docs/development/{api,compatibility,dependencies,models,setup,troubleshooting}.md "$package/docs/development/"
cp schemas/model-v1.schema.json "$package/schemas/"
cp examples/{smollm2-135m-instruct-q4_0,bge-small-en-v1.5-q4_k_m}.json "$package/examples/"
cp scripts/{verify-release-model,verify-embeddings}.py "$package/scripts/"

cp "$(go env GOROOT)/"{LICENSE,PATENTS} "$package/licenses/go/"
go list -deps -f '{{with .Module}}{{if not .Main}}{{.Path}}{{end}}{{end}}' ./cmd/tinydot | sort -u | while IFS= read -r module; do
    [[ -n $module ]] || continue
    source_dir=$(go list -m -f '{{.Dir}}' "$module")
    target_dir="$package/licenses/go/$module"
    mkdir -p -- "$target_dir"
    cp "$source_dir/LICENSE" "$target_dir/"
    for notice in NOTICE PATENTS; do
        if [[ -f $source_dir/$notice ]]; then
            cp "$source_dir/$notice" "$target_dir/"
        fi
    done
done

web_modules="$PWD/web/node_modules/"
npm --prefix web ls --omit=dev --all --parseable | while IFS= read -r source_dir; do
    [[ $source_dir == "$web_modules"* ]] || continue
    target_dir="$package/licenses/npm/${source_dir#"$web_modules"}"
    mkdir -p -- "$target_dir"
    cp "$source_dir/LICENSE" "$target_dir/"
done

archive="$name.tar.gz"
LC_ALL=C tar -C "$staging" --sort=name --mtime='@0' --owner=0 --group=0 --numeric-owner -cf - "$name" \
    | gzip -n > "$staging/$archive"
(cd -- "$staging" && sha256sum "$archive" > "$archive.sha256")
mkdir -p bin
mv -- "$staging/$archive" "$staging/$archive.sha256" bin/
printf '%s\n' "bin/$archive" "bin/$archive.sha256"
