# Testing and packaging

[한국어](testing.ko.md) · [CI](../.github/workflows/ci.yml) · [Parallel jobs](../.github/workflows/parallel.yml)

Start with [the contributor checks](../CONTRIBUTING.md). The CLI suite uses temporary repositories. The translation tests cover selection, localized errors, matching placeholders and identical JSON across languages. E2E tests build real executables and exercise multiple repositories, retries and recovery.

```sh
go test -count=1 ./internal/i18n ./internal/cli
GAKINN_E2E=1 go test -count=1 ./...
go test -race ./...
go run ./tools/package
(cd dist && sha256sum -c SHA256SUMS)
```

The race detector needs a supported platform and C toolchain. Packaging cross-compiles the CLI and two bundled plugins for Windows amd64, Linux amd64/arm64 and macOS amd64/arm64. Verify archives on native hosts before releasing. On macOS use `shasum -a 256 -c SHA256SUMS`.

## Opt-in checks

Use isolated compute for contention and enough temporary disk space for scale tests.

```sh
GAKINN_STRESS=1 GAKINN_ISOLATED=1 GAKINN_DEFAULT_TIMEOUT=1 go test -count=1 -v ./integration -run TestTwentyProcesses
GAKINN_SCALE=1 GAKINN_FULL_SCALE=1 go test -count=1 -timeout 35m ./internal/storage -run TestOrderIndexScale
```

The [kind script](../integration/kind.sh) creates two clusters and Docker containers. Run it only on a disposable runner following the optional Kubernetes job. It exercises controller recovery, pinned history, cleanup and subscription isolation.
