package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
	"time"
)

func TestDrueckenKnopf(t *testing.T) {
	gross := func(n string) uiKnopf { return uiKnopf{n, true, true, 260, 60} }
	klein := func(n string) uiKnopf { return uiKnopf{n, true, true, 60, 24} }
	aus, versteckt, leer := gross("Play"), gross("Play"), gross("Play")
	aus.An, versteckt.Sichtbar, leer.Breite = false, false, 0
	for name, f := range map[string]struct {
		l    []uiKnopf
		soll int
		err  error
	}{
		"englisch":          {[]uiKnopf{klein("Settings"), gross("PLAY")}, 1, nil},
		"deutsch":           {[]uiKnopf{gross("  Spielen ")}, 0, nil},
		"polnisch":          {[]uiKnopf{gross("GRAJ")}, 0, nil},
		"russisch":          {[]uiKnopf{gross("ИГРАТЬ")}, 0, nil},
		"Reiter und Knopf":  {[]uiKnopf{klein("Spielen"), gross("SPIELEN")}, 1, nil},
		"zwei gleiche":      {[]uiKnopf{gross("Play"), gross("Play")}, -1, errNichtEindeutig},
		"Rückfrage":         {[]uiKnopf{gross("Play"), klein("Cancel")}, -1, errNichtEindeutig},
		"gesperrt":          {[]uiKnopf{aus}, -1, errKnopfAus},
		"groß gesperrt":     {[]uiKnopf{klein("Play"), aus}, -1, errKnopfAus},
		"versteckt":         {[]uiKnopf{versteckt, leer}, -1, errKnopfFehlt},
		"nicht angemeldet":  {[]uiKnopf{gross("MICROSOFT LOGIN")}, -1, errMcAnmelden},
		"Anmelden und Play": {[]uiKnopf{gross("Play"), klein("Sign in")}, -1, errMcAnmelden},
		"nichts":            {nil, -1, errKnopfFehlt},
		"falsche Wörter":    {[]uiKnopf{gross("Play Demo"), gross("Buy"), gross("Install"), gross("Kaufen"), gross("Installieren"), gross("Play offline"), gross("Play now"), gross("Spielen!"), gross("Installieren und spielen"), gross("")}, -1, errKnopfFehlt},
	} {
		i, err := waehleKnopf(f.l)
		will(t, i == f.soll && err == f.err, fmt.Sprint(name, i, err))
	}
	for s, soll := range map[string]bool{"Sharpness": true, "SHARPNESS": true, "Sharpness fabric-loader-0.20.1-26.4.1": true, "SharpnessHD": false, "Neueste Version": false, "": false} {
		will(t, profilSichtbar([]string{"x", s}) == soll, s)
	}
}

func TestDrueckenCodes(t *testing.T) {
	da := map[int]bool{0: true}
	for _, x := range druckCodes {
		will(t, !da[x.code] && druckCode(x.err) == x.code && druckFehler(x.code) == x.err, fmt.Sprint(x))
		da[x.code] = true
	}
	will(t, druckFehler(0) == nil && druckCode(nil) == 0 && druckFehler(-1073741819) == errDruckUnklar && druckCode(errors.New("x")) == 10, "unbekannt")
	for _, a := range [][]string{{"x"}, {"x", "--ohne-fenster"}, {"x", "--druecken", "y"}} {
		_, ja := drueckenBefehl(a)
		will(t, !ja, fmt.Sprint(a))
	}
	if runtime.GOOS != "windows" {
		c, ja := drueckenBefehl([]string{"x", "--druecken"})
		will(t, ja && c == 64, "nur Windows")
	}
	var e einmal
	will(t, e.druecken() && !e.druecken() && !e.sperren(), "zweimal gedrückt")
	var g einmal
	will(t, g.sperren() && !g.druecken(), "nach Abbruch gedrückt")
}

// Kein Test: spielt das Kind mit einem festen Exit-Code.
func TestHelferKind(t *testing.T) {
	if c := os.Getenv("SHARPNESS_CODE"); c != "" {
		if c == "haengt" {
			time.Sleep(time.Minute)
		}
		n, _ := strconv.Atoi(c)
		os.Exit(n)
	}
}

func TestDrueckenExtern(t *testing.T) {
	p, ctx := neu(t), context.Background()
	tauschen(t, &spielFrist, 300*time.Millisecond)
	tauschen(t, &logTakt, 20*time.Millisecond)
	code := ""
	tauschen(t, &druckProgramm, func(ctx context.Context) (*exec.Cmd, error) {
		c := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestHelferKind$")
		c.Env = append(os.Environ(), "SHARPNESS_CODE="+code)
		return c, nil
	})
	for c, soll := range map[string]error{"3": errMcAnmelden, "4": errFalschesProfil, "10": errDruckUnklar, "99": errDruckUnklar} {
		code = c
		_, err := p.drueckenUndWarten(ctx, nil)
		will(t, err == soll, c+fmt.Sprint(err))
	}
	code = "0"
	log := filepath.Join(p.Spiel, "logs", "latest.log")
	ok(t, schreiben(log, []byte("[10:00:00] [main/INFO]: Loading Minecraft")))
	da, err := p.drueckenUndWarten(ctx, nil)
	will(t, !da && err == nil, "altes Log zählt nicht")
	// ein noch laufendes altes Spiel schreibt weiter: zählt auch nicht
	ok(t, schreiben(log, []byte("[10:00:00] [main/INFO]: Loading Minecraft 26.4.1 with Fabric Loader 0.20.1\nnoch mehr")))
	alt, _ := os.ReadFile(log)
	go func() { time.Sleep(100 * time.Millisecond); os.WriteFile(log, append(alt, "mehr"...), 0o644) }()
	da, err = p.drueckenUndWarten(ctx, nil)
	will(t, !da && err == nil, "altes Spiel zählt nicht")
	tauschen(t, &spielFrist, 20*time.Second)
	go func() {
		time.Sleep(200 * time.Millisecond)
		os.WriteFile(log, []byte("[10:05:00] [main/INFO]: Loading Minecraft"), 0o644)
	}()
	da, err = p.drueckenUndWarten(ctx, nil)
	will(t, da && err == nil, "Start nicht erkannt")
	code = "haengt"
	kurz, zu := context.WithTimeout(ctx, 200*time.Millisecond)
	defer zu()
	_, err = p.drueckenUndWarten(kurz, nil)
	will(t, err == errDruckUnklar, fmt.Sprint(err))
}
