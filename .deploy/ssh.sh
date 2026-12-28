#!/usr/bin/env bash
# usage: ssh.sh <command>   (stdin is passed through)
D="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
exec ssh -i "$D/../../hackatons.pem" -o UserKnownHostsFile="$D/known_hosts" -o StrictHostKeyChecking=yes -o BatchMode=yes -o ConnectTimeout=15 -o ServerAliveInterval=15 ubuntu@52.76.88.87 "$@"
