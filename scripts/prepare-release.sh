#!/usr/bin/env bash
set -euo pipefail

if [[ $# -ne 2 ]]; then
    echo "Uso: $0 VERSÃO CAMINHO_DA_CHAVE_PRIVADA" >&2
    exit 2
fi

version=$1
signing_key=$(realpath -- "$2")
cd "$(dirname "$0")/.."
repo_root=$(pwd -P)
case "$signing_key" in
    "$repo_root"/*)
        echo "Guarde a chave de assinatura fora do repositório." >&2
        exit 2
        ;;
esac

release="dist/Estacao-v$version"
if [[ -e $release/latest.json || -e $release/latest.json.sig ]]; then
    echo "O manifesto desta versão já existe. Use uma nova versão para publicar outro executável." >&2
    exit 2
fi

public_key=$(openssl pkey -in "$signing_key" -pubout -outform DER | openssl base64 -A)
repo=https://github.com/inovaprog/estacao-on
ESTACAO_VERSION="$version" \
ESTACAO_UPDATE_URL="$repo/releases/latest/download/latest.json" \
ESTACAO_UPDATE_PUBLIC_KEY="$public_key" \
    ./build-windows.sh --generic

temp_dir=$(mktemp -d)
cleanup() {
    python3 - "$temp_dir" <<'PY'
from pathlib import Path
from sys import argv

directory = Path(argv[1])
for name in ("latest.json", "latest.json.sig", "public.pem"):
    (directory / name).unlink(missing_ok=True)
directory.rmdir()
PY
}
trap cleanup EXIT

python3 - "$release/Estacao.exe" "$version" "$temp_dir/latest.json" "$repo" <<'PY'
from hashlib import sha256
from pathlib import Path
from sys import argv
import json

executable, version, manifest, repository = argv[1:]
data = Path(executable).read_bytes()
release = {
    "version": version,
    "os": "windows",
    "arch": "amd64",
    "url": f"{repository}/releases/download/v{version}/Estacao.exe",
    "size": len(data),
    "sha256": sha256(data).hexdigest(),
}
Path(manifest).write_text(json.dumps(release, indent=2) + "\n", encoding="utf-8")
PY

openssl pkey -in "$signing_key" -pubout -out "$temp_dir/public.pem"
openssl pkeyutl -sign -rawin -inkey "$signing_key" \
    -in "$temp_dir/latest.json" -out "$temp_dir/latest.json.sig"
if [[ $(wc -c < "$temp_dir/latest.json.sig") -ne 64 ]]; then
    echo "Use uma chave de assinatura Ed25519." >&2
    exit 2
fi
openssl pkeyutl -verify -rawin -pubin -inkey "$temp_dir/public.pem" \
    -in "$temp_dir/latest.json" -sigfile "$temp_dir/latest.json.sig"
mv -- "$temp_dir/latest.json" "$temp_dir/latest.json.sig" "$release/"

printf 'Anexos da release v%s:\n' "$version"
printf '%s\n' "$release/Estacao.exe" "$release/latest.json" "$release/latest.json.sig" "$release-atualizacao.zip" "$release-windows.zip"
