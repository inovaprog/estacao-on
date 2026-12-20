#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mkdir -p dist
CGO_ENABLED=1 GOOS=linux GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w" -o dist/radio-lideranca-linux-amd64 .
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="-s -w -H=windowsgui" -o dist/RadioLideranca.exe .
python3 - <<'PY'
from zipfile import ZipFile, ZIP_DEFLATED
with ZipFile("dist/RadioLideranca-windows-v4.zip","w",ZIP_DEFLATED,compresslevel=6) as z:
    z.write("dist/RadioLideranca.exe","RadioLideranca.exe")
    z.write("README.md","README.md")
with ZipFile("dist/RadioLideranca-windows-v4.zip") as z:
    assert z.testzip() is None
PY
echo "Executáveis disponíveis em dist/"
