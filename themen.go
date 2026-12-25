package main

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

// Themen: basis.zip ist das volle Pack, themen/<id>.zip enthält nur, was ein Thema anders macht.
// Daraus baut der Launcher fertige Packs, auch gemischt aus mehreren Themen (Werkstatt).

type Thema struct {
	ID    string            `json:"id"`
	Name  string            `json:"name"`
	Satz  string            `json:"satz"`
	Farbe map[string]string `json:"farben"`
	Part  string            `json:"partikel"`
	Set   string            `json:"set"`
}

type Teil struct {
	ID   string   `json:"id"`
	Name string   `json:"name"`
	Must []string `json:"-"`
	re   *regexp.Regexp
}

var themen = sync.OnceValue(func() []Thema {
	r := []Thema{}
	l, _ := ui.ReadDir("ui/themen")
	for _, x := range l {
		var t Thema
		b, _ := ui.ReadFile("ui/themen/" + x.Name() + "/thema.json")
		if json.Unmarshal(b, &t) == nil && t.ID == x.Name() {
			r = append(r, t)
		}
	}
	reihe := []string{"sharpness", "weihnachten", "silvester", "frost", "valentin", "ostern", "sommer", "halloween", "blutmond"}
	slices.SortStableFunc(r, func(a, b Thema) int { return slices.Index(reihe, a.ID) - slices.Index(reihe, b.ID) })
	return r
})

func themaVon(id string) (Thema, bool) {
	for _, t := range themen() {
		if t.ID == id {
			return t, true
		}
	}
	return Thema{}, false
}

var teileListe = sync.OnceValue(func() []Teil {
	b, _ := daten.ReadFile("daten/teile.json")
	var m map[string]struct {
		Name   string
		Muster []string
	}
	_ = json.Unmarshal(b, &m)
	r := []Teil{}
	for _, id := range []string{"schwerter", "werkzeuge", "ruestung", "totem_kristall", "bloecke", "tnt", "kisten", "herzen", "leiste", "menue", "himmel", "sonstiges"} {
		x, ok := m[id]
		if !ok {
			continue
		}
		l := []string{}
		for _, s := range x.Muster {
			q := regexp.QuoteMeta(s)
			q = strings.ReplaceAll(q, `\*\*`, `.*`)
			q = strings.ReplaceAll(q, `\*`, `[^/]*`)
			if strings.Contains(s, "*") {
				q += "$"
			}
			l = append(l, q)
		}
		if len(l) == 0 {
			l = []string{"$^"}
		}
		r = append(r, Teil{id, x.Name, x.Muster, regexp.MustCompile("^(?:" + strings.Join(l, "|") + ")")})
	}
	return r
})

func teilVon(n string) string {
	for _, t := range teileListe() {
		if t.re.MatchString(n) {
			return t.ID
		}
	}
	return "sonstiges"
}

func offenesZip(n string) (map[string]*zip.File, error) {
	b, err := daten.ReadFile(n)
	if err != nil {
		return nil, err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, err
	}
	r := map[string]*zip.File{}
	for _, f := range z.File {
		if !f.FileInfo().IsDir() {
			r[f.Name] = f
		}
	}
	return r, nil
}

// packBauen mischt die Themen. wahl: Teil -> Thema, haupt gilt für alles ohne eigene Wahl.
func packBauen(haupt string, wahl map[string]string, text string) ([]byte, error) {
	basis, err := offenesZip("daten/basis.zip")
	if err != nil {
		return nil, err
	}
	extra := map[string]map[string]*zip.File{}
	namen := map[string]bool{}
	for n := range basis {
		namen[n] = true
	}
	for _, t := range append([]string{haupt}, werte(wahl)...) {
		if _, ok := themaVon(t); !ok {
			return nil, errors.New("Dieses Thema gibt es nicht.")
		}
		if t == "sharpness" || extra[t] != nil {
			continue
		}
		if extra[t], err = offenesZip("daten/themen/" + t + ".zip"); err != nil {
			return nil, err
		}
		for n := range extra[t] {
			namen[n] = true
		}
	}
	l := []string{}
	for n := range namen {
		l = append(l, n)
	}
	slices.Sort(l)
	var w bytes.Buffer
	z := zip.NewWriter(&w)
	for _, n := range l {
		if n == "pack.mcmeta" {
			continue
		}
		t := haupt
		if x, ok := wahl[teilVon(n)]; ok && n != "pack.png" {
			t = x
		}
		f := extra[t][n]
		if f == nil {
			f = basis[n]
		}
		if f == nil {
			continue // gehört zu einem Thema, das für diesen Teil nicht gewählt ist
		}
		if err := z.Copy(f); err != nil { // ohne neu zu packen, darum schnell
			return nil, err
		}
	}
	m, _ := json.Marshal(map[string]any{
		"pack": map[string]any{"description": text, "min_format": 104, "max_format": 104},
		// Sodium warnt sonst bei jedem Start. Den Himmel zeichnet das Spiel selbst, den Rest nimmt Sodium einfach nicht.
		"sodium": map[string]any{"ignored_shaders": []string{"terrain.fsh", "clouds.vsh", "fog.glsl", "light.glsl"}},
	})
	x, err := z.Create("pack.mcmeta")
	if err == nil {
		_, err = x.Write(m)
	}
	if err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	return w.Bytes(), nil
}

