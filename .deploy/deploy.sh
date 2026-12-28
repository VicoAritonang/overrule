#!/usr/bin/env bash
# Builds the server, uploads it with its settings and restarts it on EC2.
set -euo pipefail
D="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"; cd "$D/../server"
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags='-s -w' -o "$D/overrule" ./cmd/overrule
"$D/push.sh" "$D/overrule" /home/ubuntu/overrule/overrule.next
{ cat "$D/local.env"; echo "ADDR='127.0.0.1:8080'"; echo "WEB_ORIGINS='https://overrule-sim.vercel.app,http://localhost:3000'"; echo "REPLAY_ONLY='${REPLAY_ONLY-1}'"; echo "BUDGET_USD='${BUDGET_USD:-0.2}'"; } | "$D/ssh.sh" 'umask 077; cat > ~/overrule/server.env'
"$D/ssh.sh" 'bash -s' <<'REMOTE'
set -e
sudo tee /etc/systemd/system/overrule.service >/dev/null <<'UNIT'
[Unit]
Description=Overrule simulator server
After=network-online.target
Wants=network-online.target
[Service]
User=ubuntu
WorkingDirectory=/home/ubuntu/overrule
EnvironmentFile=/home/ubuntu/overrule/server.env
ExecStart=/home/ubuntu/overrule/overrule
Restart=always
RestartSec=2
TimeoutStopSec=15
Environment=GOMEMLIMIT=600MiB
MemoryMax=900M
NoNewPrivileges=true
ProtectSystem=strict
ProtectHome=read-only
PrivateTmp=true
[Install]
WantedBy=multi-user.target
UNIT
sudo systemctl daemon-reload
mv -f ~/overrule/overrule.next ~/overrule/overrule
sudo systemctl enable --quiet overrule
sudo systemctl restart overrule
for i in $(seq 1 20); do curl -fs -m 3 localhost:8080/healthz && break; sleep 1; done; echo
systemctl is-active overrule
REMOTE
