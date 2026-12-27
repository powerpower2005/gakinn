#!/usr/bin/env bash
# Use only disposable clusters created by this script. Never use the default kubeconfig.
set -euo pipefail
repo=$PWD
work=$(mktemp -d)
export KUBECONFIG="$work/kubeconfig"
cd "$work"
git init -q -b main
git -c user.name=CI -c user.email=ci@example.org commit --allow-empty -qm initial
git init --bare -q data.git
cat > .gakinn.yaml <<'EOF'
project: api
base: 1.0.0
source: {type: local, run-id-env: RELEASE_ID}
counter: {type: git, remote: ./data.git}
store: {type: git, remote: ./data.git}
exporters:
  local: {type: kubernetes, mode: create, namespace: default, context: kind-gakinn-a}
EOF
export RELEASE_ID=one
gakinn store init
v=$(gakinn generate)
gakinn append --name file --platform linux --type archive --uri https://example.org/one --file .gakinn.yaml
gakinn publish
cat > product.yaml <<EOF
product: payment
version: "1.0.0"
components:
  - name: api
    project: api
    version: "$v"
    artifacts: [{name: file, platform: linux}]
EOF
digest=$(gakinn product compose -f product.yaml -o product.lock.json)
gakinn product publish -f product.lock.json --expected-sha256 "$digest"
# A Git daemon on the private Docker network exposes only the disposable bare repository.
docker run -d --user "$(id -u):$(id -g)" --name gakinn-git -v "$work/data.git:/srv/git/data.git:ro" \
  --entrypoint git golang:1.25-bookworm -c safe.directory=/srv/git/data.git daemon \
  --verbose --export-all --base-path=/srv/git --reuseaddr /srv/git/data.git
for cluster in gakinn-a gakinn-b; do
  kind create cluster --name "$cluster" --wait 120s
  kind load docker-image gakinn-controller:dev --name "$cluster"
  if [ "$cluster" = gakinn-a ]; then docker network connect kind gakinn-git; fi
  kubectl apply -f "$repo/crds/productversions.yaml"
  kubectl wait --for=condition=Established crd/productversions.gakinn.io
  helm install sync "$repo/charts/gakinn-controller" --set store.remote=git://gakinn-git/data.git --set 'sync.products[0]=payment' --set sync.interval=3s --set sync.fullResyncInterval=10s --wait
  kubectl wait --for=create productversion/pv-payment-1 --timeout=120s
  kubectl get productversion pv-payment-1 -o json | jq -e '.spec.components[0].artifacts[0].digest | startswith("sha256:")'
done
kubectl --context kind-gakinn-a apply -f "$repo/crds/buildversions.yaml"
kubectl --context kind-gakinn-a wait --for=condition=Established crd/buildversions.gakinn.io
for i in 1 2; do gakinn export --target local --project api --version "$v"; done
kubectl --context kind-gakinn-b scale deployment/sync-gakinn --replicas=0
kubectl --context kind-gakinn-b wait --for=delete pod -l app=sync-gakinn --timeout=60s
export RELEASE_ID=two
sed 's/version: "1.0.0"/version: "1.0.1"/' product.yaml > product2.yaml
digest=$(gakinn product compose -f product2.yaml -o product2.lock.json)
gakinn product publish -f product2.lock.json --expected-sha256 "$digest"
kubectl --context kind-gakinn-a wait --for=create productversion/pv-payment-2 --timeout=120s
test -z "$(kubectl --context kind-gakinn-b get productversion pv-payment-2 --ignore-not-found -o name)"
kubectl --context kind-gakinn-b scale deployment/sync-gakinn --replicas=1
kubectl --context kind-gakinn-b wait --for=create productversion/pv-payment-2 --timeout=120s
kubectl --context kind-gakinn-b delete productversion pv-payment-1
kubectl --context kind-gakinn-b wait --for=create productversion/pv-payment-1 --timeout=120s
helm --kube-context kind-gakinn-a upgrade sync "$repo/charts/gakinn-controller" --reuse-values \
  --set sync.history.mode=latest --set sync.history.limit=1 --set sync.cleanup.enabled=true \
  --set-string 'sync.pinned.products.payment[0]=1.0.0' --wait
