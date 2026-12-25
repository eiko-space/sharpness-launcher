package main

import (
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"time"
)

//go:embed daten
var daten embed.FS

func datei(p string) bool  { s, e := os.Stat(p); return e == nil && s.Mode().IsRegular() }
func ordner(p string) bool { s, e := os.Stat(p); return e == nil && s.IsDir() }

var (
	errKeinLauncher = errors.New("Ich finde den offiziellen Minecraft Launcher nicht. Installier ihn von minecraft.net und starte ihn einmal.")
	errLaeuft       = errors.New("Der Minecraft Launcher ist noch offen. Mach ihn ganz zu, dann drück nochmal auf Spielen.")
	reVersion       = regexp.MustCompile(`^[0-9A-Za-z.+-]{1,40}$`)
)

func profilName(loader string) string { return "fabric-loader-" + loader + "-" + mcVersion }

// fabric legt die Fabric-Version so an, wie es auch der offizielle Fabric Installer macht.
func (p Pfade) fabric(ctx context.Context, e *Einstellungen) error {
	if e.Loader != "" && datei(p.versionsDatei(e.Loader)) {
		return nil
	}
	var l []struct {
		Loader struct {
			Version string
			Stable  bool
		}
	}
	if err := holeJSON(ctx, fabricMeta+"/v2/versions/loader/"+mcVersion, &l); err != nil {
		return err
	}
	if len(l) == 0 {
		return errors.New("Fabric gibt es für " + mcVersion + " gerade nicht.")
	}
	v := l[0].Loader.Version
	for _, x := range l {
		if x.Loader.Stable {
			v = x.Loader.Version
			break
		}
	}
	if !reVersion.MatchString(v) {
		return errors.New("Fabric hat eine komische Antwort geschickt. Versuch es später nochmal.")
	}
	b, err := hole(ctx, fabricMeta+"/v2/versions/loader/"+mcVersion+"/"+v+"/profile/json", 4<<20)
	if err != nil {
		return err
	}
	var k struct{ ID, InheritsFrom, MainClass string }
	if json.Unmarshal(b, &k) != nil || k.ID != profilName(v) || k.InheritsFrom != mcVersion || k.MainClass == "" {
		return errors.New("Fabric hat eine komische Antwort geschickt. Versuch es später nochmal.")
	}
	if err := schreiben(p.versionsDatei(v), b); err != nil {
		return err
	}
	e.Loader = v
	return p.sichern(*e)
}

func (p Pfade) versionsDatei(loader string) string {
	n := profilName(loader)
	return filepath.Join(p.Minecraft, "versions", n, n+".json")
}

func javaArgs(e Einstellungen) string {
	s := fmt.Sprintf("-Xmx%dG", e.RAM)
	if e.Schlau && e.RAM >= 4 {
		s += fmt.Sprintf(" -Xms%dG -XX:+UseZGC", 2)
	}
	return s
}

func (p Pfade) profilDateien() (r []string) {
	for _, n := range []string{"launcher_profiles.json", "launcher_profiles_microsoft_store.json"} {
		if f := filepath.Join(p.Minecraft, n); datei(f) {
			r = append(r, f)
		}
	}
	return
}

