#!/bin/sh
set -eu
ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
JOIN="$ROOT/join.sh"
set +e
sh "$JOIN" --server 'http://127.0.0.1:9' --token "abc
EVIL=1" >/tmp/join_out 2>/tmp/join_err
status=$?
set -e
if grep -qi 'downloading' /tmp/join_out /tmp/join_err; then
  echo "FAIL: newline-token reached download"; exit 1
fi
if [ "$status" -eq 0 ]; then
  echo "FAIL: newline-token exited 0"; exit 1
fi
echo "PASS: newline-token"
exit 0