func werte(m map[string]string) (r []string) {
	for _, v := range m {
		r = append(r, v)
	}
	return
}

const eigenesPack = "Eigenes "

func themaDatei(t Thema) string {
	if t.ID == "sharpness" {
		return "SHARPNESS 16x.zip"
	}
	return "SHARPNESS 16x " + t.Name + ".zip"
}

// istThema: Packs, von denen immer nur eins an ist.
func istThema(n string) bool {
	return strings.HasPrefix(n, "SHARPNESS 16x") || strings.HasPrefix(n, eigenesPack) || strings.HasPrefix(n, "Sharpness-")
}

// themaPackAn macht ein Pack an und die anderen Themen aus. Packs von woanders bleiben an, aber darunter.
func (p Pfade) themaPackAn(n string) error {
	an := []string{}
	for _, k := range p.packListe() {
		if k.An && k.Datei == farbPack {
			an = append(an, farbPack)
		}
	}
	an = append(an, n)
	for _, k := range p.packListe() {
		if k.An && !istThema(k.Datei) {
			an = append(an, k.Datei)
		}
	}
	return p.packReihe(an)
}

func (p Pfade) themaBauen(id string) (string, error) {
	t, ok := themaVon(id)
	if !ok {
		return "", errors.New("Dieses Thema gibt es nicht.")
	}
	b, err := packBauen(id, nil, "§d§lSHARPNESS §f16x\n§7"+t.Name)
	if err != nil {
		return "", err
	}
	n := themaDatei(t)
	return n, offen(schreiben(filepath.Join(p.packs(), n), b))
}

// capeZum: jedes Flügel-Design hat sein eigenes Cape. Fehlt eins, ist es das Sharpness-Cape aus der Mod.
var capeZum = map[string]string{"frost": "schneeflocke", "daemon": "blutdrache", "natter": "giftklinge", "engel": "sonnenklinge", "falter": "rosenherz", "mecha": "klinge", "phoenix": "kuerbis"}

func capeZu(farbe string) string { return capeZum[formen[farbe]] }

// capeFaerbt: diese Capes nehmen deine Farbe an, die anderen haben ihre eigene.
var capeFaerbt = map[string]bool{"schwert": true, "drache": true, "dornenherz": true, "mond": true}

// themaAn zieht alles auf einmal um: Texture Pack, Flügel, Cape und Launcher.
func (p Pfade) themaAn(id string, e *Einstellungen, sag func(string, int, int)) error {
	t, ok := themaVon(id)
	if !ok {
		return errors.New("Dieses Thema gibt es nicht.")
	}
	sag(t.Name+" wird angezogen", 0, 3)
	n, err := p.themaBauen(id)
	if err != nil {
		return err
	}
	if err := p.themaPackAn(n); err != nil {
		return err
	}
	if _, ok := farben[t.Set]; ok && t.Set != e.Farbe {
		sag("Dein Set wird gefärbt", 1, 3)
		if err := p.faerben(t.Set, capeZu(t.Set)); err != nil {
			return err
		}
		e.Farbe = t.Set
	} else if err := p.umhangSetzen(capeZu(t.Set), e.Farbe); err != nil {
		return err
	}
	e.Umhang = capeZu(t.Set)
	if err := p.setFrei("eigenescape", true); err != nil {
		return err
	}
	if err := p.setFrei("fluegelfarbe", ""); err != nil {
		return err
	}
	if f, ok := formen[t.Set]; ok {
		if err := p.setFrei("fluegelform", f); err != nil {
			return err
		}
	}
	// jedes Thema hat ein eigenes Totem, das soll man auch sehen
	if err := p.setFrei("totem", id == "sharpness"); err != nil {
		return err
	}
	e.Thema = id
	sag("Fertig", 3, 3)
	return p.sichern(*e)
}

