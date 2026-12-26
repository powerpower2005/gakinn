# gakinn

[한국어](README.ko.md) · [Guide](docs/guide.md) · [CLI](docs/cli.md) · [Changelog](CHANGELOG.md) · [Contributing](CONTRIBUTING.md) · [Security](SECURITY.md) · [Apache-2.0](LICENSE)

**Trace a build to its Git commit and artifacts. Pin builds from several repositories to one product version.**

A QA engineer can look up the exact files for a bug report. A release engineer can compare two product versions to see which services changed. Your existing pipeline builds, uploads and deploys the files. gakinn records the metadata in a local directory or a shared Git repository and exposes it as JSON.

**Development version · v0.1.0-dev**. Before upgrading an existing file store, pause writers and back up the entire data directory and any separate recovery checkpoint. The first mutation migrates local data to storage format 2. Keep older clients away from migrated stores. Git storage and public records remain at version 1.

## Choose a language

English is the default. Use `gakinn --lang ko --help` for Korean or set `GAKINN_LANG=ko` for the session. Use `--lang en` to override it. Language selection keeps versions, JSON data and error codes stable.

## Try it locally

From a checkout of this repository, use Git, Go 1.25 or later and Bash. Put the Go installation bin directory on your `PATH`.

```sh
go install ./cmd/gakinn
gakinn --version
git init -q -b main demo
cp examples/local.yaml demo/.gakinn.yaml
cd demo
git add .gakinn.yaml
git -c user.name=Demo -c user.email=demo@example.org commit -qm "Configure gakinn"

v=$(gakinn generate)
gakinn append --name client --type archive --platform linux/amd64 \
  --uri "https://example.org/builds/$v/client.tar.gz"
gakinn publish
gakinn get "$v"
```

The example URL is a placeholder. In CI, pass an immutable URL and add `--file PATH` to record the artifact's SHA-256 and size. Keep `version.json` and lock files out of source control. Back up `.gakinn/` to preserve the counter and published records.

## Track a release

With a shared [Git configuration](examples/shared.yaml), select the published builds in a [product recipe](schemas/product.schema.json). Run `gakinn product compose -f product.yaml -o product.lock.json` and pass its output checksum and lock file to the integration tests. Publish the tested lock with `gakinn product publish -f product.lock.json --expected-sha256 "$TESTED_SHA256"`. Keep the checksum separate from the file.

```sh
gakinn product get --product payment 1.2.0
gakinn product diff --product payment 1.2.0 1.2.1
```

Kubernetes is optional. Install the [Exporter](cmd/gakinn-exporter-kubernetes) for YAML output or one-off registration, or deploy the [Controller](charts/gakinn-controller) to sync a cluster from Git.

## Documentation

| Topic | English | 한국어 |
|---|---|---|
| Install and publish across repositories | [Guide](docs/guide.md) | [사용 가이드](docs/사용가이드.md) |
| Commands and exit codes | [CLI](docs/cli.md) | [CLI 명세](docs/CLI명세.md) |
| Data and recovery | [Storage](docs/storage.md) | [저장소 규격](docs/저장소규격.md) |
| Extend the CLI | [Plugins](docs/plugins.md) | [플러그인](docs/플러그인.md) |
| Cluster integration | [Kubernetes](docs/Kubernetes.md) | [Kubernetes 연동](docs/Kubernetes.ko.md) |
| Design and scope | [Overview](docs/overview.md) · [Architecture](docs/architecture.md) | [프로젝트 개요](docs/overview.ko.md) · [코드 구조](docs/architecture.ko.md) |
| Run the checks | [Testing](docs/testing.md) | [테스트와 패키징](docs/testing.ko.md) |

[License](LICENSE) · [Third-party notices](THIRD_PARTY_NOTICES)
