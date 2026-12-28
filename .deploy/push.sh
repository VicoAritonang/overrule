#!/usr/bin/env bash
# usage: push.sh <local file> <remote path>
# Uploads in 1 MB parts, retries each part and verifies the checksum. It removes
# nothing: parts live in .deploy/parts and <remote path>.parts and are overwritten
# by the next upload.
set -u
D="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
SRC="$1"
DST="$2"
T="$D/parts"
mkdir -p "$T"
gzip -c "$SRC" > "$T/all.gz"
SUM=$(sha256sum "$SRC" | cut -d' ' -f1)
SIZE=$(wc -c < "$T/all.gz")
COUNT=$(( (SIZE + 1048575) / 1048576 ))
"$D/ssh.sh" -n "mkdir -p '$DST.parts'" || exit 1
LIST=""
for ((i = 0; i < COUNT; i++)); do
  name=$(printf 'part.%03d' "$i")
  dd if="$T/all.gz" of="$T/$name" bs=1048576 skip="$i" count=1 status=none
  want=$(sha256sum "$T/$name" | cut -d' ' -f1)
  ok=""
  for try in 1 2 3 4 5 6 7 8; do
    got=$("$D/ssh.sh" "cat > '$DST.parts/$name' && sha256sum '$DST.parts/$name' | cut -d' ' -f1" < "$T/$name" 2>/dev/null)
    if [ "$got" = "$want" ]; then ok=1; break; fi
    sleep 1
  done
  if [ -z "$ok" ]; then echo "part $name failed"; exit 1; fi
  LIST="$LIST '$DST.parts/$name'"
done
"$D/ssh.sh" -n "cat $LIST | gunzip > '$DST.new' && [ \"\$(sha256sum '$DST.new' | cut -d' ' -f1)\" = $SUM ] && chmod +x '$DST.new' && mv -f '$DST.new' '$DST' && echo uploaded"
