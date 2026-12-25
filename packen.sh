#!/bin/bash
# packen.sh ORDNER: baut Sharpness-Launcher.exe und Sharpness-Setup.msi. Ohne Packer, ohne Verschleierung, ohne Admin-Rechte.
# Wahlweise: UPDATE_REPO, UPDATE_PUB (Auto-Update), UPDATE_KEY (Datei, macht update.json), MS_APP (Client-ID),
#            ZERT (Zertifikat .pfx) und ZERT_PASS_DATEI (Code-Signatur)
set -e; cd "$(dirname "$0")"; Z=$(realpath -m "${1:?Ordner fehlt}"); mkdir -p "$Z"; T=$(mktemp -d); trap 'rm -rf "$T"' EXIT
V=$(sed -n 's/^const appVersion = "\(.*\)"/\1/p' pfade.go); grep -q "\"FileVersion\": \"$V\"" winres/winres.json || { echo "winres.json hat eine andere Version als $V"; exit 1; }
signiere() { [ -n "$ZERT" ] || return 0; osslsigncode sign -pkcs12 "$ZERT" -readpass "$ZERT_PASS_DATEI" -h sha256 -n "Sharpness Launcher" ${ZEITSTEMPEL:+-ts "$ZEITSTEMPEL"} -in "$1" -out "$1.s" > /dev/null; mv "$1.s" "$1"; echo "signiert: $(basename "$1")"; }
"${GOWINRES:-go-winres}" make --arch amd64 --in winres/winres.json
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -X main.updateRepo=$UPDATE_REPO -X main.updateSchluessel=$UPDATE_PUB -X main.eigeneApp=$MS_APP" -o "$T/Sharpness-Launcher.exe" .
signiere "$T/Sharpness-Launcher.exe"
sed 's/\r$//; s/$/\r/' ANLEITUNG.txt > "$T/ANLEITUNG.txt"; cp ui/lizenzen.txt "$T/Lizenzen.txt"
python3 -c "import sys; from PIL import Image; Image.open('winres/icon.png').convert('RGBA').save(sys.argv[1], sizes=[(16, 16), (32, 32), (48, 48), (256, 256)])" "$T/launcher.ico"
wixl -a x64 -D VERSION=$V -D QUELLE="$T" -D ICON="$T/launcher.ico" -o "$T/Sharpness-Setup.msi" installer/Sharpness.wxs
signiere "$T/Sharpness-Setup.msi"
[ -z "$UPDATE_KEY" ] || go run ./freigabe unterschreiben "$UPDATE_KEY" "$V" "$T/Sharpness-Launcher.exe" "$T"
rm "$T/ANLEITUNG.txt" "$T/Lizenzen.txt" "$T/launcher.ico"; mv "$T"/* "$Z/"; ls -la "$Z"
