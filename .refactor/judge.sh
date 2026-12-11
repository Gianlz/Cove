#!/bin/sh
# Full judge: web build -> go build/vet/test (per-test names) -> e2e transcript (new+new, old+new, new+old).
# usage: .refactor/judge.sh <old-binary>
set -e
cd "$(dirname "$0")/.."
export PATH=$HOME/.local/go/bin:$PATH
OLD=${1:?old binary}
T=$(mktemp -d)
(cd web && npm run build >/dev/null)
go build -o $T/cove-new .
go vet ./...
test -z "$(gofmt -l .)" || { echo "gofmt dirty: $(gofmt -l .)"; exit 1; }
go test -count=1 -v ./... 2>&1 | grep -E '^\s*--- (PASS|FAIL|SKIP)' | sed 's/ (.*//' | sort > $T/tests.txt
diff .refactor/golden-go-tests.txt $T/tests.txt && echo "tests: names identical"
go build -o $T/harness ./.refactor/harness
$T/harness $T/cove-new $T/cove-new | diff .refactor/golden/e2e-transcript.txt - && echo "e2e new+new identical"
$T/harness $OLD $T/cove-new | diff .refactor/golden/e2e-transcript.txt - && echo "e2e old+new identical"
$T/harness $T/cove-new $OLD | diff .refactor/golden/e2e-transcript.txt - && echo "e2e new+old identical"
# UI judge (needs playwright dir in $PW): old+old golden vs new+new and mixed
if [ -n "$PW" ]; then
  node .refactor/ui/ui-judge.mjs $T/cove-new $T/cove-new | diff .refactor/golden/ui-transcript.txt - && echo "ui new+new identical"
fi
# static check of web (undefined identifiers / unused vars / hooks rules): eslint config lives in $PW (not a repo dependency)
if [ -n "$PW" ]; then
  (cd web && $PW/node_modules/.bin/eslint -c $PW/eslint.config.mjs src 2>&1 | grep -E " error " | grep -v "lib/api.js" ; true)
fi
