#!/usr/bin/env bash
# Sets the version deployed by GitOps: image tag of the prod overlay and
# appVersion of the chart. Used by the release job of the CI, or by hand
# for a rollback (see docs/release.md).
# Usage: scripts/set-version.sh <version> [kube-app | pod-invaders]
#   e.g. scripts/set-version.sh 1.3.0-faulty
set -euo pipefail

version=${1:?usage: $0 <version> [kube-app | pod-invaders]}
app=${2:-kube-app}
if [[ ! $version =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$ ]]; then
  echo "not a semver version: $version" >&2
  exit 2
fi

root=$(cd "$(dirname "$0")/.." && pwd)
case "$app" in
  kube-app) overlay="$root/deploy/overlays/prod/kustomization.yaml" ;;
  pod-invaders) overlay="$root/deploy/game/overlays/prod/kustomization.yaml" ;;
  *) echo "unknown application: $app" >&2; exit 2 ;;
esac
chart="$root/charts/$app/Chart.yaml"

# Each file holds exactly one such line: fail loudly if that ever changes.
for file_pattern in "$overlay:^    newTag: " "$chart:^appVersion: "; do
  file=${file_pattern%%:*}
  pattern=${file_pattern#*:}
  count=$(grep -cE "$pattern" "$file" || true)
  if [[ $count -ne 1 ]]; then
    echo "expected one line matching '$pattern' in $file, found $count" >&2
    exit 1
  fi
done

sed -i -E "s/^(    newTag: ).*/\1\"${version}\"/" "$overlay"
sed -i -E "s/^(appVersion: ).*/\1\"${version}\"/" "$chart"
echo "deployed version of ${app} set to ${version}"
