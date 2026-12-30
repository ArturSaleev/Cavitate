# CI and release checks

[Documentation](README.md) | [Русский](../ru/ci.md)

## Checks in the current repository

This tree contains no GitHub Actions definitions under `.github/workflows/`. Run the following checks in a clean checkout with Go 1.26.9 or later, Node.js with npm and Python 3. Release builds also require Bash and either `sha256sum` or `shasum`.

Run from the repository root. `GOWORK=off` isolates the build from parent Go workspaces. Local backups containing Go files under `release/` may be included by `./...`. Use a clean checkout for full validation and preserve installation data.

```bash
npm --prefix html ci
npm --prefix html run build
GOWORK=off go mod verify
GOWORK=off go vet ./...
GOWORK=off go test ./...
GOWORK=off go build -trimpath -o Cavitate .
python3 scripts/check-doc-links.py
python3 -m unittest discover -s scripts -p 'test_*.py'
bash -n build-release.sh
bash -n scripts/release-checksums.sh
```

## Verify all six binaries

```bash
out="$(mktemp -d)"
RELEASE_DIR="$out" ./build-release.sh all
python3 scripts/check-release-artifacts.py "$out"
```

The validator checks filenames, directory contents, SHA-256, binary formats and architectures. Test startup separately on each OS. [Build verification](release-verification.md).
