#!/usr/bin/env bash
set -euo pipefail
REPO="agentos"
CUR="${1:-}"
if [[ -z "$CUR" && -f VERSION ]]; then CUR=$(cat VERSION); fi
curl -fsSL "https://api.github.com/repos/gatesenman/$REPO/releases/latest" | python3 -c "import sys,json;d=json.load(sys.stdin);print('latest',d.get('tag_name'));print(d.get('html_url'))"
echo "Copyright © 2026 gaosichun540（ken · https://x.com/gaosichun540）"
