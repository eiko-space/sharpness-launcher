package main

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdate(t *testing.T) {
	oeff, priv, _ := ed25519.GenerateKey(nil)
	_, fremd, _ := ed25519.GenerateKey(nil)
	neu := []byte("neue Programmdatei")
	h := sha256.Sum256(neu)
	gut := updateInfo{"5.1.0", "Sharpness-Launcher.exe", hex.EncodeToString(h[:]), int64(len(neu))}
	mit := func(f func(*updateInfo)) updateInfo { x := gut; f(&x); return x }
	for _, x := range []struct {
		name    string
		u       updateInfo
		k       ed25519.PrivateKey
		datei   []byte
		version string
		fehler  bool
	}{
		{"neu", gut, priv, neu, "5.1.0", false},
		{"gleich", mit(func(u *updateInfo) { u.Version = "5.0.0" }), priv, neu, "", false},
		{"älter", mit(func(u *updateInfo) { u.Version = "4.9.9" }), priv, neu, "", false},
		{"fremder Schlüssel", gut, fremd, neu, "", true},
		{"Datei vertauscht", gut, priv, []byte("boese Programmdatei"[:len(neu)]), "", true},
		{"Datei zu groß", gut, priv, append(neu, 1), "", true},
		{"Pfad", mit(func(u *updateInfo) { u.Datei = "../x.exe" }), priv, neu, "", true},
		{"Version kaputt", mit(func(u *updateInfo) { u.Version = "5.1.0/../.." }), priv, neu, "", true},
	} {
		b, _ := json.Marshal(x.u)
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/a/b/releases/latest/download/update.json":
				_, _ = w.Write(b)
			case "/a/b/releases/latest/download/update.json.sig":
				_, _ = w.Write([]byte(base64.StdEncoding.EncodeToString(ed25519.Sign(x.k, b))))
			case "/a/b/releases/download/v5.1.0/Sharpness-Launcher.exe":
				_, _ = w.Write(x.datei)
			default:
				http.NotFound(w, r)
			}
		}))
		updateQuelle, updateRepo, updateSchluessel = s.URL+"/", "a/b", base64.StdEncoding.EncodeToString(oeff)
		exe := filepath.Join(t.TempDir(), "x.exe")
		_ = os.WriteFile(exe, []byte("alt"), 0o755)
		v, err := updateHolen(context.Background(), exe, "5.0.0")
		s.Close()
		if v != x.version && !x.fehler || (err != nil) != x.fehler {
			t.Errorf("%s: %q %v", x.name, v, err)
		}
		soll := "alt"
		if x.version != "" {
			soll = string(neu)
		}
		if b, _ := os.ReadFile(exe); string(b) != soll {
			t.Errorf("%s: Datei ist %q", x.name, b)
		}
		if _, err := os.Stat(exe + ".neu"); err == nil {
			t.Errorf("%s: .neu liegt noch da", x.name)
		}
	}
	updateRepo = ""
	if v, err := updateHolen(context.Background(), "", "1.0.0"); v != "" || err != nil {
		t.Error("ohne Repository darf nichts passieren", v, err)
	}
	updateSchluessel, updateQuelle = "", "https://github.com/"
}

func TestNeuer(t *testing.T) {
	for _, x := range []struct {
		a, b string
		ja   bool
	}{{"4.10.0", "4.9.9", true}, {"5.0.0", "5.0.0", false}, {"4.9.9", "5.0.0", false}, {"5.0", "4.0.0", false}, {"+5.0.0", "4.0.0", false}} {
		if neuer(x.a, x.b) != x.ja {
			t.Error(x)
		}
	}
}
