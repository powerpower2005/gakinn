# What gakinn tracks

[한국어](overview.ko.md) · [Try it](guide.md) · [Code structure](architecture.md)

A version is useful when someone can reconstruct what shipped. One repository may produce several platform binaries. One product may combine builds from many repositories. gakinn records those relationships while the existing build pipeline handles compilation, uploads and deployment.

| Question | Where to look |
|---|---|
| Which commit produced the package in a bug report? | A build record from `get`. |
| Which API and worker did QA approve together? | The exact components of `product get`. |
| What changed since the previous release? | `product diff` and the original build records. |
| Are the referenced bytes still available? | `verify` or `product verify`, with integrity metadata if available. |

## Release model

1. Generate once per run. A base version, normalized branch, optional revision and Git commit identify the build. Share the working file with platform jobs.
2. Register artifacts with stable URIs, platforms, sizes and digests. Merge matching copies before publication. The published record is immutable.
3. Resolve a product recipe against published records. Check required components and artifacts, then preserve the exact lock and its SHA-256.
4. Test that lock. Pass the approved checksum separately. At publication, verify the lock and its sources. Retry identical writes with the same run ID.
5. Query by exact version, page through publication history or ask for the latest version. Use the JSON interface to build an internal dashboard.

## Adoption

Start with the file backend on one persistent machine. Use Git for shared counter allocation and publication across workers. Exercise backup and recovery before production use. Add plugins only for providers you need. Kubernetes teams can render YAML, create one record or install a controller per cluster. The rest of the workflow is independent of Kubernetes.

See the [CLI reference](cli.md) for current commands.
