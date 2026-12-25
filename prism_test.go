package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPrismEinrichten(t *testing.T) {
	d := t.TempDir()
	p := Pfade{Basis: d, Spiel: filepath.Join(d, "spiel")}
	os.MkdirAll(filepath.Join(p.Spiel, "saves", "Meine Welt"), 0o755)
	os.WriteFile(filepath.Join(p.Spiel, "saves", "Meine Welt", "level.dat"), []byte("welt"), 0o644)
	e := Einstellungen{RAM: 5, Loader: "0.20.1", Schlau: true, Breite: 1280, Hoehe: 720}
	for i := 0; i < 2; i++ { // zweimal: beim zweiten Mal darf nichts kaputtgehen
		if err := p.prismEinrichten(e); err != nil {
			t.Fatal(err)
		}
	}
	inst := filepath.Join(p.prismDaten(), "instances", "Sharpness")
	if b, _ := os.ReadFile(filepath.Join(inst, "minecraft", "saves", "Meine Welt", "level.dat")); string(b) != "welt" {
		t.Fatal("Welt nicht über die Verbindung zu sehen")
	}
	b, _ := os.ReadFile(filepath.Join(inst, "instance.cfg"))
	for _, x := range []string{"MaxMemAlloc=5120", "JvmArgs=-XX:+UseZGC", "MinecraftWinWidth=1280", "name=Sharpness"} {
		if strings.Count(string(b), x+"\n") != 1 {
			t.Fatal("fehlt oder doppelt: "+x, string(b))
		}
	}
	b, _ = os.ReadFile(filepath.Join(inst, "mmc-pack.json"))
	if !strings.Contains(string(b), mcVersion) || !strings.Contains(string(b), "0.20.1") {
		t.Fatal(string(b))
	}
	// Ein echter, voller Ordner wird nie weggeworfen.
	v := filepath.Join(d, "voll")
	os.MkdirAll(v, 0o755)
	os.WriteFile(filepath.Join(v, "wichtig"), []byte("x"), 0o644)
	if verbinden(v, p.Spiel) == nil || !datei(filepath.Join(v, "wichtig")) {
		t.Fatal("voller Ordner angefasst")
	}
	// Verbindung lösen lässt den Spielordner in Ruhe.
	if err := os.Remove(filepath.Join(inst, "minecraft")); err != nil || !datei(filepath.Join(p.Spiel, "saves", "Meine Welt", "level.dat")) {
		t.Fatal("Lösen hat Dateien mitgenommen", err)
	}
	if n := iniSetzen("[General]\r\na=1\r\nb=2\r\n[UI]\r\na=9\r\n", [][2]string{{"a", "3"}, {"c", "4"}}); n != "[General]\nc=4\na=3\nb=2\n[UI]\na=9\n" {
		t.Fatalf("%q", n)
	}
}

func TestPrismPaket(t *testing.T) {
	f := os.Getenv("PRISM_ZIP")
	if f == "" {
		t.Skip("PRISM_ZIP fehlt")
	}
	b, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if s := sha256.Sum256(b); hex.EncodeToString(s[:]) != prismSumme {
		t.Fatal("falsche Prüfsumme")
	}
	p := Pfade{Basis: t.TempDir()}
	if err := p.prismAuspacken(b); err != nil || !datei(filepath.Join(p.prismOrdner(), "prismlauncher.exe")) || !datei(filepath.Join(p.prismOrdner(), "Qt6Core.dll")) {
		t.Fatal(err)
	}
	b[len(b)/2] ^= 1
	if s := sha256.Sum256(b); hex.EncodeToString(s[:]) == prismSumme {
		t.Fatal("kaputte Datei nicht erkannt")
	}
}

// Der ganze Weg vom Klick auf Spielen: Fabric liegt schon da, Prism ist ein kleines Ersatzprogramm.
func TestPrismStart(t *testing.T) {
	if os.PathSeparator != '/' {
		t.Skip("nur mit sh")
	}
	d := t.TempDir()
	p := Pfade{Basis: d, Spiel: filepath.Join(d, "spiel"), Minecraft: filepath.Join(d, "mc")}
	aus, prog := filepath.Join(d, "aus"), filepath.Join(d, "prism.sh")
	os.WriteFile(prog, []byte("#!/bin/sh\nprintf '%s ' \"$@\" > "+aus+"\nsleep 0.5\n"), 0o755)
	t.Setenv("SHARPNESS_PRISM", prog)
	e := p.laden()
	e.Fertig, e.Loader, e.Start = true, "0.20.1", "prism"
	if err := schreiben(p.versionsDatei(e.Loader), []byte(`{"id":"`+profilName(e.Loader)+`"}`)); err != nil {
		t.Fatal(err)
	}
	if err := p.sichern(e); err != nil {
		t.Fatal(err)
	}
	a := &App{p: p}
	if err := a.ueberPrism(context.Background(), "a.de"); err != nil {
		t.Skip("ohne Netz: ", err)
	}
	if s := a.stand(); !a.spiel.Load() || !s.Spiel || len(s.Hinweis) != 1 {
		t.Fatalf("%+v", s)
	}
	if a.ueberPrism(context.Background(), "") == nil {
		t.Fatal("zweimal gestartet")
	}
	for i := 0; i < 40 && a.spiel.Load(); i++ {
		time.Sleep(50 * time.Millisecond)
	}
	b, _ := os.ReadFile(aus)
	if a.spiel.Load() || a.stand().Absturz || string(b) != "--dir "+p.prismDaten()+" --launch Sharpness --server a.de " {
		t.Fatalf("%q %+v", b, a.stand())
	}
	if k := a.konto(); k == nil || k.Name != "Spieler" {
		t.Fatal("ohne Minecraft Launcher bleibt man am Tor hängen")
	}
}
