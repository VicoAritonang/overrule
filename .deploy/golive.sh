#!/usr/bin/env bash
# Deploys with live models on. The budget is what was spent so far plus $1 (default 0.20 USD).
set -euo pipefail
cd "$(dirname "${BASH_SOURCE[0]}")/.."
.deploy/ssh.sh 'sudo systemctl restart overrule; sleep 3' # flushes and re-reads the spending
S=$(.deploy/ssh.sh 'journalctl -u overrule --no-pager -n 40 | grep -o "spent=[0-9.e-]*" | tail -1' | cut -d= -f2)
B=$(python -c "print(round($S+${1:-0.2},4))"); echo "spent $S budget $B"
REPLAY_ONLY= BUDGET_USD=$B .deploy/deploy.sh
