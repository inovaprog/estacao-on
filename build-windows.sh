#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")"
mode=${1:-}
if [[ $# -gt 1 || ( -n $mode && $mode != --update-only ) ]]; then
    echo "Uso: $0 [--update-only]" >&2
    exit 2
fi
version=${ESTACAO_VERSION:-$(<VERSION)}
channel=${ESTACAO_UPDATE_URL:-}
key=${ESTACAO_UPDATE_PUBLIC_KEY:-}
if [[ -n $key && -z $channel ]]; then
    channel=https://github.com/inovaprog/estacao-on/releases/latest/download/latest.json
fi
if [[ ! $version =~ ^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$ ]] ||
   [[ ( -n $channel || -n $key ) && ( ! $channel =~ ^https://[^[:space:]]+$ || ! $key =~ ^[A-Za-z0-9+/=]+$ ) ]]; then
    echo "Informe uma versão X.Y.Z e, para atualização, um canal HTTPS e sua chave pública em Base64." >&2
    exit 2
fi
release=dist/Estacao-v$version
mkdir -p "$release"
# The checked-in COFF resource allows normal Go cross-builds without LLVM.
# Regenerate it from the original artwork with scripts/generate-icon.sh.
test -f estacao_windows_amd64.syso
flags="-s -w -H=windowsgui -X=main.appVersion=$version"
if [[ -n $channel ]]; then
    flags+=" -X=main.updateManifestURL=$channel -X=main.updatePublicKey=$key"
fi
CGO_ENABLED=0 GOOS=windows GOARCH=amd64 go build -buildvcs=false -trimpath -ldflags="$flags" -o "$release/Estacao.exe" .
python3 - "$release" "$mode" <<'PY'
from pathlib import Path
import json, re, sys
from zipfile import ZipFile, ZIP_DEFLATED

folder = Path(sys.argv[1])
update_path = folder.with_name(f"{folder.name}-atualizacao.zip")
with ZipFile(update_path, "w", ZIP_DEFLATED, compresslevel=6) as z:
    z.write(folder/"Estacao.exe", "Estacao.exe")
with ZipFile(update_path) as z:
    assert z.testzip() is None
    assert z.namelist() == ["Estacao.exe"]
    assert z.read("Estacao.exe") == (folder/"Estacao.exe").read_bytes()
print(f"Atualização para instalações existentes: {update_path}")
if sys.argv[2] == "--update-only":
    sys.exit(0)

# Keep the existing BAT's working values byte-for-byte as text. The private
# configuration is not compiled into the executable or printed in build logs.
bat = Path("radio_init.bat").read_text(encoding="utf-8-sig")
destination = re.search(r'(?i)icecast://[^\s"]+', bat).group(0)
device = re.search(r'(?i)-i\s+audio="([^"]+)"', bat).group(1)
ffmpeg = re.search(r'(?im)^set\s+"FFMPEG=([^"]+)"', bat).group(1)
assert re.search(r'(?i)-ac\s+2\s+-ar\s+44100\s+-c:a\s+libmp3lame\s+-b:a\s+128k', bat)
cfg = {
    "schemaVersion": 1,
    "stationName": "Rádio Liderança",
    "deviceId": "dshow:audio=" + device,
    "icecastUrl": destination,
    "ffmpegPath": ffmpeg,
    # The client migration reads its real V5/V6 values before showing setup.
    "gainDb": 0,
    "startWithWindows": False,
    "transmitOnOpen": True,
    "archiveDir": r"%LOCALAPPDATA%\Radio Lideranca\Gravacoes",
    "retentionDays": 30,
    "bitrateKbps": 128,
    "sampleRate": 44100,
    "channels": 2,
    "theme": "light",
    "importLegacyPreferences": True
}
(folder / "station.json").write_text(json.dumps(cfg, ensure_ascii=False, indent=2) + "\n",encoding="utf-8")
(folder / "Configurar.cmd").write_bytes(b'@echo off\r\nstart "" "%~dp0Estacao.exe" --setup\r\n')
(folder / "LEIA-ME.txt").write_bytes(Path("README.md").read_text(encoding="utf-8").replace("\n", "\r\n").encode("utf-8-sig"))
zip_path = folder.with_name(f"{folder.name}-windows.zip")
with ZipFile(zip_path, "w", ZIP_DEFLATED, compresslevel=6) as z:
    for name in ("Estacao.exe", "station.json", "Configurar.cmd", "LEIA-ME.txt"):
        z.write(folder/name, name)
with ZipFile(zip_path) as z:
    assert z.testzip() is None
    packaged = json.loads(z.read("station.json"))
    assert packaged["icecastUrl"] == destination
    assert packaged["deviceId"] == "dshow:audio=" + device
    assert packaged["ffmpegPath"] == ffmpeg
    assert destination.encode() not in z.read("Estacao.exe")
print(f"Pacote Windows validado: {zip_path}")
print("Destino Icecast, fonte, FFmpeg e formato conferidos contra radio_init.bat.")
PY
