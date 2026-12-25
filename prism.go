package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Direktstart über Prism Launcher: ein freier, offener Launcher (GPL-3.0, prismlauncher.org) mit eigener Freigabe von Microsoft.
// Sharpness lädt das unveränderte Programm von dessen offizieller Seite, legt eine Instanz an und startet sie mit dem
// dafür gedachten Befehl --launch. Die Anmeldung macht der User im Fenster von Prism. Sharpness liest sie nie.
const (
	prismVersion = "11.1.1"
	prismDatei   = "PrismLauncher-Windows-MinGW-w64-Portable-" + prismVersion + ".zip"
	prismSumme   = "05841d0b3bfc0a8212658457cc6035e1c29cd7ffae919464e874e384cbe8d062"
	prismInstanz = "Sharpness"
)

var prismAdresse = "https://github.com/PrismLauncher/PrismLauncher/releases/download/" + prismVersion + "/" + prismDatei

func (p Pfade) prismOrdner() string { return filepath.Join(p.Basis, "prism") }
func (p Pfade) prismDaten() string  { return filepath.Join(p.Basis, "prism-daten") }
func (p Pfade) prismProgramm() string {
	if x := os.Getenv("SHARPNESS_PRISM"); x != "" { // nur für Tests
		return x
	}
	return filepath.Join(p.prismOrdner(), "prismlauncher.exe")
}

// prismHolen lädt Prism einmal herunter. Es zählt nur genau die Datei mit der bekannten Prüfsumme.
func (p Pfade) prismHolen(ctx context.Context) error {
	if datei(p.prismProgramm()) {
		return nil
	}
	if runtime.GOOS != "windows" {
		return errNurWindows
	}
	b, err := hole(ctx, prismAdresse, 120<<20)
	if err != nil {
		return err
	}
	if s := sha256.Sum256(b); hex.EncodeToString(s[:]) != prismSumme {
		return errors.New("Prism Launcher kam kaputt an. Versuch es nochmal.")
	}
	return p.prismAuspacken(b)
}

func (p Pfade) prismAuspacken(b []byte) error {
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return errors.New("Prism Launcher ließ sich nicht auspacken.")
	}
	neu := p.prismOrdner() + ".neu"
	if err := os.RemoveAll(neu); err != nil {
		return offen(err)
	}
	for _, f := range z.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if !filepath.IsLocal(f.Name) || !f.Mode().IsRegular() {
			return errors.New("In der Prism-Datei steckt ein komischer Pfad.")
		}
		d := ausZip(z, f.Name, 80<<20)
		if d == nil && f.UncompressedSize64 > 0 {
			return errors.New("Prism Launcher ließ sich nicht auspacken.")
		}
		if err := schreiben(filepath.Join(neu, filepath.FromSlash(f.Name)), d); err != nil {
			return schreibFehler(err)
		}
	}
	if err := os.RemoveAll(p.prismOrdner()); err != nil {
		return offen(err)
	}
	return os.Rename(neu, p.prismOrdner())
}

// iniSetzen ändert nur die genannten Werte. Was Prism selbst dort ablegt, bleibt stehen.
func iniSetzen(alt string, werte [][2]string) string {
	var l []string
	if alt = strings.TrimSpace(strings.ReplaceAll(alt, "\r\n", "\n")); alt != "" {
		l = strings.Split(alt, "\n")
	}
	kopf := -1
	for i, z := range l {
		if strings.TrimSpace(z) == "[General]" {
			kopf = i
			break
		}
	}
	if kopf < 0 {
		l, kopf = append([]string{"[General]"}, l...), 0
	}
	for _, w := range werte {
		da := false
		for i := kopf + 1; i < len(l) && !strings.HasPrefix(l[i], "["); i++ {
			if n, _, ok := strings.Cut(l[i], "="); ok && strings.TrimSpace(n) == w[0] {
				l[i], da = w[0]+"="+w[1], true
				break
			}
		}
		if !da {
			l = append(l[:kopf+1], append([]string{w[0] + "=" + w[1]}, l[kopf+1:]...)...)
		}
	}
	return strings.Join(l, "\n") + "\n"
}

func iniDatei(f string, werte [][2]string) error {
	b, err := os.ReadFile(f)
	if err != nil && !os.IsNotExist(err) {
		return offen(err)
	}
	if n := iniSetzen(string(b), werte); n != string(b) {
		return schreiben(f, []byte(n))
	}
	return nil
}

