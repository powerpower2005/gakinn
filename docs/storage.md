# Storage and recovery

[한국어](저장소규격.md) · [CLI](cli.md) · [Storage implementation](../internal/storage)

A counter issues revisions. A store publishes records. Each has an independent identity. Use `store info --target store --json` and `store info --target counter --json` to record both IDs outside the data directory. Do not reuse IDs across independent histories.

## Choose a backend

| Backend | Consistency boundary | Backup |
|---|---|---|
| File store and local counter | A writer lock and the generation selected by `CURRENT` in each dedicated directory | Stop writers and copy the complete roots and separate recovery checkpoints. |
| Git store and Git counter | One tree at `refs/gakinn/data`. Competing writers retry from the new head. | Preserve the ref, reachable objects and independent recovery evidence. A normal clone can omit private refs. |
| External | The provider implements the [plugin contract](plugins.md). | Check the provider's restore and idempotency rules. |

A local counter requires persistent state. Independent machines can issue the same number. Use a shared counter for multiple workers. Keep project and branch scope consistent. A project's latest strategy is fixed at publication. Revision order requires a consistent issuer. Published order follows successful publication. Retrying an identical record does not advance publication time.

## Local format 2

Reads and previews do not migrate format 1. Before the first mutation, stop all writers, back up the full data and any separate checkpoint, then upgrade clients together. Migration cross-checks order, records and indexes and computes checksums. This initial step scales with history. It cannot recover run mappings already missing from a legacy counter.

`CURRENT` selects a directory under `generations/`. The initial generation holds a full tree. Subsequent changes can point to a base and contain only changed paths. `meta.json` protects the manifest checksum. The manifest references checksum shards keyed by the normalized relative path. Never copy just the active generation or delete older generations while readers or newer data depend on them. Git storage stays at format 1. Public records and plugin protocol stay at version 1.

## Handle a failed write

- `OUTCOME_UNKNOWN` means the client could not confirm completion. Query the exact version and compare content before retrying with the same execution identity.
- For `CONFLICT`, compare the original source, artifact selection, revision and policy. Do not replace a published record. Issue a new version for a different build.
- For `COUNTER_MISMATCH` or `STORE_MISMATCH`, verify the expected target and its history. Do not change IDs to bypass the check.
- For `RECOVERY_REQUIRED`, stop writers and controllers. Preserve the failed state and independent checkpoints. Restore to a separate location, verify identity, continuity, latest pointers, run mappings and published records against trusted evidence. Resume only after reconciling missing writes and ensuring the next revision cannot collide. If a ref vanished, investigate before running `store init`.

See the [migration tests](../internal/storage/migration_test.go) and [integrity tests](../internal/storage/integrity_test.go) for executable cases.
