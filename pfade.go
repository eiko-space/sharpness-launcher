package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	mcVersion    = "26.4.1"
	datenVersion = "5141" // Datenversion von 26.4.1, steht in options.txt
	profilID     = "sharpness-launcher"
)

// appVersion steht nur hier. packen.sh liest sie für den Installer aus.
const appVersion = "5.8.0"

// eigeneApp ist die Client-ID der eigenen Microsoft-App. packen.sh setzt sie beim Bauen, sobald es sie gibt.
var eigeneApp = ""

// Pfade: alles Eigene liegt getrennt vom normalen .minecraft, damit nichts kaputtgeht.
type Pfade struct{ Basis, Spiel, Minecraft string }

func standardPfade() Pfade {
	roaming := os.Getenv("APPDATA")
	mc := filepath.Join(roaming, ".minecraft")
	if roaming == "" {
		heim, _ := os.UserHomeDir()
		roaming, mc = filepath.Join(heim, ".local", "share"), filepath.Join(heim, ".minecraft")
		if runtime.GOOS == "darwin" {
			roaming = filepath.Join(heim, "Library", "Application Support")
			mc = filepath.Join(roaming, "minecraft")
		}
	}
	basis := filepath.Join(roaming, "SharpnessLauncher")
	if x := os.Getenv("SHARPNESS_BASIS"); x != "" { // nur für Tests
		basis, mc = filepath.Join(x, "SharpnessLauncher"), filepath.Join(x, ".minecraft")
	}
	return Pfade{basis, filepath.Join(basis, "spiel"), mc}
}

func (p Pfade) mods() string        { return filepath.Join(p.Spiel, "mods") }
func (p Pfade) packs() string       { return filepath.Join(p.Spiel, "resourcepacks") }
func (p Pfade) optionen() string    { return filepath.Join(p.Spiel, "options.txt") }
func (p Pfade) set() string         { return filepath.Join(p.Spiel, "config", "sharpness.json") }
func (p Pfade) screenshots() string { return filepath.Join(p.Spiel, "screenshots") }
func (p Pfade) papierkorb() string  { return filepath.Join(p.Basis, "papierkorb") }
func (p Pfade) skins() string       { return filepath.Join(p.Basis, "skins") }

type Einstellungen struct {
	RAM       int    `json:"ram"` // in GB
	Loader    string `json:"loader"`
	Fertig    bool   `json:"fertig"`
	Schlau    bool   `json:"schlau"` // Java-Schalter gegen Ruckler
	Skin      string `json:"skin"`
	SetHash   string `json:"setHash"`
	Farbe     string `json:"farbe"`
	Breite    int    `json:"breite"`
	Hoehe     int    `json:"hoehe"`
	AutoMod   bool   `json:"autoMod"` // Mods beim Start vom Launcher aktualisieren
	Figur     bool   `json:"figur"`
	Letzte    int64  `json:"letzte"` // letztes Mod-Update
	App       string `json:"appId"`  // eigene Microsoft-App für den Direktstart
	Thema     string `json:"thema"`
	AutoThema bool   `json:"autoThema"` // Thema wechselt mit der Jahreszeit
	Saison    string `json:"saison"`    // zuletzt von selbst angezogen
	Umhang    string `json:"umhang"`
	Klick     bool   `json:"klick"` // im Minecraft Launcher von selbst auf Spielen drücken
	Lebendig  bool   `json:"lebendig"`
	Start     string `json:"start"` // "prism" direkt über Prism Launcher, "mc" über den Minecraft Launcher, leer: noch nicht gefragt
}

func (p Pfade) laden() Einstellungen {
	e := Einstellungen{RAM: ramVorschlag(ramGesamt()), Schlau: true, Farbe: "violett", Figur: true, Thema: "sharpness", Klick: true, Lebendig: true}
	if b, err := os.ReadFile(filepath.Join(p.Basis, "launcher.json")); err == nil {
		_ = json.Unmarshal(b, &e)
	}
	if e.App == "" {
		e.App = eigeneApp
	}
	e.RAM = max(2, min(e.RAM, 16))
	return e
}

func (p Pfade) sichern(e Einstellungen) error {
	b, _ := json.MarshalIndent(e, "", "  ")
	return schreiben(filepath.Join(p.Basis, "launcher.json"), b)
}

// Hälfte vom PC, aber nie mehr als 6 GB: mehr macht Minecraft nicht schneller.
func ramVorschlag(gesamt int) int {
	if gesamt == 0 {
		return 4
	}
	return max(2, min(gesamt/2, 6))
}

// schreiben ersetzt eine Datei am Stück, damit bei einem Absturz nie eine halbe Datei liegen bleibt.
func schreiben(ziel string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(ziel), 0o755); err != nil {
		return err
	}
	t, err := os.CreateTemp(filepath.Dir(ziel), ".neu-*")
	if err != nil {
		return err
	}
	_, err = t.Write(b)
	if e := t.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(t.Name(), ziel)
	}
	if err != nil {
		os.Remove(t.Name())
	}
	return err
}

var errName = errors.New("Der Dateiname geht nicht.")

// sicherName lässt nur reine Dateinamen durch, nie einen Weg in andere Ordner.
func sicherName(n string) (string, error) {
	if n == "" || n == "." || n == ".." || len(n) > 200 || strings.ContainsAny(n, "/\\:*?\"<>|") || strings.HasPrefix(n, ".") {
		return "", errName
	}
	for _, r := range n {
		if r < 32 {
			return "", errName
		}
	}
	return n, nil
}
