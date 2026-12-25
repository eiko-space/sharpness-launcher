// freigabe: macht den Schlüssel für die Updates und unterschreibt eine neue Version.
//
//	go run ./freigabe schluessel DATEI          neuer Schlüssel, der öffentliche Teil wird ausgegeben
//	go run ./freigabe unterschreiben DATEI VERSION EXE ORDNER   schreibt update.json und update.json.sig
package main

import (
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

func muss(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	log.SetFlags(0)
	switch a := os.Args[1:]; {
	case len(a) == 2 && a[0] == "schluessel":
		oeff, priv, err := ed25519.GenerateKey(nil)
		muss(err)
		f, err := os.OpenFile(a[1], os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // nie einen vorhandenen überschreiben
		muss(err)
		_, err = fmt.Fprintln(f, base64.StdEncoding.EncodeToString(priv.Seed()))
		muss(err)
		muss(f.Close())
		fmt.Println(base64.StdEncoding.EncodeToString(oeff))
	case len(a) == 5 && a[0] == "unterschreiben":
		s, err := os.ReadFile(a[1])
		muss(err)
		k, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(s)))
		muss(err)
		if len(k) != ed25519.SeedSize {
			log.Fatal("Das ist kein Schlüssel von diesem Programm.")
		}
		d, err := os.ReadFile(a[3])
		muss(err)
		h := sha256.Sum256(d)
		b, err := json.Marshal(map[string]any{"version": a[2], "datei": "Sharpness-Launcher.exe", "sha256": hex.EncodeToString(h[:]), "groesse": len(d)})
		muss(err)
		muss(os.WriteFile(filepath.Join(a[4], "update.json"), b, 0o644))
		u := ed25519.Sign(ed25519.NewKeyFromSeed(k), b)
		muss(os.WriteFile(filepath.Join(a[4], "update.json.sig"), []byte(base64.StdEncoding.EncodeToString(u)), 0o644))
	default:
		log.Fatal("schluessel DATEI | unterschreiben DATEI VERSION EXE ORDNER")
	}
}