// profil trägt "Sharpness" im offiziellen Launcher ein. Alles andere darin bleibt, wie es ist.
func (p Pfade) profil(e Einstellungen, laeuft bool) error {
	l := p.profilDateien()
	if len(l) == 0 {
		return errors.New("Starte den offiziellen Minecraft Launcher einmal und melde dich an. Danach klappt es hier.")
	}
	for _, f := range l {
		b, err := os.ReadFile(f)
		if err != nil {
			return err
		}
		var alles map[string]json.RawMessage
		profile := map[string]json.RawMessage{}
		if json.Unmarshal(b, &alles) != nil || alles == nil || (alles["profiles"] != nil && json.Unmarshal(alles["profiles"], &profile) != nil) {
			return errors.New("Die Profil-Datei vom Minecraft Launcher ist kaputt. Ich fass sie nicht an. Starte den Minecraft Launcher einmal, dann repariert er sie.")
		}
		if profile == nil {
			profile = map[string]json.RawMessage{}
		}
		alt := map[string]any{}
		_ = json.Unmarshal(profile[profilID], &alt)
		if alt == nil {
			alt = map[string]any{}
		}
		soll := map[string]any{"name": "Sharpness", "type": "custom", "icon": profilBild(), "lastVersionId": profilName(e.Loader), "gameDir": p.Spiel, "javaArgs": javaArgs(e)}
		if e.Breite > 0 && e.Hoehe > 0 {
			soll["resolution"] = map[string]any{"width": float64(e.Breite), "height": float64(e.Hoehe)}
		} else {
			delete(alt, "resolution")
		}
		gleich := true
		for k, v := range soll {
			gleich = gleich && reflect.DeepEqual(alt[k], v)
			alt[k] = v
		}
		if laeuft {
			if gleich {
				continue
			}
			return errLaeuft
		}
		jetzt := time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
		if alt["created"] == nil {
			alt["created"] = jetzt
		}
		alt["lastUsed"] = jetzt
		profile[profilID], _ = json.Marshal(alt)
		alles["profiles"], _ = json.Marshal(profile)
		neu, err := json.MarshalIndent(alles, "", "  ")
		if err != nil {
			return err
		}
		if s := f + ".vor-sharpness"; !datei(s) {
			if err := schreiben(s, b); err != nil {
				return err
			}
		}
		if err := schreiben(f, neu); err != nil {
			return err
		}
	}
	return nil
}

// eigenes legt Mod, Packs und Skins ab. Eine Mod, die der User ausgeschaltet hat, bleibt aus.
// datenHash ändert sich, sobald eine neue Version vom Launcher neue Packs, Skins oder eine neue Mod mitbringt.
var datenHash = sync.OnceValue(func() string {
	h := sha256.New()
	_ = fs.WalkDir(daten, "daten", func(n string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			b, _ := daten.ReadFile(n)
			h.Write([]byte(n))
			h.Write(b)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil))
})

func (p Pfade) eigenes(e *Einstellungen) error {
	mod, _ := daten.ReadFile("daten/Sharpness-Mod.jar")
	hash := datenHash()
	ziel := filepath.Join(p.mods(), "Sharpness-Mod.jar")
	aus := datei(ziel + ".disabled")
	if aus {
		ziel += ".disabled"
	}
	if !datei(ziel) && e.SetHash == "" || datei(ziel) && e.SetHash != hash {
		if err := schreiben(ziel, mod); err != nil {
			return err
		}
	}
	if e.SetHash != hash {
		l, _ := daten.ReadDir("daten")
		for _, x := range l {
			if strings.HasSuffix(x.Name(), ".png") {
				b, _ := daten.ReadFile("daten/" + x.Name())
				if err := schreiben(filepath.Join(p.skins(), x.Name()), b); err != nil {
					return err
				}
			}
		}
		e.SetHash = hash
		if b, _ := os.ReadFile(p.set()); !strings.Contains(string(b), `"fluegelform"`) { // von Version 3: das Design passend zur Farbe
			if err := p.setSetzen(map[string]any{"fluegelform": formen[e.Farbe]}); err != nil {
				return err
			}
		}
		if e.Farbe != "violett" || e.Umhang != "" {
			if err := p.faerben(e.Farbe, e.Umhang); err != nil {
				return err
			}
		}
		if t, ok := themaVon(e.Thema); ok { // neue Fassung vom Pack
			war := datei(filepath.Join(p.packs(), themaDatei(t)))
			n, err := p.themaBauen(e.Thema)
			if err == nil && !war { // frisch oder von Version 1 und 2: die alten Einzelpacks gehen aus, bleiben aber liegen
				err = p.themaPackAn(n)
			}
			if err != nil {
				return err
			}
		}
		p.packsAuffrischen(e.Thema)
		return p.sichern(*e)
	}
	return nil
}

// wegwerfen löscht nie richtig, sondern legt die Datei in den eigenen Papierkorb.
func (p Pfade) wegwerfen(f string) error {
	if err := os.MkdirAll(p.papierkorb(), 0o755); err != nil {
		return err
	}
	return offen(os.Rename(f, filepath.Join(p.papierkorb(), time.Now().Format("20060102-150405.000")+"_"+filepath.Base(f))))
}

func offen(err error) error {
	if err != nil && !os.IsNotExist(err) {
		return errors.New("Die Datei ist gerade in Benutzung. Mach Minecraft zu und versuch es nochmal.")
	}
	return err
}