kubectl --context kind-gakinn-a delete productversion pv-payment-1
kubectl --context kind-gakinn-a wait --for=create productversion/pv-payment-1 --timeout=120s
helm --kube-context kind-gakinn-a upgrade sync "$repo/charts/gakinn-controller" --reset-values \
  --set store.remote=git://gakinn-git/data.git --set 'sync.products[0]=payment' \
  --set sync.history.mode=latest --set sync.history.limit=1 --set sync.cleanup.enabled=true --wait
kubectl --context kind-gakinn-a wait --for=delete productversion/pv-payment-1 --timeout=120s
helm --kube-context kind-gakinn-a uninstall sync
kubectl --context kind-gakinn-a get productversion pv-payment-2
kubectl --context kind-gakinn-b get productversion pv-payment-1
kubectl --context kind-gakinn-b get productversion pv-payment-2

# One Kind is forbidden. The other must still see new Git commits.
git clone --mirror data.git older.git
docker run -d --network kind --name gakinn-older --user "$(id -u):$(id -g)" -v "$work/older.git:/srv/git/data.git:ro" \
  --entrypoint git golang:1.25-bookworm -c safe.directory=/srv/git/data.git daemon \
  --verbose --export-all --base-path=/srv/git --reuseaddr /srv/git/data.git
isolated=(kubectl --context kind-gakinn-a -n isolate)
chart=(helm --kube-context kind-gakinn-a --namespace isolate)
"${chart[@]}" install isolated "$repo/charts/gakinn-controller" --create-namespace \
  --set store.remote=git://gakinn-git/data.git --set 'sync.products[0]=payment' --set 'sync.projects[0]=api' \
  --set sync.interval=3s --set sync.fullResyncInterval=7s --wait
"${isolated[@]}" wait --for=create productversion/pv-payment-2 --timeout=120s
rbac=(kubectl --context kind-gakinn-a)
role=isolate-isolated-gakinn
original_rules=$("${rbac[@]}" get clusterrole "$role" -o json | jq -ce '{rules: .rules}')
"${rbac[@]}" patch clusterrole "$role" --type=json \
  --patch '[{"op":"replace","path":"/rules/0/resourceNames","value":["buildversions.gakinn.io"]}]'
blocked_product() {
  "${isolated[@]}" get configmap isolated-gakinn-state -o json | \
    jq -e '(.data["progress.json"] | fromjson | .["product/payment"].WorkHead // "") != ""' >/dev/null
}
for i in {1..40}; do if blocked_product; then break; fi; sleep 2; done
blocked_product
export RELEASE_ID=three
gakinn bump patch --from 1.0.0 --write
new=$(gakinn generate)
gakinn append --name file --platform linux --type archive --uri https://example.org/three --file .gakinn.yaml
gakinn publish
has_build() {
  "${isolated[@]}" get buildversions -o json | jq -e --arg v "$new" 'any(.items[]; .spec.version == $v)' >/dev/null
}
for i in {1..40}; do if has_build; then break; fi; sleep 2; done
has_build
blocked_product

# Undo the injected RBAC fault before Helm reapplies the ClusterRole.
# Restoring the exact chart rules avoids a field ownership conflict with kubectl-patch.
"${rbac[@]}" patch clusterrole "$role" --type=merge --patch "$original_rules"

# Changing the URL cannot discard the trusted head before checking ancestry.
"${chart[@]}" upgrade isolated "$repo/charts/gakinn-controller" --reuse-values \
  --set store.remote=git://gakinn-older/data.git --wait
for i in {1..40}; do
  if "${isolated[@]}" logs deployment/isolated-gakinn | grep -q RECOVERY_REQUIRED; then break; fi
  sleep 2
done
"${isolated[@]}" logs deployment/isolated-gakinn | grep RECOVERY_REQUIRED
"${chart[@]}" uninstall isolated
