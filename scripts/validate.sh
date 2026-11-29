#!/usr/bin/env bash
# Validates the chart and renders every overlay like ArgoCD does
# (kustomize-envsubst plugin of kube-infra), then checks the schemas.
# Usage: scripts/validate.sh [cluster-domain]   (default: a fake sslip.io domain)
set -euo pipefail

root=$(cd "$(dirname "$0")/.." && pwd)
domain=${1:-203-0-113-10.sslip.io}
work=$(mktemp -d)
trap 'rm -r -- "$work"' EXIT

# InnoDBCluster is skipped: its schema in the datree catalog forbids
# metadata.namespace (catalog bug). The MySQL Operator validates it on admission.
kubeconform_strict() {
  kubeconform -strict -summary -ignore-missing-schemas -skip InnoDBCluster \
    -schema-location default \
    -schema-location 'https://raw.githubusercontent.com/datreeio/CRDs-catalog/main/{{.Group}}/{{.ResourceKind}}_{{.ResourceAPIVersion}}.json' \
    "$@"
}

echo "== helm lint"
helm lint --strict "$root/charts/kube-app"

echo "== helm template"
helm template kube-app "$root/charts/kube-app" --namespace app >"$work/chart.yaml"
kubeconform_strict "$work/chart.yaml"

# Work on a copy: the substitution edits files in place.
cp -r "$root/charts" "$root/deploy" "$work/"
for overlay in "$work"/deploy/overlays/*/; do
  name=$(basename "$overlay")
  echo "== overlay $name"
  find "$overlay" -type f -name '*.yaml' -exec sed -i "s|\${CLUSTER_DOMAIN}|${domain}|g" {} +
  kustomize build --enable-helm "$overlay" >"$work/$name.yaml"
  # Only the names passed by the ArgoCD Application are substituted (shell
  # variables of the job scripts stay as they are).
  if grep -nE '\$\{(CLUSTER_DOMAIN|APP_REGISTRY)\}' "$work/$name.yaml"; then
    echo "FAIL placeholder left in overlay $name" >&2
    exit 1
  fi
  kubeconform_strict "$work/$name.yaml"
  echo "ok    $name ($(grep -c '^kind:' "$work/$name.yaml") objects)"
done