/* Werkstatt: eigene Mischungen */

type Mischung struct {
	Datei string            `json:"datei"`
	Name  string            `json:"name"`
	Haupt string            `json:"haupt"`
	Wahl  map[string]string `json:"wahl"`
}

func (p Pfade) mischungen() []Mischung {
	l := []Mischung{}
	if b, err := os.ReadFile(filepath.Join(p.Basis, "werkstatt.json")); err == nil {
		_ = json.Unmarshal(b, &l)
	}
	return slices.DeleteFunc(l, func(m Mischung) bool { return !datei(filepath.Join(p.packs(), m.Datei)) })
}

func (p Pfade) mischen(name, haupt string, wahl map[string]string) error {
	name = strings.TrimSpace(name)
	if _, err := sicherName(name); err != nil || len([]rune(name)) > 30 {
		return errors.New("Gib deinem Pack einen Namen mit höchstens 30 Buchstaben, ohne Sonderzeichen.")
	}
	b, err := packBauen(haupt, wahl, "§d§l"+strings.ReplaceAll(name, "§", "")+"\n§7Selbst gemischt")
	if err != nil {
		return err
	}
	m := Mischung{eigenesPack + name + ".zip", name, haupt, wahl}
	if err := offen(schreiben(filepath.Join(p.packs(), m.Datei), b)); err != nil {
		return err
	}
	l := slices.DeleteFunc(p.mischungen(), func(x Mischung) bool { return x.Datei == m.Datei })
	b, _ = json.MarshalIndent(append(l, m), "", " ")
	if err := schreiben(filepath.Join(p.Basis, "werkstatt.json"), b); err != nil {
		return err
	}
	return p.themaPackAn(m.Datei)
}

// packsAuffrischen baut nach einem Update die anderen Themen und die eigenen Mischungen neu, die schon da sind.
// Klappt eins nicht, bleibt einfach die alte Fassung liegen.
func (p Pfade) packsAuffrischen(ohne string) {
	for _, t := range themen() {
		if t.ID != ohne && datei(filepath.Join(p.packs(), themaDatei(t))) {
			_, _ = p.themaBauen(t.ID)
		}
	}
	for _, m := range p.mischungen() {
		if b, err := packBauen(m.Haupt, m.Wahl, "§d§l"+strings.ReplaceAll(m.Name, "§", "")+"\n§7Selbst gemischt"); err == nil {
			_ = schreiben(filepath.Join(p.packs(), m.Datei), b)
		}
	}
}

/* Skins aus dem Baukasten */

const eigenerSkin = "Mein "

type SkinDatei struct {
	Datei  string          `json:"datei"`
	Eigen  bool            `json:"eigen"`
	Rezept json.RawMessage `json:"rezept,omitempty"`
}

func (p Pfade) skinRezepte() map[string]json.RawMessage {
	r := map[string]json.RawMessage{}
	if b, err := os.ReadFile(filepath.Join(p.Basis, "skins.json")); err == nil {
		_ = json.Unmarshal(b, &r)
	}
	return r
}

func (p Pfade) skinListe() []SkinDatei {
	r, z := []SkinDatei{}, p.skinRezepte()
	l, _ := os.ReadDir(p.skins())
	for _, x := range l {
		if n := x.Name(); strings.HasSuffix(n, ".png") && !strings.Contains(n, "Cape") {
			r = append(r, SkinDatei{n, strings.HasPrefix(n, eigenerSkin), z[n]})
		}
	}
	return r
}

