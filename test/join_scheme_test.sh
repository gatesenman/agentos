#!/bin/sh
set -eu
ROOT="$(CDPATH= cd -- "$(dirname "$0")/.." && pwd)"
JOIN="$ROOT/join.sh"
fail=0
check() {
  name=$1; shift
  set +e
  sh "$JOIN" "$@" >/tmp/join_out 2>/tmp/join_err
  status=$?
  set -e
  if grep -qi 'downloading' /tmp/join_out /tmp/join_err; then
    echo "FAIL: $name reached download"; fail=1
  elif [ "$status" -eq 0 ]; then
    echo "FAIL: $name exited 0"; fail=1
  else
    echo "PASS: $name"
  fi
}
check file-scheme --server 'file:///etc/passwd' --token tok
check javascript-scheme --server 'javascript:alert(1)' --token tok
exit $fail
