# Contributing to gakinn

[한국어](CONTRIBUTING.ko.md) · [CLI reference](docs/cli.md) · [Storage](docs/storage.md) · [Security](SECURITY.md)

Issues and pull requests are welcome in English and Korean. For a bug, include your OS, `gakinn --version`, a minimal configuration and the exact commands and outputs. For a feature, explain the workflow and the result you need. Report vulnerabilities privately.

## Develop locally

Install Git and Go 1.25 or later. Work on a topic branch. Use temporary repositories and synthetic records. Never commit credentials, private URLs, kubeconfig files or production run IDs.

```sh
gofmt -l cmd internal crds integration tools
go mod verify
go vet ./...
go test ./...
GAKINN_E2E=1 go test -count=1 -v ./integration
```

Format changed Go files with `gofmt -w`. In PowerShell set `$env:GAKINN_E2E = "1"` before the test. See [testing](docs/testing.md) for opt-in stress, scale and isolated Kubernetes checks.

## Keep both languages working

English is the default. Add user-visible messages to [the Korean catalog](internal/i18n/ko.go) with matching format verbs. Use `i18n.Errorf` for formatted errors and `Language.Message` when displaying them. Use `Language.Text` only on interface labels. Keep machine-readable fields, IDs, file paths and user input unchanged. Run the CLI in both languages and update both guides.

## Submit a change

Describe the user impact, tests run and effect on existing records, retries, plugins and CRDs. Add regression tests for format changes. Update [third-party notices](THIRD_PARTY_NOTICES) when dependencies change. Submit only work you have the right to contribute under [Apache-2.0](LICENSE).
