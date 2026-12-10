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
if [ "$1" = "windows" ]; then
  GOOS=windows GOARCH=amd64 go build -o cove.exe .
  echo "built ./cove.exe — send it to your Windows friend; they run it and open the URL it prints"
else
  go build -o cove .
  echo "built ./cove — run it, then open the URL it prints (includes your UI key)"
fi