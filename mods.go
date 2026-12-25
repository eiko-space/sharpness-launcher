package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
)

type Mod struct {
	Datei   string `json:"datei"`
	ID      string `json:"id"`
	Name    string `json:"name"`
	Version string `json:"version"`
	Text    string `json:"text"`
	Bild    string `json:"bild"`
	An      bool   `json:"an"`
	Projekt string `json:"projekt"`
	Slug    string `json:"slug"`
	Eigen   bool   `json:"eigen"`
	Fehler  string `json:"fehler,omitempty"`
}

func ausZip(z *zip.Reader, n string, grenze int64) []byte {
	f, err := z.Open(strings.TrimPrefix(path.Clean("/"+n), "/"))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, grenze+1))
	if err != nil || int64(len(b)) > grenze {
		return nil
	}
	return b
}

func pngURL(b []byte) string {
	if !bytes.HasPrefix(b, []byte("\x89PNG")) {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}

func modInfo(z *zip.Reader) (m Mod, err error) {
	b := ausZip(z, "fabric.mod.json", 1<<20)
	if b == nil {
		return m, errors.New("Das ist keine Fabric-Mod.")
	}
	for i, c := range b { // manche Mods haben echte Zeilenumbrüche in Texten
		if c < 32 {
			b[i] = ' '
		}
	}
	var d struct {
		ID, Name, Version, Description string
		Icon                           json.RawMessage
	}
	if json.Unmarshal(b, &d) != nil || d.ID == "" {
		return m, errors.New("Die Infos in der Mod sind kaputt.")
	}
	if d.ID == "essential-container" { // die Datei von Modrinth ist nur die Hülle
		d.ID, d.Name, d.Description = "essential", "Essential", "Freunde in deine Welt einladen, ganz ohne Server"
	}
	m = Mod{ID: d.ID, Name: d.Name, Version: d.Version, Text: d.Description}
	if m.Name == "" {
		m.Name = d.ID
	}
	var icon string
	if json.Unmarshal(d.Icon, &icon) != nil {
		var l map[string]string
		_ = json.Unmarshal(d.Icon, &l)
		for _, x := range l {
			icon = x
		}
	}
	if icon != "" {
		m.Bild = pngURL(ausZip(z, icon, 400<<10))
	}
	return m, nil
}

// Welche Datei von welchem Modrinth-Projekt kommt.
type Quelle struct{ Projekt, Version, Slug string }
type Herkunft map[string]Quelle

func (p Pfade) herkunft() Herkunft {
	h := Herkunft{}
	if b, err := os.ReadFile(filepath.Join(p.Basis, "herkunft.json")); err == nil {
		_ = json.Unmarshal(b, &h)
	}
	if h == nil {
		h = Herkunft{}
	}
	return h
}

func (p Pfade) herkunftSichern(h Herkunft) error {
	b, _ := json.MarshalIndent(h, "", " ")
	return schreiben(filepath.Join(p.Basis, "herkunft.json"), b)
}

type gemerkt struct {
	m   Mod
	err error
}

var modSpeicher sync.Map

// modGemerkt öffnet jede JAR nur einmal, solange sie sich nicht ändert.
func modGemerkt(f string, x os.DirEntry) (Mod, error) {
	i, err := x.Info()
	if err != nil {
		return Mod{}, err
	}
	k := fmt.Sprint(i.Size(), i.ModTime().UnixNano(), f)
	if g, ok := modSpeicher.Load(k); ok {
		return g.(gemerkt).m, g.(gemerkt).err
	}
	var m Mod
	z, err := zip.OpenReader(f)
	if err == nil {
		m, err = modInfo(&z.Reader)
		z.Close()
	}
	modSpeicher.Store(k, gemerkt{m, err})
	return m, err
}

func (p Pfade) modListe() []Mod {
	r, h := []Mod{}, p.herkunft()
	l, _ := os.ReadDir(p.mods())
	for _, x := range l {
		n := x.Name()
		rein := strings.TrimSuffix(n, ".disabled")
		if x.IsDir() || !strings.HasSuffix(rein, ".jar") || strings.HasPrefix(n, ".") {
			continue
		}
		m, err := modGemerkt(filepath.Join(p.mods(), n), x)
		if err != nil {
			m.Name, m.Fehler = rein, "Diese Datei ist keine Fabric-Mod oder kaputt."
		}
		m.Datei, m.An, m.Projekt, m.Slug, m.Eigen = rein, n == rein, h[rein].Projekt, h[rein].Slug, m.ID == "sharpness"
		r = append(r, m)
	}
	sort.Slice(r, func(i, j int) bool {
		if r[i].Eigen != r[j].Eigen {
			return r[i].Eigen
		}
		return strings.ToLower(r[i].Name) < strings.ToLower(r[j].Name)
	})
	return r
}

func (p Pfade) modPfad(n string) (string, bool, error) {
	n, err := sicherName(n)
	if err != nil || !strings.HasSuffix(n, ".jar") {
		return "", false, errName
	}
	f := filepath.Join(p.mods(), n)
	if datei(f) {
		return f, true, nil
	}
	if datei(f + ".disabled") {
		return f + ".disabled", false, nil
	}
	return "", false, errors.New("Die Mod ist nicht mehr da.")
}

func (p Pfade) modSchalten(n string, an bool) error {
	f, ist, err := p.modPfad(n)
	if err != nil || ist == an {
		return err
	}
	ziel := filepath.Join(p.mods(), n)
	if !an {
		ziel += ".disabled"
	}
	return offen(os.Rename(f, ziel))
}

func (p Pfade) modWeg(n string) error {
	f, _, err := p.modPfad(n)
	if err != nil {
		return err
	}
	if err = p.wegwerfen(f); err != nil {
		return err
	}
	h := p.herkunft()
	delete(h, n)
	return p.herkunftSichern(h)
}

// modRein legt eine Mod ab und räumt die alte Version derselben Mod weg, sonst startet Fabric nicht.
func (p Pfade) modRein(name string, b []byte) (Mod, error) {
	n, err := sicherName(name)
	if err != nil {
		return Mod{}, err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || !strings.HasSuffix(n, ".jar") {
		return Mod{}, errors.New("Das ist keine Mod. Mods enden mit .jar. Texture Packs kommen auf die Seite Packs.")
	}
	m, err := modInfo(z)
	if err != nil {
		return m, err
	}
	an := true
	for _, a := range p.modListe() {
		if a.ID == m.ID && m.ID != "" || a.Datei == n {
			an = an && a.An
			if err := p.modWeg(a.Datei); err != nil {
				return m, err
			}
		}
	}
	ziel := filepath.Join(p.mods(), n)
	if !an {
		ziel += ".disabled"
	}
	m.Datei, m.An = n, an
	return m, schreiben(ziel, b)
}

type MRVersion struct {
	ID            string `json:"id"`
	ProjectID     string `json:"project_id"`
	VersionNumber string `json:"version_number"`
	VersionType   string `json:"version_type"`
	Files         []struct {
		URL, Filename string
		Primary       bool
		Hashes        struct{ SHA512 string }
	}
	Dependencies []struct {
		ProjectID      string `json:"project_id"`
		VersionID      string `json:"version_id"`
		DependencyType string `json:"dependency_type"`
	}
}

func mrVersion(ctx context.Context, projekt, lader string) (v MRVersion, err error) {
	var l []MRVersion
	q := url.Values{"game_versions": {`["` + mcVersion + `"]`}}
	if lader != "" {
		q.Set("loaders", `["`+lader+`"]`)
	}
	if err = holeJSON(ctx, modrinthAPI+"/v2/project/"+url.PathEscape(projekt)+"/version?"+q.Encode(), &l); err != nil {
		return
	}
	for _, art := range []string{"release", "beta", "alpha"} {
		for _, x := range l {
			if x.VersionType == art && len(x.Files) > 0 {
				return x, nil
			}
		}
	}
	return v, errNichtDa
}

func (v MRVersion) haupt() (u, name, sha string) {
	f := v.Files[0]
	for _, x := range v.Files {
		if x.Primary {
			f = x
			break
		}
	}
	return f.URL, f.Filename, f.Hashes.SHA512
}

type gefunden struct {
	v    MRVersion
	slug string
}

// aufloesen sucht eine Mod samt allem, was sie braucht. Hier wird noch nichts geladen oder eingebaut.
func aufloesen(ctx context.Context, projekt string, gesehen map[string]bool, l *[]gefunden) error {
	if gesehen[projekt] {
		return nil
	}
	gesehen[projekt] = true
	v, err := mrVersion(ctx, projekt, "fabric")
	if err != nil {
		return err
	}
	if projekt != v.ProjectID && gesehen[v.ProjectID] {
		return nil
	}
	gesehen[v.ProjectID] = true
	f := gefunden{v: v}
	if projekt != v.ProjectID {
		f.slug = projekt
	}
	*l = append(*l, f)
	for _, d := range v.Dependencies {
		if d.DependencyType != "required" {
			continue
		}
		id := d.ProjectID
		if id == "" && d.VersionID != "" {
			var x MRVersion
			if err := holeJSON(ctx, modrinthAPI+"/v2/version/"+url.PathEscape(d.VersionID), &x); err != nil {
				return err
			}
			id = x.ProjectID
		}
		if id == "" {
			continue
		}
		if err := aufloesen(ctx, id, gesehen, l); err != nil {
			if errors.Is(err, errNichtDa) {
				return errors.New("Eine Mod, die dafür nötig ist, gibt es noch nicht für " + mcVersion + ".")
			}
			return err
		}
	}
	return nil
}

// modLaden baut eine Mod nur ein, wenn alles Nötige da ist. Sonst bleibt alles, wie es war.
func (p Pfade) modLaden(ctx context.Context, projekt string) error {
	var l []gefunden
	if err := aufloesen(ctx, projekt, map[string]bool{}, &l); err != nil {
		return err
	}
	h, roh := p.herkunft(), map[string][]byte{}
	for i, f := range l {
		for n, q := range h {
			if q.Projekt != f.v.ProjectID {
				continue
			}
			if f.slug == "" {
				l[i].slug = q.Slug
			} else {
				h[n] = Quelle{q.Projekt, q.Version, f.slug}
			}
			if _, _, err := p.modPfad(n); err == nil && q.Version == f.v.ID {
				roh[f.v.ProjectID] = []byte{} // schon da
			}
		}
		if roh[f.v.ProjectID] != nil {
			continue
		}
		u, _, sha := f.v.haupt()
		b, err := holeMod(ctx, u, sha)
		if err != nil {
			return err
		}
		roh[f.v.ProjectID] = b
	}
	if err := p.herkunftSichern(h); err != nil {
		return err
	}
	for i := len(l) - 1; i >= 0; i-- { // Nötiges zuerst
		f := l[i]
		if len(roh[f.v.ProjectID]) == 0 {
			continue
		}
		_, name, _ := f.v.haupt()
		m, err := p.modRein(name, roh[f.v.ProjectID])
		if err != nil {
			return err
		}
		h := p.herkunft()
		h[m.Datei] = Quelle{f.v.ProjectID, f.v.ID, f.slug}
		if err := p.herkunftSichern(h); err != nil {
			return err
		}
	}
	return nil
}

type Treffer struct {
	ID        string   `json:"project_id"`
	Slug      string   `json:"slug"`
	Name      string   `json:"title"`
	Text      string   `json:"description"`
	Bild      string   `json:"icon_url"`
	Von       string   `json:"author"`
	Downloads int      `json:"downloads"`
	Arten     []string `json:"categories"`
}

var kategorien = map[string]bool{"optimization": true, "utility": true, "equipment": true, "adventure": true, "decoration": true, "social": true, "library": true, "combat": true, "realistic": true, "simplistic": true, "themed": true, "vanilla-like": true, "tweaks": true, "16x": true, "32x": true, "64x": true, "low": true, "medium": true, "high": true, "potato": true, "fantasy": true, "cartoon": true}

func suche(ctx context.Context, q, art, kat, sort string, ab int) ([]Treffer, int, error) {
	f := `[["project_type:` + art + `"],["versions:` + mcVersion + `"]`
	if art == "shader" {
		f += `,["categories:iris"]`
	}
	if art == "mod" {
		f += `,["categories:fabric"],["client_side:required","client_side:optional"]`
	}
	if kategorien[kat] {
		f += `,["categories:` + kat + `"]`
	}
	v := url.Values{"query": {q}, "limit": {"20"}, "offset": {itoa(ab)}, "facets": {f + "]"}}
	switch {
	case sort == "neu":
		v.Set("index", "updated")
	case sort == "beliebt" || q == "":
		v.Set("index", "downloads")
	}
	var r struct {
		Hits  []Treffer
		Total int `json:"total_hits"`
	}
	err := holeJSON(ctx, modrinthAPI+"/v2/search?"+v.Encode(), &r)
	if r.Hits == nil {
		r.Hits = []Treffer{}
	}
	return r.Hits, r.Total, err
}

// symbole holt die Bilder der empfohlenen Mods in einer einzigen Anfrage.
func symbole(ctx context.Context) map[string]string {
	ids := []string{}
	for _, e := range empfohlen {
		ids = append(ids, e.Slug)
	}
	b, _ := json.Marshal(ids)
	var l []struct {
		Slug string
		Icon string `json:"icon_url"`
	}
	r := map[string]string{}
	if holeJSON(ctx, "https://api.modrinth.com/v2/projects?ids="+url.QueryEscape(string(b)), &l) == nil {
		for _, x := range l {
			r[x.Slug] = x.Icon
		}
	}
	return r
}

var kennung = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)

type ModSeite struct {
	ID        string   `json:"id"`
	Name      string   `json:"title"`
	Text      string   `json:"description"`
	Bild      string   `json:"icon_url"`
	Downloads int      `json:"downloads"`
	Folgen    int      `json:"followers"`
	Stand     string   `json:"updated"`
	Arten     []string `json:"categories"`
	Galerie   []struct {
		URL   string `json:"url"`
		Titel string `json:"title"`
	} `json:"gallery"`
}

func modSeite(ctx context.Context, projekt string) (m ModSeite, err error) {
	if !kennung.MatchString(projekt) {
		return m, errName
	}
	err = holeJSON(ctx, "https://api.modrinth.com/v2/project/"+projekt, &m)
	return
}
