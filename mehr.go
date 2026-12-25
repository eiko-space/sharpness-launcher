package main

import (
	"archive/zip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

/* Welten */

type Welt struct {
	Ordner string `json:"ordner"`
	Zeit   int64  `json:"zeit"`
	Bild   string `json:"bild"`
}

func (p Pfade) welten() []Welt {
	r := []Welt{}
	l, _ := os.ReadDir(filepath.Join(p.Spiel, "saves"))
	for _, x := range l {
		d := filepath.Join(p.Spiel, "saves", x.Name())
		if i, err := os.Stat(filepath.Join(d, "level.dat")); err == nil {
			b, _ := os.ReadFile(filepath.Join(d, "icon.png"))
			r = append(r, Welt{x.Name(), i.ModTime().UnixMilli(), pngURL(b)})
		}
	}
	slices.SortFunc(r, func(a, b Welt) int { return int(max(-1, min(1, b.Zeit-a.Zeit))) })
	return r
}

func (p Pfade) weltSichern(n string) error {
	n, err := sicherName(n)
	quelle := filepath.Join(p.Spiel, "saves", n)
	if err != nil || !datei(filepath.Join(quelle, "level.dat")) {
		return errors.New("Die Welt ist nicht mehr da.")
	}
	ziel := filepath.Join(p.Basis, "sicherungen", n+"_"+time.Now().Format("2006-01-02_15-04-05")+".zip")
	if err := os.MkdirAll(filepath.Dir(ziel), 0o755); err != nil {
		return err
	}
	f, err := os.Create(ziel + ".teil")
	if err != nil {
		return err
	}
	z := zip.NewWriter(f)
	err = filepath.WalkDir(quelle, func(w string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() || d.Name() == "session.lock" {
			return err
		}
		rel, err := filepath.Rel(filepath.Dir(quelle), w)
		if err != nil {
			return err
		}
		q, err := os.Open(w)
		if err != nil {
			return errors.New("Die Welt ist gerade offen. Mach Minecraft zu und versuch es nochmal.")
		}
		defer q.Close()
		a, err := z.Create(filepath.ToSlash(rel))
		if err == nil {
			_, err = io.Copy(a, q)
		}
		return err
	})
	if e := z.Close(); err == nil {
		err = e
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		os.Remove(ziel + ".teil")
		return err
	}
	return os.Rename(ziel+".teil", ziel)
}

/* Loadouts: merken sich, welche Mods und Packs an sind */

type Loadout struct {
	Name  string   `json:"name"`
	Mods  []string `json:"mods"` // Mod-IDs, damit Updates nichts kaputtmachen
	Packs []string `json:"packs"`
}

func (p Pfade) loadouts() []Loadout {
	l := []Loadout{}
	if b, err := os.ReadFile(filepath.Join(p.Basis, "loadouts.json")); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return l
}

func (p Pfade) loadoutsSchreiben(l []Loadout) error {
	b, _ := json.MarshalIndent(l, "", " ")
	return schreiben(filepath.Join(p.Basis, "loadouts.json"), b)
}

func (p Pfade) loadoutMerken(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len([]rune(name)) > 24 {
		return errors.New("Gib dem Loadout einen Namen mit höchstens 24 Zeichen.")
	}
	n := Loadout{Name: name, Mods: []string{}, Packs: []string{}}
	for _, m := range p.modListe() {
		if m.An && m.ID != "" {
			n.Mods = append(n.Mods, m.ID)
		}
	}
	for _, k := range p.packListe() {
		if k.An && k.Datei != farbPack {
			n.Packs = append(n.Packs, k.Datei)
		}
	}
	l := slices.DeleteFunc(p.loadouts(), func(x Loadout) bool { return strings.EqualFold(x.Name, name) })
	if len(l) >= 12 {
		return errors.New("Mehr als 12 Loadouts gehen nicht. Lösch zuerst eins.")
	}
	return p.loadoutsSchreiben(append(l, n))
}

func (p Pfade) loadoutWeg(name string) error {
	return p.loadoutsSchreiben(slices.DeleteFunc(p.loadouts(), func(x Loadout) bool { return x.Name == name }))
}

func (p Pfade) loadoutAn(name string) error {
	for _, l := range p.loadouts() {
		if l.Name != name {
			continue
		}
		for _, m := range p.modListe() {
			if m.ID != "" {
				if err := p.modSchalten(m.Datei, slices.Contains(l.Mods, m.ID)); err != nil {
					return err
				}
			}
		}
		an := []string{}
		for _, k := range p.packListe() {
			if k.Datei == farbPack && k.An {
				an = append(an, farbPack)
			}
		}
		for _, n := range l.Packs {
			if _, err := os.Stat(filepath.Join(p.packs(), n)); err == nil {
				an = append(an, n)
			}
		}
		return p.packReihe(an)
	}
	return errors.New("Das Loadout gibt es nicht mehr.")
}

/* Shader für Iris */

func (p Pfade) shaderOrdner() string { return filepath.Join(p.Spiel, "shaderpacks") }

func (p Pfade) irisWerte() map[string]string {
	r := map[string]string{}
	b, _ := os.ReadFile(filepath.Join(p.Spiel, "config", "iris.properties"))
	for _, z := range strings.Split(string(b), "\n") {
		if k, v, ok := strings.Cut(strings.TrimSpace(z), "="); ok {
			r[k] = v
		}
	}
	return r
}

func (p Pfade) shader() []Pack {
	r, w := []Pack{}, p.irisWerte()
	l, _ := os.ReadDir(p.shaderOrdner())
	for _, x := range l {
		if n := x.Name(); strings.HasSuffix(n, ".zip") {
			r = append(r, Pack{Datei: n, An: w["shaderPack"] == n && w["enableShaders"] != "false"})
		}
	}
	return r
}

func (p Pfade) shaderAn(n string) error {
	w := p.irisWerte()
	if n != "" {
		if _, err := sicherName(n); err != nil || !datei(filepath.Join(p.shaderOrdner(), n)) {
			return errors.New("Der Shader ist nicht mehr da.")
		}
		w["shaderPack"] = n
	}
	w["enableShaders"] = map[bool]string{true: "true", false: "false"}[n != ""]
	k := []string{}
	for x := range w {
		k = append(k, x)
	}
	slices.Sort(k)
	s := ""
	for _, x := range k {
		s += x + "=" + w[x] + "\n"
	}
	return schreiben(filepath.Join(p.Spiel, "config", "iris.properties"), []byte(s))
}

func (p Pfade) shaderRein(n string, b []byte) error {
	n, err := sicherName(n)
	if err != nil {
		return err
	}
	z, err := zip.NewReader(strings.NewReader(string(b)), int64(len(b)))
	if err != nil {
		return errors.New("Das ist kein Shader.")
	}
	for _, f := range z.File {
		if strings.HasPrefix(f.Name, "shaders/") {
			return schreiben(filepath.Join(p.shaderOrdner(), n), b)
		}
	}
	return errors.New("In der ZIP fehlt der Ordner shaders.")
}

func (p Pfade) shaderLaden(ctx context.Context, projekt string) error {
	v, err := mrVersion(ctx, projekt, "iris")
	if err != nil {
		return err
	}
	u, name, sha := v.haupt()
	b, err := holeMod(ctx, u, sha)
	if err != nil {
		return err
	}
	if err := p.shaderRein(name, b); err != nil {
		return err
	}
	da := false
	for _, m := range p.modListe() {
		da = da || m.ID == "iris"
	}
	if !da {
		if err := p.modLaden(ctx, "iris"); err != nil {
			return err
		}
	}
	return p.shaderAn(name)
}

/* Konto aus dem offiziellen Launcher: nur Name und Spieler-ID, nie der Login selbst */

type Spieler struct {
	Name string `json:"name"`
	UUID string `json:"uuid"`
}

func (p Pfade) spielerErkennen() *Spieler {
	for _, n := range []string{"launcher_accounts_microsoft_store.json", "launcher_accounts.json"} {
		b, err := os.ReadFile(filepath.Join(p.Minecraft, n))
		if err != nil {
			continue
		}
		var d struct {
			ActiveAccountLocalID string `json:"activeAccountLocalId"`
			Accounts             map[string]struct{ MinecraftProfile struct{ ID, Name string } }
		}
		if json.Unmarshal(b, &d) != nil {
			continue
		}
		if a := d.Accounts[d.ActiveAccountLocalID].MinecraftProfile; a.Name != "" {
			return &Spieler{a.Name, a.ID}
		}
	}
	return nil
}

/* Papierkorb */

func (p Pfade) papierkorbGroesse() (n int64) {
	l, _ := os.ReadDir(p.papierkorb())
	for _, x := range l {
		if i, err := x.Info(); err == nil && !x.IsDir() {
			n += i.Size()
		}
	}
	return
}
