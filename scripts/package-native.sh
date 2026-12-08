#!/usr/bin/env bash
set -euo pipefail

if [[ $# != 1 || ! $1 =~ ^(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,2})\.(0|[1-9][0-9]{0,4})$ ]]; then
    printf 'Usage: bash scripts/package-native.sh 0.2.0\n' >&2
    exit 2
fi
version=$1
cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.."
staging=$(mktemp -d)
trap 'rm -rf -- "$staging"' EXIT
mkdir -p bin
export GOARCH
GOARCH=$(go env GOHOSTARCH)
readme=docs/development/native-installers.md

case $(go env GOHOSTOS):$GOARCH in
    darwin:arm64)
        export GOOS=darwin
        artifact="tinydot-$version-macos-arm64.pkg"
        root="$staging/root"
        payload="$root/usr/local/share/tinydot"
        bash scripts/stage-package.sh "$version" "$payload" tinydot "$readme"
        mkdir -p "$root/usr/local/bin"
        mv "$payload/tinydot" "$root/usr/local/bin/tinydot"
        pkgbuild --root "$root" --install-location / --identifier org.tinydot.runtime \
            --version "$version" --ownership recommended "$staging/$artifact"
        ;;
    windows:amd64)
        export GOOS=windows GOAMD64=v1
        artifact="tinydot-$version-windows-x86_64.msi"
        payload="$staging/payload"
        bash scripts/stage-package.sh "$version" "$payload" tinydot.exe "$readme"
        python scripts/write-wix-manifest.py "$version" "$payload" "$staging/installer.wxs"
        wix build -arch x64 -out "$staging/$artifact" "$staging/installer.wxs"
        ;;
    *)
        printf 'Build the installer on Apple Silicon macOS or Windows x86-64.\n' >&2
        exit 2
        ;;
esac

mv -- "$staging/$artifact" "bin/$artifact"
python - "bin/$artifact" <<'PY'
import hashlib
from pathlib import Path
import sys

archive = Path(sys.argv[1])
with archive.open('rb') as source:
    checksum = hashlib.file_digest(source, 'sha256').hexdigest()
archive.with_suffix(archive.suffix + '.sha256').write_bytes(f'{checksum}  {archive.name}\n'.encode('ascii'))
PY
printf '%s\n' "bin/$artifact" "bin/$artifact.sha256"
