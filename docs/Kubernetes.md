# Kubernetes integration

[한국어](Kubernetes.ko.md) · [CRDs](../crds) · [Helm chart](../charts/gakinn-controller)

The core CLI runs without Kubernetes. The exporter is a separate executable. The controller is a separate installation. Both map published build and product records to namespaced `BuildVersion` and `ProductVersion` objects in `gakinn.io/v1alpha1`. Language selection never changes these objects.

## Render or create one record

Install `go install ./cmd/gakinn-exporter-kubernetes` and configure the named targets in [shared.yaml](../examples/shared.yaml). Use an existing published version.

```sh
gakinn export --target gitops --product payment --version 1.2.0 > payment.yaml
```

Render mode works offline with respect to the cluster. Create mode requires kubectl, an explicit context, namespace, matching CRD and appropriate permissions. Install only the [build](../crds/buildversions.yaml) or [product](../crds/productversions.yaml) definition needed. Verify the cluster before creating anything. The exporter checks the served schema and server dry run. An identical object can be reused. Conflicting content is not overwritten.

## Synchronize from Git

The controller reads Git format 1 and reconciles selected projects and products. Prepare a read-only Git credential. For HTTPS, supply an existing Secret with a `netrc` key mounted as `.netrc`. Leave `credentialsSecretRef` empty on public remotes. Copy [controller.yaml](../examples/controller.yaml) and update its image, remote and subscriptions. Preview before installing.

```sh
docker build -f Dockerfile.controller -t gakinn-controller:dev .
helm lint charts/gakinn-controller -f examples/controller.yaml
helm template sync charts/gakinn-controller -n payments -f examples/controller.yaml
```

Publish your image to a registry reachable from the cluster when ready. Use `language: ko` or `--set language=ko` for Korean logs. The chart sets `GAKINN_LANG` and defaults to English.

The state ConfigMap tracks progress. Keep the installation identity stable. Use full resynchronization to recover missing resources. Inspect failures per subscription. Cleanup is disabled by default. Test history limits, pins, latest preservation, ownership and delete preconditions in an isolated cluster before enabling `sync.cleanup.enabled`. Reinstallation with a new state UID does not adopt resources from a previous installation. See [cluster tests](../integration/kind.sh).
