# From two repositories to one product

[한국어](사용가이드.md) · [Home](../README.md) · [CLI reference](cli.md)

Suppose the API and worker live in separate repositories. QA tests the pair as payment 1.2.0. A release job must publish exactly that pair even if newer builds appear while the tests run. Use a shared Git store and a product lock.

## Install

From the checkout root, use Git and Go 1.25 or newer. Run `go install ./cmd/gakinn` and put the Go binary directory on PATH. Alternatively, build for this session.

```sh
go build -trimpath -o bin/gakinn ./cmd/gakinn
export PATH="$PWD/bin:$PATH"
gakinn --help
```

```powershell
go build -trimpath -o bin/gakinn.exe ./cmd/gakinn
$env:PATH = "$(Resolve-Path .\bin);$env:PATH"
gakinn --help
```

English is the default even on Korean systems. For Korean use `gakinn --lang ko --help`, `export GAKINN_LANG=ko` in Bash or `$env:GAKINN_LANG = "ko"` in PowerShell. Switch back for one invocation with `--lang en`. Set the flag before the command. [Language and output rules](cli.md#language-and-output)

## Run a complete example

Use Bash or Git Bash. This creates temporary local repositories and uses placeholder URLs. No build files are uploaded.

```sh
set -eu
work=$(mktemp -d)
cd "$work"
git init -q --bare versions.git
for project in api worker; do
  git init -q -b main "$project"
  git -C "$project" -c user.name=Demo -c user.email=demo@example.org commit --allow-empty -qm initial
  cat > "$project/.gakinn.yaml" <<EOF
project: $project
base: "1.0.0"
format: "{{.Base}}-{{.Revision}}"
source: {type: local, run-id-env: RELEASE_ID}
counter: {type: git, remote: ../versions.git}
store: {type: git, remote: ../versions.git}
EOF
done
export RELEASE_ID=demo-1
gakinn --config api/.gakinn.yaml store init
for project in api worker; do
  (
    cd "$project"
    v=$(gakinn generate)
    gakinn append --name bin --type archive --platform linux/amd64 \
      --uri "https://example.org/$project/$v/app.zip"
    gakinn publish
  )
done
cat > product.yaml <<'EOF'
product: payment
version: "1.2.0"
components:
  - name: api
    project: api
    version: "1.0.0-1"
    artifacts: [{name: bin, platform: linux/amd64}]
  - name: worker
    project: worker
    version: "1.0.0-1"
    artifacts: [{name: bin, platform: linux/amd64}]
EOF
sha=$(gakinn --config api/.gakinn.yaml product compose -f product.yaml -o product.lock.json)
cat product.lock.json
```

Pass the lock file and checksum to your test job. Test that exact selection and carry the approved checksum separately into the publish job. For this walkthrough, inspect the file above and continue in the same shell.

```sh
gakinn --config api/.gakinn.yaml product publish -f product.lock.json --expected-sha256 "$sha"
gakinn --config api/.gakinn.yaml product latest --product payment
gakinn --config api/.gakinn.yaml product get --product payment 1.2.0
```

Keep the same `RELEASE_ID` for retries. Assign a new ID to each new run. For manual product numbering, add a positive integer `revision` to the recipe before the first publication. The revision mode and automatic issuer are fixed per product after publication.

## Connect CI

1. Replace the remote in [shared.yaml](../examples/shared.yaml) with a dedicated Git repository. The server must support reading and updating `refs/gakinn/data`. Make credentials available to Git in temporary working directories. Run `store init` once as an administrator.
2. For read-only pull requests use [pr.yaml](../examples/pr.yaml). The [composite Action](../action.yml) builds the CLI, adds it to PATH and returns the generated version. Pin external uses to a reviewed commit.
3. For parallel jobs distribute the initial `version.json` to every worker. Merge the returned copies with `append --from` in one collector and publish once. Use `source.run-id-env` when jobs do not share an execution ID.
4. Supply a stable URI and use `append --file` to record size and SHA-256. Use [verify](cli.md#verification) to check the file. For product versions use `product verify`.
5. Back up the complete store and counter after stopping writers. Keep the Git data ref and all reachable objects. For recovery see [storage](storage.md).

## Optional extensions

Use [plugins](plugins.md) for external providers or a Conventional Commits bump policy. Use [Kubernetes](Kubernetes.md) only if you want rendered manifests, one-off creation or a separate synchronization controller. Neither is needed to run the example.
