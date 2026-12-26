# CLI reference

[한국어](CLI명세.md) · [Walkthrough](guide.md) · [Config schema](../schemas/gakinn.schema.json) · [Recipe schema](../schemas/product.schema.json)

```text
gakinn [--lang en|ko] [--config FILE] [--debug] COMMAND
```

Global flags precede the command. Put command options before positional values. Without an explicit file, configuration comes from `.gakinn.yaml` at the Git root or the working directory outside Git. Configuration paths are relative to that file. Command-line paths are relative to the working directory.

## Language and output

The order is `--lang`, `GAKINN_LANG`, English. English accepts `en`, `en-US`, `en-GB`. Korean accepts `ko`, `ko-KR`, `kr`. Case and underscore or hyphen separators are interchangeable. Unsupported language codes fail in the CLI. System locale does not select a language.

Help, warnings, diagnostic messages, previews and human tables follow the selected language. Error codes, version strings, IDs, digests, JSON data, YAML, field names, status enums in JSON and plugin operations remain stable. For example, a missing build returns `NOT_FOUND` in either language. JSON errors on stderr contain a stable `code` and a localized `message`. Native tools, operating systems and third-party plugins can supply their own text. Automate with JSON and exit codes.

## Start a project

Use `init` to create a config without replacing an existing file. Options include `--project`, `--base`, `--format`, `--counter local|git|none`, `--store file|git|none`, `--remote` and `--strategy revision|published`. Use `doctor` for read-only checks. It does not prove write access.

Names are case sensitive, 1–128 characters, start with an ASCII letter or digit and may contain dots, underscores and hyphens. Quote YAML versions. Revisions are positive integers. The version template can include `{{.Base}}`, `{{.Branch}}`, `{{.BranchID}}`, `{{.Revision}}` and `{{.Commit}}`. Use `BranchID` when different branches normalize to the same text.

## Record a build

| Command | Result |
|---|---|
| `store init [--target store\|counter\|all]` | Initialize configured Git targets and print IDs. Local storage initializes on first write. |
| `store info --target store\|counter [--json]` | Read an ID without creating storage. |
| `bump major\|minor\|patch\|auto [--from BASE] [--write\|--tag]` | Compute a base version. Both write modes require the expected base. Tags are local. |
| `generate` | Allocate a revision if enabled, write the working record and print the build version. |
| `append --name N --type T --platform P --uri U [--file PATH]` | Register an artifact. Optional flags include `--description` and `--human-uri`. |
| `append --from FILE [--from FILE ...]` | Merge copies from the same build. Use separately from artifact options. |
| `inspect [--field PATH\|--json]` | Read a summary, a scalar such as `git.commit` or the full working record. |
| `render` | Regenerate configured outputs from the working record. |
| `publish [--target-store-id ID]` | Publish the immutable record. For an unbound file, verify the destination before providing its ID. |

Use `--dry-run` on generate, publish, product compose and product publish to preview. A preview reserves nothing. A retry with identical content preserves the publication. Changed content needs a new version.

## Products and queries

Use `product compose -f FILE -o LOCK` to resolve exact published builds, apply product policies and print the lock SHA-256. Use `product publish -f LOCK --expected-sha256 HEX` with the checksum from testing. [Full example](guide.md#run-a-complete-example)

| Query | Build | Product |
|---|---|---|
| Public JSON | `get [--project P] VERSION` | `product get --product P VERSION` |
| Latest | `latest [--project P] --branch B` | `product latest --product P` |
| Publication history | `list [--project P] [--branch B]` | `product list --product P` |

Use `--json` for latest or list. History defaults to 20 entries. Use `--limit N` and `--before VERSION` with the same filters to page backwards. Browse names with `projects` or `products` and `--after NAME --limit N --json`. Compare two selections with `product diff --product P OLD NEW [--json]`. A difference is a successful comparison.

## Verification

```sh
gakinn verify --project api --version 1.0.0-1 --mode access
gakinn product verify --product payment --version 1.2.0 --mode integrity --json
```

The default mode is `auto`. Files with size and digest can be checked against the bytes served over HTTPS. Access checks alone do not verify integrity. OCI checks cover digest-pinned manifests only. To authenticate to one host set `GAKINN_VERIFY_HOST` including any port and `GAKINN_VERIFY_TOKEN` via your secret manager. Do not store credentials in artifact URLs.

Exit 0 means success. Exit 1 means the command failed. Exit 2 means verification completed without confirming every required artifact, including an empty selection. Inspect `status`, `verification` and `integrity` in the report. See [storage errors](storage.md) before retrying writes. For `plugin check` and `export` see [plugins](plugins.md).