// prismEinrichten legt die Instanz an. Sie benutzt denselben Spielordner wie sonst auch: Welten, Mods und Packs bleiben, wo sie sind.
func (p Pfade) prismEinrichten(e Einstellungen) error {
	d := p.prismDaten()
	inst := filepath.Join(d, "instances", prismInstanz)
	if err := os.MkdirAll(inst, 0o755); err != nil {
		return schreibFehler(err)
	}
	cfg := filepath.Join(d, "prismlauncher.cfg")
	if !datei(cfg) { // danach gehört die Datei Prism und dem User
		if err := iniDatei(cfg, [][2]string{{"ConfigVersion", "1.3"}, {"Language", "de"}, {"ApplicationTheme", "dark"}, {"IconTheme", "pe_colored"}, {"AutomaticJavaSwitch", "true"}, {"AutomaticJavaDownload", "true"}, {"UserAskedAboutAutomaticJavaDownload", "true"}}); err != nil {
			return err
		}
	}
	if err := iniDatei(cfg, [][2]string{{"CloseAfterLaunch", "true"}, {"QuitAfterGameStop", "true"}, {"ShowConsole", "false"}}); err != nil {
		return err
	}
	w := [][2]string{{"ConfigVersion", "1.3"}, {"InstanceType", "OneSix"}, {"name", prismInstanz}, {"OverrideMemory", "true"}, {"MinMemAlloc", "512"}, {"MaxMemAlloc", fmt.Sprint(e.RAM * 1024)}}
	schalter := []string{}
	for _, a := range strings.Fields(javaArgs(e)) {
		if !strings.HasPrefix(a, "-Xm") {
			schalter = append(schalter, a)
		}
	}
	w = append(w, [2]string{"OverrideJavaArgs", "true"}, [2]string{"JvmArgs", strings.Join(schalter, " ")}, [2]string{"OverrideWindow", fmt.Sprint(e.Breite > 0)})
	if e.Breite > 0 && e.Hoehe > 0 {
		w = append(w, [2]string{"MinecraftWinWidth", fmt.Sprint(e.Breite)}, [2]string{"MinecraftWinHeight", fmt.Sprint(e.Hoehe)})
	}
	if err := iniDatei(filepath.Join(inst, "instance.cfg"), w); err != nil {
		return err
	}
	if err := prismTeile(filepath.Join(inst, "mmc-pack.json"), e.Loader); err != nil {
		return err
	}
	return verbinden(filepath.Join(inst, "minecraft"), p.Spiel)
}

// prismTeile trägt Minecraft und Fabric ein, aber nur, wenn etwas anderes drinsteht. Weitere Teile sucht Prism selbst dazu.
func prismTeile(f, loader string) error {
	type teil struct {
		UID     string `json:"uid"`
		Version string `json:"version"`
		Wichtig bool   `json:"important,omitempty"`
	}
	var da struct {
		Teile []teil `json:"components"`
	}
	if b, err := os.ReadFile(f); err == nil {
		_ = json.Unmarshal(b, &da)
	}
	soll, stimmt := []teil{{"net.minecraft", mcVersion, true}, {"net.fabricmc.fabric-loader", loader, false}}, 0
	for _, t := range da.Teile {
		if (t.UID == soll[0].UID && t.Version == soll[0].Version) || (t.UID == soll[1].UID && t.Version == soll[1].Version) {
			stimmt++
		}
	}
	if stimmt == 2 {
		return nil
	}
	b, _ := json.MarshalIndent(map[string]any{"formatVersion": 1, "components": soll}, "", "    ")
	return schreiben(f, b)
}

// verbinden macht aus "von" einen Verweis auf den Ordner "nach". Ein echter Ordner wird nie angefasst.
func verbinden(von, nach string) error {
	if err := os.MkdirAll(nach, 0o755); err != nil {
		return schreibFehler(err)
	}
	a, err1 := os.Stat(von)
	b, err2 := os.Stat(nach)
	if err1 == nil && err2 == nil && os.SameFile(a, b) {
		return nil
	}
	if _, err := os.Lstat(von); err == nil {
		if err := os.Remove(von); err != nil { // geht nur bei einem alten Verweis oder einem leeren Ordner
			return errors.New("Im Ordner " + von + " liegt schon was. Benenn ihn um und versuch es nochmal.")
		}
	}
	if err := verweis(von, nach); err != nil {
		return errors.New("Prism Launcher ließ sich nicht mit deinem Spielordner verbinden.")
	}
	if a, err1 = os.Stat(von); err1 != nil || err2 != nil || !os.SameFile(a, b) {
		os.Remove(von)
		return errors.New("Prism Launcher ließ sich nicht mit deinem Spielordner verbinden.")
	}
	return nil
}

// ueberPrism startet das Spiel und merkt, wenn es wieder zu ist: Prism beendet sich nach dem Spiel von selbst.
func (a *App) ueberPrism(ctx context.Context, server string) error {
	if a.spiel.Load() {
		return errors.New("Minecraft läuft schon. Vielleicht wartet noch das Fenster von Prism Launcher.")
	}
	e := a.p.laden()
	if !e.Fertig {
		return errors.New("Richte den Launcher zuerst ein.")
	}
	erstes := !datei(filepath.Join(a.p.prismDaten(), "accounts.json"))
	a.schritt("Prism Launcher wird geladen", 0, 3)
	if err := a.p.prismHolen(ctx); err != nil {
		return err
	}
	a.schritt("Alles wird geprüft", 1, 3)
	if err := func() error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if err := a.p.fabric(ctx, &e); err != nil {
			return err
		}
		if err := a.p.eigenes(&e); err != nil {
			return err
		}
		return a.p.prismEinrichten(e)
	}(); err != nil {
		return err
	}
	a.schritt("Minecraft startet", 2, 3)
	arg := []string{"--dir", a.p.prismDaten(), "--launch", prismInstanz}
	if server != "" {
		arg = append(arg, "--server", server)
	}
	c := exec.Command(a.p.prismProgramm(), arg...)
	c.Dir = filepath.Dir(a.p.prismProgramm())
	losgeloest(c)
	if err := c.Start(); err != nil {
		return errors.New("Prism Launcher ließ sich nicht starten. Blockiert ihn dein Virenschutz?")
	}
	a.spiel.Store(true)
	a.sag(func(x *Arbeit) {
		x.Spiel = true
		if erstes {
			x.Hinweis = append(x.Hinweis, "Nur beim ersten Mal: Meld dich im Fenster von Prism Launcher mit Microsoft an. Danach geht Spielen direkt.")
		}
	})
	beginn := time.Now()
	go func() {
		err := c.Wait()
		a.spiel.Store(false)
		a.sag(func(x *Arbeit) { x.Spiel, x.Absturz = false, err != nil && time.Since(beginn) > 20*time.Second })
	}()
	return nil
}
