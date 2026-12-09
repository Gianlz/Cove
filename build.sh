#!/bin/sh
# Build the React app, then the single cove binary.
set -e
cd "$(dirname "$0")"

if command -v go >/dev/null 2>&1; then
  :
elif [ -x "$HOME/.local/go/bin/go" ]; then
  export PATH="$HOME/.local/go/bin:$PATH"
else
  echo "error: go not found (install Go or add it to PATH)" >&2
  exit 1
fi

( cd web && npm install && npm run build )
go build -o cove .
echo "built ./cove — run it, then open the URL it prints (includes your UI key)"