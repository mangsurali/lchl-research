#!/usr/bin/env bash
# Record the environment once per matrix (reported in the paper's setup table).
set -uo pipefail
HERE=$(cd "$(dirname "$0")" && pwd)
. "$HERE/lib.sh"
OUT=${1:?usage: env-snapshot.sh <dir>}
mkdir -p "$OUT"
{
  echo "# captured_utc=$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "## loadgen machine"; uname -a; python3 --version; nproc 2>/dev/null; free -m 2>/dev/null
  python3 -c "import aiohttp; print('aiohttp', aiohttp.__version__)" 2>&1
  echo "## kubernetes"; $KUBECTL version 2>&1
  $KUBECTL get nodes -o wide 2>&1
  $KUBECTL describe nodes 2>&1 | grep -E "Name:|cpu:|memory:|Kernel Version|OS Image|Container Runtime" 
  echo "## images"; k get pods -o jsonpath='{range .items[*]}{.metadata.name}{"\t"}{range .status.containerStatuses[*]}{.image}{"@"}{.imageID}{" "}{end}{"\n"}{end}' 2>&1
  echo "## metrics-server"; $KUBECTL top nodes 2>&1 | head -5
  echo "## orchestrator env"; k get deployment holistic-orchestrator -o jsonpath='{.spec.template.spec.containers[0].env}' 2>&1; echo
} > "$OUT/environment.txt"
echo "wrote $OUT/environment.txt"
