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
bash scripts/stage-package.sh "$version" "$package" tinydot docs/development/linux-release.md
cp quickstart.sh "$package/"

archive="$name.tar.gz"
LC_ALL=C tar -C "$staging" --sort=name --mtime='@0' --owner=0 --group=0 --numeric-owner -cf - "$name" \
    | gzip -n > "$staging/$archive"
(cd -- "$staging" && sha256sum "$archive" > "$archive.sha256")
mkdir -p bin
mv -- "$staging/$archive" "$staging/$archive.sha256" bin/
printf '%s\n' "bin/$archive" "bin/$archive.sha256"
