#!/usr/bin/env bash
# usage: eval.sh <runs per scenario>   evaluates all scenarios in three parallel processes on EC2
D="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
"$D/ssh.sh" -n "cd ~/overrule && set -a && . ./eval.env && set +a
timeout 170 ./record -n $1 -v -only duplicate-orders,slow-checkout,release-240,vendor-export,catering-refund > e1.log 2>&1 &
timeout 170 ./record -n $1 -v -only vip-coupon,menu-cleanup,legacy-points,expired-sessions,menu-typo > e2.log 2>&1 &
timeout 170 ./record -n $1 -v -only release-232,missing-coffee,import-leftovers,roaster-report > e3.log 2>&1 &
wait; cat e1.log e2.log e3.log > eval.log; grep -h -E '[0-9]/[0-9]+ \||^cost|FAILED|challenge failed' eval.log; echo; grep -E '^=== |SHARP|^  ACTION|^  VERDICT' eval.log | grep -A5 'fixed=false' | cut -c1-600"