// skinRein nimmt nur echte Skin-Bilder und schreibt sie neu, damit nichts anderes in der Datei steckt.
func (p Pfade) skinRein(name, bild string, rezept json.RawMessage) (string, error) {
	name = strings.TrimSpace(name)
	if _, err := sicherName(name); err != nil || len([]rune(name)) > 30 {
		return "", errors.New("Gib deinem Skin einen Namen mit höchstens 30 Buchstaben, ohne Sonderzeichen.")
	}
	b, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(bild, "data:image/png;base64,"))
	if err != nil {
		return "", errors.New("Das Bild ist kaputt.")
	}
	c, err := png.DecodeConfig(bytes.NewReader(b))
	if err != nil || c.Width != 64 || c.Height != 64 {
		return "", errors.New("Ein Skin muss ein PNG mit 64 × 64 Pixeln sein.")
	}
	i, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return "", errors.New("Das Bild ist kaputt.")
	}
	var w bytes.Buffer
	if err := png.Encode(&w, i); err != nil {
		return "", err
	}
	n := eigenerSkin + name + ".png"
	if err := schreiben(filepath.Join(p.skins(), n), w.Bytes()); err != nil {
		return "", err
	}
	z := p.skinRezepte()
	if len(rezept) > 0 && len(rezept) < 20000 && json.Valid(rezept) {
		z[n] = rezept
	} else {
		delete(z, n)
	}
	b, _ = json.Marshal(z)
	return n, schreiben(filepath.Join(p.Basis, "skins.json"), b)
}

func (p Pfade) skinWeg(n string) error {
	n, err := sicherName(n)
	if err != nil || !strings.HasPrefix(n, eigenerSkin) {
		return errors.New("Löschen geht nur bei Skins, die du selbst gemacht hast.")
	}
	return p.wegwerfen(filepath.Join(p.skins(), n))
}

/* Capes für die Sharpness-Mod */

func (p Pfade) umhangDatei() string { return filepath.Join(p.Spiel, "config", "sharpness", "cape.png") }

// umhangLicht ist die Leuchtkarte dazu: Was darin hell ist, leuchtet im Spiel.
func (p Pfade) umhangLicht() string {
	return filepath.Join(p.Spiel, "config", "sharpness", "cape_licht.png")
}

// umhangSetzen legt das Cape ab. "" ist das Sharpness-Cape aus der Mod, das nimmt jede Farbe an.
func (p Pfade) umhangSetzen(id, farbe string) error {
	if id == "" || id == "kristall" {
		for _, d := range []string{p.umhangDatei(), p.umhangLicht()} {
			if err := os.Remove(d); err != nil && !os.IsNotExist(err) {
				return offen(err)
			}
		}
		return nil
	}
	if _, err := sicherName(id); err != nil {
		return err
	}
	b, err := ui.ReadFile("ui/umhang/" + id + ".png")
	if err != nil {
		return errors.New("Dieses Cape gibt es nicht.")
	}
	licht, err := ui.ReadFile("ui/umhang/licht/" + id + ".png")
	if err != nil {
		return err
	}
	if f := farben[farbe]; capeFaerbt[id] && farbe != "violett" && f != [3]float64{} {
		if b, err = faerbePNG(b, f); err != nil {
			return err
		}
		if licht, err = faerbePNG(licht, f); err != nil {
			return err
		}
	}
	if err := schreiben(p.umhangLicht(), licht); err != nil {
		return offen(err)
	}
	return offen(schreiben(p.umhangDatei(), b))
}

/* Bilder und Sprüche aus den Packs für die Oberfläche */

var texturName = regexp.MustCompile(`^[a-z0-9_]+(/[a-z0-9_]+)+$`)

func themaDaten(thema, n string) []byte {
	for _, q := range []string{"daten/themen/" + thema + ".zip", "daten/basis.zip"} {
		if _, ok := themaVon(thema); !ok || thema == "sharpness" && !strings.Contains(q, "basis") {
			continue
		}
		m, err := zipMerken(q)
		if err != nil || m[n] == nil {
			continue
		}
		r, err := m[n].Open()
		if err != nil {
			return nil
		}
		defer r.Close()
		b, err := io.ReadAll(io.LimitReader(r, 8<<20))
		if err != nil {
			return nil
		}
		return b
	}
	return nil
}

var zipMerker sync.Map

func zipMerken(n string) (map[string]*zip.File, error) {
	if m, ok := zipMerker.Load(n); ok {
		return m.(map[string]*zip.File), nil
	}
	m, err := offenesZip(n)
	if err == nil {
		zipMerker.Store(n, m)
	}
	return m, err
}

func textur(thema, n string) []byte {
	if !texturName.MatchString(n) {
		return nil
	}
	return themaDaten(thema, "assets/minecraft/textures/"+n+".png")
}

func sprueche(thema string) []string {
	r := []string{}
	for _, z := range strings.Split(string(themaDaten(thema, "assets/minecraft/texts/splashes.txt")), "\n") {
		if z = strings.TrimSpace(z); z != "" && !strings.Contains(z, "§") && len([]rune(z)) < 40 {
			r = append(r, z)
		}
	}
	return r
}
