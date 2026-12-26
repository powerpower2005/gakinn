# Plugins

[한국어](플러그인.md) · [Protocol implementation](../internal/plugin/plugin.go) · [Configuration example](../examples/shared.yaml)

The CLI resolves `gakinn-KIND-TYPE` on PATH. Each invocation takes an operation argument and one JSON request on stdin. Start with the bundled plugins if you need a version policy or cluster export.

```sh
go install ./cmd/gakinn-bump-conventional
go install ./cmd/gakinn-exporter-kubernetes
```

Set `bump: {type: conventional}` for `gakinn bump auto`. A breaking change takes precedence over a feature, which takes precedence over a fix. The plugin selects an increment. The CLI controls writes and tags. See [Kubernetes](Kubernetes.md) for the exporter.

## Protocol 1

```json
{"protocol":1,"options":{},"input":{}}
```

For `info`, return `protocol`, supported `schemas`, `kinds` and `capabilities` as applicable. Return one JSON result on stdout for queries. Diagnostics belong on stderr. The CLI passes the chosen language in `GAKINN_LANG`. Keep protocol tokens and JSON values stable. For an unsupported protocol, exit unsuccessfully with empty stdout and include the word `protocol` on stderr. Exit 3 signals conflict and 4 signals a missing record. These are plugin exits, distinct from CLI exit codes.

| Kind | Responsibility |
|---|---|
| Source | `resolve` returns branch, commit, repository and stable run identity. |
| Bump | `decide` returns an increment for the selected range. |
| Counter | `id`, `increase` and optional `reserve-product` must handle retries without changing the assigned number. Reject a changed selection for the same reservation. |
| Store | Check target and policy, persist immutable records, support lookup, latest, ordered lists and name discovery. Product support includes composition context and publication. |
| Exporter | `export` receives the selected kind and public record. Return an `output` string. |

## Test a provider

Run `gakinn doctor` to inspect the configuration without writing. Only run `gakinn plugin check` against an isolated service and disposable credentials. It writes real counter and store data and calls the exporter. In create mode it can create resources. Plugins run under the invoking user's identity. Review both plugin executables and project configuration before use.

Use the [contract checks](../internal/cli/check.go) and [external storage adapter](../internal/storage/external.go) to implement the precise request and response shapes.
