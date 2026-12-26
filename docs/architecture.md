# Architecture

[한국어](architecture.ko.md) · [Scope](overview.md) · [Contributing](../CONTRIBUTING.md)

The Go module is `github.com/powerpower2005/gakinn`. Entry points in [cmd](../cmd) build independently. The core uses a local checkout, explicit configuration and optional child processes. It requires no background service.

| Layer | Responsibility |
|---|---|
| [CLI](../internal/cli) and [i18n](../internal/i18n) | Parse global flags, select one language per invocation, render tables or JSON and map errors to stable codes. |
| [Config](../internal/config), [source](../internal/source), [version](../internal/version) | Validate input, identify the commit and run, and render a version. |
| [Application](../internal/app) | Generate working files, select builds, validate policy and coordinate publication. |
| [Records](../internal/record) | Define public data, conflict comparisons and product differences. |
| [Storage](../internal/storage) and [filesystem](../internal/fsutil) | Allocate revisions, persist immutable records, protect local state and verify history. |
| [Plugins](../internal/plugin) and [verification](../internal/verify) | Execute external providers and verify referenced artifacts. |
| [Resources](../internal/kube), [names](../internal/kubeid) and [controller](../internal/controller) | Map records to CRDs and reconcile selected histories. |

## Boundaries to preserve

A working record may contain internal run and destination information. Expose public records with `get`. Never reconstruct an approved selection from latest pointers. Revalidate the exact lock, store and source records at publication. Compare stable identity and content on retries. Treat an unconfirmed write separately from a rejected one.

The localized error wrapper retains the original Go error chain. Translate at display time. Keep the catalog independent of storage and plugin payloads. Add tests for machine output and both languages when changing the CLI. [Testing](testing.md)
