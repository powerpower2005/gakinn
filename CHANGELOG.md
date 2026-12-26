# Changelog

[한국어](CHANGELOG.ko.md)

## Unreleased

### Features

- Default to English. Select Korean with `--lang ko` or `GAKINN_LANG=ko`. Keep JSON data and error codes stable.
- Generate build versions from Git and CI metadata. Publish immutable artifact records to a local directory or a shared Git repository.
- Pin builds from multiple projects in a product lock file, verify its SHA-256 before publication, and compare product versions.
- Query records as JSON, check artifact availability and verify file digests.
- Extend version policies and storage with plugins. Export Kubernetes resources or install a separate Controller for automatic synchronization.

### Upgrade notes

Local file stores and counters migrate to storage format 2 on the first data change. Stop writers, back up the entire data directory and any independent recovery checkpoint, and upgrade all writers together. The new layout stores a base generation and a set of changes. Copying only the active generation omits unchanged data.

Git storage, public JSON records and the plugin protocol remain at version 1. See the [storage specification](docs/storage.md) for migration and recovery details.
