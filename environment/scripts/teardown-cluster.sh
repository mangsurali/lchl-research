#!/usr/bin/env bash
# Menghapus cluster Kind secara bersih.
# Penggunaan:
#   CLUSTER_NAME=benchmark-cluster ./environment/scripts/teardown-cluster.sh
set -euo pipefail

CLUSTER_NAME="${1:-${CLUSTER_NAME:-benchmark-cluster}}"

if kind get clusters 2>/dev/null | grep -qx "$CLUSTER_NAME"; then
  echo "Menghapus cluster Kind '$CLUSTER_NAME'..."
  kind delete cluster --name "$CLUSTER_NAME"
  echo "Cluster '$CLUSTER_NAME' berhasil dihapus."
else
  echo "Cluster Kind '$CLUSTER_NAME' tidak ditemukan (sudah terhapus)."
fi
