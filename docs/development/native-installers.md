# TinyDot native installers

The Apple Silicon macOS `.pkg` and Windows x86-64 `.msi` install the TinyDot CLI, runtime, and embedded Web UI for the machine. Administrator rights are required. Use installer and checksum files from a trusted build. The current installers are unsigned. For inference workers and model files, see `docs/development/setup.md` in the installed documentation.

## Apple Silicon macOS

Verify the checksum and run the Apple installer. Set the filename to the version you downloaded.

```sh
shasum -a 256 -c tinydot-0.2.0-macos-arm64.pkg.sha256
sudo installer -pkg tinydot-0.2.0-macos-arm64.pkg -target /
/usr/local/bin/tinydot serve
```

Documentation, model manifest examples, and notices are installed at `/usr/local/share/tinydot`. To remove the installation, stop TinyDot, remove the installed executable and its share directory, and run `sudo pkgutil --forget org.tinydot.runtime` to clear the package receipt. The user model store is separate from the installer payload.

## Windows x86-64

Compare the installer hash with the value in the adjacent `.sha256` file. Run the installer from an elevated PowerShell and then start the CLI from its installed location.

```powershell
Get-FileHash .\tinydot-0.2.0-windows-x86_64.msi -Algorithm SHA256
msiexec /i .\tinydot-0.2.0-windows-x86_64.msi
& "$env:ProgramFiles\TinyDot\tinydot.exe" serve
```

The package installs the executable, documentation, notices, and model manifests under `%ProgramFiles%\TinyDot`. Remove it through **Settings → Apps → Installed apps** or `msiexec /x` with the original MSI. The user model store is separate from the installer payload.

Both platforms serve the Web UI and API at `http://127.0.0.1:8080` by default. Use `TINYDOT_HOME` for a separate model store.

## Build and verify

Build on the target OS and architecture. Install the toolchain described in the setup guide and use Python 3.12. Windows also requires WiX CLI 5.0.2 on `PATH`. Apple Silicon macOS uses Apple's `pkgbuild`.

```sh
npm --prefix web ci --no-fund
npm --prefix web run build
bash scripts/package-native.sh 0.2.0
```

The installer and checksum appear in `bin/`. The hosted verification workflow installs the package on a fresh runner and validates pinned CPU chat through the installed CLI and API. [GitHub Actions](https://github.com/Mohan99633/TinyDot/actions)
