package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Der Launcher hält sich selbst aktuell. Neue Versionen liegen als normale Veröffentlichung in einem GitHub-Repository.
// Eine Datei wird nur genommen, wenn update.json mit unserem Schlüssel unterschrieben ist und die Prüfsumme stimmt.
// Beide Werte setzt packen.sh beim Bauen. Sind sie leer, ist das Update aus.
var (
	updateRepo       = "" // "name/repository"
	updateSchluessel = "" // öffentlicher Ed25519-Schlüssel, base64
	updateQuelle     = "https://github.com/"
)

type updateInfo struct {
	Version string `json:"version"`
	Datei   string `json:"datei"`
	SHA256  string `json:"sha256"`
	Groesse int64  `json:"groesse"`
}

var errUpdateKaputt = errors.New("Das Update war nicht echt oder kaputt, deshalb habe ich es nicht genommen.")

func versionZahlen(v string) (r [3]int, ok bool) {
	t := strings.Split(v, ".")
	if len(t) != 3 {
		return r, false
	}
	for i, x := range t {
		n, err := strconv.Atoi(x)
		if err != nil || n < 0 || strconv.Itoa(n) != x {
			return r, false
		}
		r[i] = n
	}
	return r, true
}

func neuer(neu, alt string) bool {
	a, ok1 := versionZahlen(neu)
	b, ok2 := versionZahlen(alt)
	if !ok1 || !ok2 {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return a[i] > b[i]
		}
	}
	return false
}

func updateLesen(b, unterschrift []byte, schluessel string) (u updateInfo, err error) {
	k, err := base64.StdEncoding.DecodeString(schluessel)
	if err != nil || len(k) != ed25519.PublicKeySize {
		return u, errUpdateKaputt
	}
	s, err := base64.StdEncoding.DecodeString(strings.TrimSpace(string(unterschrift)))
	if err != nil || !ed25519.Verify(k, b, s) || json.Unmarshal(b, &u) != nil {
		return updateInfo{}, errUpdateKaputt
	}
	if _, ok := versionZahlen(u.Version); !ok || u.Datei != "Sharpness-Launcher.exe" || u.Groesse <= 0 || u.Groesse > 400<<20 {
		return updateInfo{}, errUpdateKaputt
	}
	return u, nil
}

// updateHolen tauscht die Programmdatei aus und gibt die neue Version zurück. "" heißt: schon aktuell.
// Das laufende Programm bleibt, wie es ist. Beim nächsten Start ist die neue Version da.
func updateHolen(ctx context.Context, exe, jetzt string) (string, error) {
	if updateRepo == "" || updateSchluessel == "" {
		return "", nil
	}
	aus := updateQuelle + updateRepo + "/releases/"
	b, err := hole(ctx, aus+"latest/download/update.json", 1<<16)
	if err != nil {
		return "", err
	}
	s, err := hole(ctx, aus+"latest/download/update.json.sig", 1<<12)
	if err != nil {
		return "", err
	}
	u, err := updateLesen(b, s, updateSchluessel)
	if err != nil {
		return "", err
	}
	if !neuer(u.Version, jetzt) {
		return "", nil
	}
	d, err := hole(ctx, aus+"download/v"+u.Version+"/"+u.Datei, u.Groesse)
	if err != nil {
		return "", err
	}
	if h := sha256.Sum256(d); int64(len(d)) != u.Groesse || hex.EncodeToString(h[:]) != u.SHA256 {
		return "", errUpdateKaputt
	}
	return u.Version, exeTauschen(exe, d)
}

// exeTauschen legt die neue Datei daneben und benennt dann um. Klappt der zweite Schritt nicht, kommt die alte zurück.
func exeTauschen(exe string, neu []byte) error {
	t, alt := exe+".neu", exe+".alt"
	if err := os.WriteFile(t, neu, 0o755); err != nil {
		_ = os.Remove(t)
		return errors.New("Das Update passt nicht in den Ordner vom Launcher. Installier ihn mit der Setup-Datei, dann geht es von allein.")
	}
	_ = os.Remove(alt)
	if err := os.Rename(exe, alt); err != nil {
		_ = os.Remove(t)
		return err
	}
	if err := os.Rename(t, exe); err != nil {
		return errors.Join(err, os.Rename(alt, exe), os.Remove(t))
	}
	return nil
}

// updaten läuft neben dem Start her und stört nie: ohne Internet passiert einfach nichts.
func (a *App) updaten() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	if e, err := filepath.EvalSymlinks(exe); err == nil {
		exe = e
	}
	_ = os.Remove(exe + ".alt")
	ctx, zu := context.WithTimeout(context.Background(), 10*time.Minute)
	defer zu()
	if v, err := updateHolen(ctx, exe, appVersion); err == nil && v != "" {
		a.sag(func(x *Arbeit) { x.Update = v })
	}
}
