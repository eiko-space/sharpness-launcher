package main

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Startet Minecraft mit Fabric ohne den offiziellen Launcher. Alle Dateien kommen direkt von Mojang und
// Fabric, werden geprüft und liegen in <Basis>/minecraft. Der einzige Weg hinein ist direktSpielen, und das
// braucht ein angemeldetes Konto mit gekauftem Spiel.

// In Tests umgebogen.
var (
	mcVersionen = "https://piston-meta.mojang.com/mc/game/version_manifest_v2.json"
	mcJava      = "https://piston-meta.mojang.com/v1/products/java-runtime/2ec0cc96c44e5a76b9c8b7c39df7210883d12871/all.json"
	mcObjekte   = "https://resources.download.minecraft.net"
	mcHosts     = map[string]bool{
		"piston-meta.mojang.com": true, "piston-data.mojang.com": true, "libraries.minecraft.net": true,
		"resources.download.minecraft.net": true, "meta.fabricmc.net": true, "maven.fabricmc.net": true,
	}
	mcNetz = &http.Client{ // ohne feste Gesamtzeit: große Dateien dürfen dauern, nur Stillstand bricht ab
		Transport: func() http.RoundTripper {
			t := http.DefaultTransport.(*http.Transport).Clone()
			t.MaxIdleConnsPerHost, t.ResponseHeaderTimeout = ladeGleichzeitig, 30*time.Second
			return t
		}(),
		CheckRedirect: func(r *http.Request, weg []*http.Request) error {
			if len(weg) > 5 || !mcErlaubt(r.URL) {
				return errFremd
			}
			return nil
		},
	}
	ladePause      = time.Second      // vor dem nächsten Versuch
	ladeStillstand = 45 * time.Second // so lange darf ein Download stehen
)

const ladeGleichzeitig = 12

var (
	errFremd  = errors.New("Ein Download zeigt auf einen fremden Server, deshalb lade ich ihn nicht.")
	errKaputt = errors.New("Die Spieldaten aus dem Internet waren kaputt. Versuch es nochmal.")
	errVoll   = errors.New("Auf deiner Platte ist kein Platz mehr. Minecraft braucht rund 1 GB.")
	errServer = errors.New("Diese Server-Adresse geht nicht.")
	errWelt   = errors.New("Diese Welt gibt es nicht.")

	reSha1        = regexp.MustCompile(`^[0-9a-f]{40}$`)
	reMavenTeil   = regexp.MustCompile(`^[0-9A-Za-z_+-][0-9A-Za-z._+-]*$`)
	rePlatzhalter = regexp.MustCompile(`\$\{([0-9A-Za-z_]+)\}`)
	reServer      = regexp.MustCompile(`^([0-9A-Za-z_]([0-9A-Za-z._-]{0,252})|\[[0-9A-Fa-f:.]{2,45}\])(:[0-9]{1,5})?$`)
)

func (p Pfade) direktOrdner() string { return filepath.Join(p.Basis, "minecraft") }

func mcErlaubt(u *url.URL) bool { return u.Scheme == "https" && u.User == nil && mcHosts[u.Host] }

// ---- Aufbau der Versionsdateien ----

type mcDatei struct {
	ID, Path, Sha1, URL string
	Size                int64
}

type mcRegel struct {
	Action string
	OS     *struct {
		Name, Arch, Version string
		VersionRange        json.RawMessage
	}
	Features map[string]bool
}

type mcBib struct {
	Name, URL, Sha1 string
	Size            int64
	Rules           []mcRegel
	Downloads       struct{ Artifact *mcDatei }
}

// mcArg ist entweder nur ein Text oder ein Text bzw. eine Liste mit Regeln.
type mcArg struct {
	Regeln []mcRegel
	Werte  []string
}

func (a *mcArg) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		a.Werte = []string{s}
		return nil
	}
	var o struct {
		Rules []mcRegel
		Value json.RawMessage
	}
	if err := json.Unmarshal(b, &o); err != nil {
		return err
	}
	a.Regeln = o.Rules
	if json.Unmarshal(o.Value, &s) == nil {
		a.Werte = []string{s}
		return nil
	}
	return json.Unmarshal(o.Value, &a.Werte)
}

type mcInfo struct {
	ID, InheritsFrom, MainClass, Type string
	AssetIndex                        mcDatei
	Downloads                         struct{ Client mcDatei }
	JavaVersion                       struct{ Component string }
	Libraries                         []mcBib
	Logging                           struct {
		Client struct {
			Argument string
			File     mcDatei
		}
	}
	Arguments struct{ Game, JVM []mcArg }
}

// Umgebung, für die geladen und gestartet wird.
type mcWelt struct{ OS, Arch string }

func mcWeltHier() mcWelt { return mcWelt{runtime.GOOS, runtime.GOARCH} }

func (w mcWelt) osName() string {
	if w.OS == "darwin" {
		return "osx"
	}
	return w.OS
}

func (w mcWelt) arch() string {
	return map[string]string{"386": "x86", "amd64": "x86_64"}[w.Arch] + map[string]string{"arm64": "arm64"}[w.Arch]
}

func (w mcWelt) javaName() string {
	return map[string]string{"windows/amd64": "windows-x64", "windows/386": "windows-x86", "windows/arm64": "windows-arm64",
		"linux/amd64": "linux", "linux/386": "linux-i386", "darwin/amd64": "mac-os", "darwin/arm64": "mac-os-arm64"}[w.OS+"/"+w.Arch]
}

func (w mcWelt) javaDatei() string {
	switch w.OS {
	case "windows":
		return "bin/javaw.exe"
	case "darwin":
		return "jre.bundle/Contents/Home/bin/java"
	}
	return "bin/java"
}

// passt: ohne Regeln ja, sonst entscheidet die letzte Regel, die zutrifft.
// Regeln für bestimmte Windows-Versionen treffen nie zu (kommen nur bei Mojangs Standard-RAM vor, das wir nicht nutzen).
func (w mcWelt) passt(l []mcRegel, kann map[string]bool) bool {
	r := len(l) == 0
	for _, x := range l {
		trifft := true
		if o := x.OS; o != nil {
			trifft = (o.Name == "" || o.Name == w.osName()) && (o.Arch == "" || o.Arch == w.arch()) && o.Version == "" && len(o.VersionRange) == 0
		}
		for k, v := range x.Features {
			trifft = trifft && kann[k] == v
		}
		if trifft {
			r = x.Action == "allow"
		}
	}
	return r
}

// maven macht aus "gruppe:name:version[:zusatz][@endung]" den Weg und einen Schlüssel ohne Version.
func maven(n string) (weg, schluessel string, err error) {
	n, endung, ok := strings.Cut(n, "@")
	if !ok {
		endung = "jar"
	}
	t := strings.Split(n, ":")
	if len(t) < 3 || len(t) > 4 {
		return "", "", errKaputt
	}
	for _, x := range append(strings.Split(t[0], "."), append(t[1:], endung)...) {
		if !reMavenTeil.MatchString(x) {
			return "", "", errKaputt
		}
	}
	datei, schluessel := t[1]+"-"+t[2], t[0]+":"+t[1]
	if len(t) == 4 {
		datei += "-" + t[3]
		schluessel += ":" + t[3]
	}
	return path.Join(strings.ReplaceAll(t[0], ".", "/"), t[1], t[2], datei+"."+endung), schluessel, nil
}

// unter hängt einen Weg aus dem Internet an einen Ordner und lässt ihn dort nie heraus.
func unter(ordner, weg string) (string, error) {
	if weg == "" || weg == "." || strings.ContainsAny(weg, "\\:\x00") || !filepath.IsLocal(filepath.FromSlash(weg)) {
		return "", errKaputt
	}
	return filepath.Join(ordner, filepath.FromSlash(weg)), nil
}

// ---- Laden ----

type ladung struct {
	url, ziel, sha1 string
	groesse         int64
	start           bool // ausführbar
}

type mcLink struct{ ziel, auf string }

type mcPlan struct {
	fabric, vanilla mcInfo
	ladungen        []ladung
	links           []mcLink
	klassen         []string // Klassenpfad in der richtigen Reihenfolge
	java, log       string
}

// geprueft holt eine kleine Datei und prüft sie. Ist das Internet weg, reicht die Kopie vom letzten Mal.
func geprueft(ctx context.Context, d mcDatei, kopie string) ([]byte, error) {
	if d.Sha1 != "" {
		if !reSha1.MatchString(d.Sha1) {
			return nil, errKaputt
		}
		if b, err := os.ReadFile(kopie); err == nil && sha1Hex(b) == d.Sha1 {
			return b, nil
		}
	}
	u, err := url.Parse(d.URL)
	if err != nil || !mcErlaubt(u) {
		return nil, errFremd
	}
	b, err := hole(ctx, d.URL, 32<<20)
	if err != nil {
		if alt, e := os.ReadFile(kopie); e == nil && d.Sha1 == "" && json.Valid(alt) {
			return alt, nil
		}
		return nil, err
	}
	if d.Sha1 != "" && sha1Hex(b) != d.Sha1 || !json.Valid(b) {
		return nil, errKaputt
	}
	return b, schreibFehler(schreiben(kopie, b))
}

func sha1Hex(b []byte) string { h := sha1.Sum(b); return hex.EncodeToString(h[:]) }

func schreibFehler(err error) error {
	switch {
	case err == nil:
		return nil
	case platteVoll(err):
		return errVoll
	case errors.Is(err, fs.ErrPermission):
		return errors.New("Eine Spieldatei ist gerade in Benutzung oder gesperrt. Mach Minecraft zu und versuch es nochmal.")
	}
	return errors.New("Eine Spieldatei ließ sich nicht speichern. Versuch es nochmal.")
}

// fabricDirekt sorgt dafür, dass die Fabric-Version auch im eigenen Ordner liegt.
func (p Pfade) fabricDirekt(ctx context.Context, e *Einstellungen) (Pfade, error) {
	eigen := p
	eigen.Minecraft = p.direktOrdner()
	if e.Loader != "" && !reVersion.MatchString(e.Loader) {
		e.Loader = ""
	}
	if e.Loader != "" && !datei(eigen.versionsDatei(e.Loader)) {
		if b, err := os.ReadFile(p.versionsDatei(e.Loader)); err == nil && json.Valid(b) {
			if err := schreiben(eigen.versionsDatei(e.Loader), b); err != nil {
				return eigen, schreibFehler(err)
			}
		}
	}
	return eigen, eigen.fabric(ctx, e)
}

func (p Pfade) direktPlan(ctx context.Context, e *Einstellungen, w mcWelt) (*mcPlan, error) {
	wurzel, pl := p.direktOrdner(), &mcPlan{}
	if w.javaName() == "" {
		return nil, errors.New("Für dein System gibt es kein passendes Java von Mojang.")
	}
	dazu := func(l ladung) error {
		u, err := url.Parse(l.url)
		if err != nil || !mcErlaubt(u) {
			return errFremd
		}
		if !reSha1.MatchString(l.sha1) || l.groesse < 0 {
			return errKaputt
		}
		pl.ladungen = append(pl.ladungen, l)
		return nil
	}

	// Minecraft
	b, err := geprueft(ctx, mcDatei{URL: mcVersionen}, filepath.Join(wurzel, "versions", "manifest.json"))
	if err != nil {
		return nil, err
	}
	var liste struct {
		Versions []mcDatei
	}
	if json.Unmarshal(b, &liste) != nil {
		return nil, errKaputt
	}
	i := slices.IndexFunc(liste.Versions, func(v mcDatei) bool { return v.ID == mcVersion })
	if i < 0 || liste.Versions[i].Sha1 == "" {
		return nil, errors.New("Mojang bietet " + mcVersion + " gerade nicht an.")
	}
	ordner := filepath.Join(wurzel, "versions", mcVersion)
	if b, err = geprueft(ctx, liste.Versions[i], filepath.Join(ordner, mcVersion+".json")); err != nil {
		return nil, err
	}
	v := &pl.vanilla
	if json.Unmarshal(b, v) != nil || v.ID != mcVersion || !reVersion.MatchString(v.AssetIndex.ID) || v.AssetIndex.Sha1 == "" {
		return nil, errKaputt
	}
	client := filepath.Join(ordner, mcVersion+".jar")
	if err := dazu(ladung{v.Downloads.Client.URL, client, v.Downloads.Client.Sha1, v.Downloads.Client.Size, false}); err != nil {
		return nil, err
	}

	// Fabric
	eigen, err := p.fabricDirekt(ctx, e)
	if err != nil {
		return nil, err
	}
	fdatei := eigen.versionsDatei(e.Loader)
	if b, err = os.ReadFile(fdatei); err != nil {
		return nil, schreibFehler(err)
	}
	f := &pl.fabric
	if json.Unmarshal(b, f) != nil || f.ID != profilName(e.Loader) || f.InheritsFrom != mcVersion || f.MainClass == "" {
		os.Remove(fdatei) // beim nächsten Mal frisch holen
		return nil, errKaputt
	}

	// Bibliotheken: Fabric zuerst, doppelte nur einmal
	schon := map[string]bool{}
	for _, x := range append(slices.Clone(f.Libraries), v.Libraries...) {
		if !w.passt(x.Rules, nil) {
			continue
		}
		weg, schluessel, err := maven(x.Name)
		if err != nil {
			return nil, err
		}
		if schon[schluessel] {
			continue
		}
		schon[schluessel] = true
		d := mcDatei{Path: weg, Sha1: x.Sha1, Size: x.Size}
		if a := x.Downloads.Artifact; a != nil {
			d = *a
		} else if d.URL, err = url.JoinPath(x.URL, weg); err != nil || x.URL == "" {
			return nil, errKaputt
		}
		ziel, err := unter(filepath.Join(wurzel, "libraries"), d.Path)
		if err != nil {
			return nil, err
		}
		if d.Sha1 == "" {
			if d.Sha1, err = sha1Daneben(ctx, d.URL, ziel); err != nil {
				return nil, err
			}
		}
		if err := dazu(ladung{d.URL, ziel, d.Sha1, d.Size, false}); err != nil {
			return nil, err
		}
		pl.klassen = append(pl.klassen, ziel)
	}
	pl.klassen = append(pl.klassen, client)

	// Log-Einstellung
	if l := v.Logging.Client; l.Argument != "" {
		if pl.log, err = unter(filepath.Join(wurzel, "assets", "log_configs"), l.File.ID); err != nil {
			return nil, err
		}
		if err := dazu(ladung{l.File.URL, pl.log, l.File.Sha1, l.File.Size, false}); err != nil {
			return nil, err
		}
	}

	// Sounds, Sprachen, Texturen
	if b, err = geprueft(ctx, v.AssetIndex, filepath.Join(wurzel, "assets", "indexes", v.AssetIndex.ID+".json")); err != nil {
		return nil, err
	}
	var index struct {
		Objects map[string]struct {
			Hash string
			Size int64
		}
	}
	if json.Unmarshal(b, &index) != nil || len(index.Objects) == 0 {
		return nil, errKaputt
	}
	doppelt := map[string]bool{}
	for _, o := range index.Objects {
		if !reSha1.MatchString(o.Hash) {
			return nil, errKaputt
		}
		if doppelt[o.Hash] {
			continue
		}
		doppelt[o.Hash] = true
		if err := dazu(ladung{mcObjekte + "/" + o.Hash[:2] + "/" + o.Hash, filepath.Join(wurzel, "assets", "objects", o.Hash[:2], o.Hash), o.Hash, o.Size, false}); err != nil {
			return nil, err
		}
	}
	return pl, p.javaPlan(ctx, pl, w, dazu)
}

// javaPlan nimmt genau das Java, das Mojang für diese Version vorsieht.
func (p Pfade) javaPlan(ctx context.Context, pl *mcPlan, w mcWelt, dazu func(ladung) error) error {
	art := pl.vanilla.JavaVersion.Component
	if !reMavenTeil.MatchString(art) {
		return errKaputt
	}
	wurzel := filepath.Join(p.direktOrdner(), "runtime")
	b, err := geprueft(ctx, mcDatei{URL: mcJava}, filepath.Join(wurzel, "alle.json"))
	if err != nil {
		return err
	}
	var alle map[string]map[string][]struct{ Manifest mcDatei }
	if json.Unmarshal(b, &alle) != nil {
		return errKaputt
	}
	l := alle[w.javaName()][art]
	if len(l) == 0 || l[0].Manifest.Sha1 == "" {
		return errors.New("Für dein System gibt es kein passendes Java von Mojang.")
	}
	name := art + "-" + w.javaName()
	if b, err = geprueft(ctx, l[0].Manifest, filepath.Join(wurzel, name+".json")); err != nil {
		return err
	}
	var m struct {
		Files map[string]struct {
			Type, Target string
			Executable   bool
			Downloads    struct{ Raw mcDatei }
		}
	}
	if json.Unmarshal(b, &m) != nil {
		return errKaputt
	}
	heim := filepath.Join(wurzel, name)
	for weg, x := range m.Files {
		if x.Type == "directory" {
			continue // Ordner entstehen mit ihren Dateien
		}
		ziel, err := unter(heim, weg)
		if err != nil {
			return err
		}
		switch x.Type {
		case "file":
			if err := dazu(ladung{x.Downloads.Raw.URL, ziel, x.Downloads.Raw.Sha1, x.Downloads.Raw.Size, x.Executable}); err != nil {
				return err
			}
		case "link": // gibt es nur außerhalb von Windows
			if _, err := unter(heim, path.Join(path.Dir(weg), x.Target)); err != nil || path.IsAbs(x.Target) {
				return errKaputt
			}
			if w.OS != "windows" {
				pl.links = append(pl.links, mcLink{ziel, x.Target})
			}
		}
	}
	if _, ok := m.Files[w.javaDatei()]; !ok {
		return errKaputt
	}
	pl.java = filepath.Join(heim, filepath.FromSlash(w.javaDatei()))
	return nil
}

// sha1Daneben liest die Prüfsumme, die Maven-Server neben jede Datei legen, und merkt sie sich.
func sha1Daneben(ctx context.Context, u, ziel string) (string, error) {
	if b, err := os.ReadFile(ziel + ".sha1"); err == nil && reSha1.Match(b) {
		return string(b), nil
	}
	x, err := url.Parse(u)
	if err != nil || !mcErlaubt(x) {
		return "", errFremd
	}
	b, err := hole(ctx, u+".sha1", 1<<10)
	if err != nil {
		return "", err
	}
	s := strings.ToLower(string(bytes.TrimSpace(b)))
	if len(s) > 40 && s[40] == ' ' {
		s = s[:40]
	}
	if !reSha1.MatchString(s) {
		return "", errKaputt
	}
	return s, schreibFehler(schreiben(ziel+".sha1", []byte(s)))
}

// stimmt prüft Größe und Prüfsumme einer Datei, die schon da ist.
func (l ladung) stimmt() bool {
	s, err := os.Stat(l.ziel)
	if err != nil || !s.Mode().IsRegular() || l.groesse > 0 && s.Size() != l.groesse {
		return false
	}
	f, err := os.Open(l.ziel)
	if err != nil {
		return false
	}
	defer f.Close()
	h := sha1.New()
	_, err = io.Copy(h, f)
	return err == nil && hex.EncodeToString(h.Sum(nil)) == l.sha1
}

type zaehler func(int64)

func (l ladung) laden(ctx context.Context, z zaehler) (err error) {
	for i := range 3 {
		if i > 0 {
			select {
			case <-time.After(ladePause * time.Duration(i*i)):
			case <-ctx.Done():
				return errAbbruch(ctx)
			}
		}
		var n int64
		err = l.einmal(ctx, func(k int64) { n += k; z(k) })
		if err == nil || errors.Is(err, errVoll) || errors.Is(err, errFremd) || ctx.Err() != nil {
			break
		}
		z(-n)
	}
	if ctx.Err() != nil {
		return errAbbruch(ctx)
	}
	return err
}

func errAbbruch(ctx context.Context) error {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return errors.New("Der Download hat zu lange gedauert. Drück nochmal, dann geht es da weiter, wo es aufgehört hat.")
	}
	return errors.New("Der Download wurde abgebrochen.")
}

func (l ladung) einmal(ctx context.Context, z zaehler) error {
	ctx, zu := context.WithCancel(ctx)
	defer zu()
	steht := time.AfterFunc(ladeStillstand, zu)
	defer steht.Stop()
	r, err := http.NewRequestWithContext(ctx, "GET", l.url, nil)
	if err != nil {
		return errKaputt
	}
	r.Header.Set("User-Agent", "SharpnessLauncher/"+appVersion)
	r.Header.Set("Accept-Encoding", "identity")
	a, err := mcNetz.Do(r)
	if errors.Is(err, errFremd) {
		return errFremd
	}
	if err != nil {
		return fmt.Errorf("Keine Verbindung zu %s. Check dein Internet.", r.URL.Hostname())
	}
	defer a.Body.Close()
	if a.StatusCode != 200 {
		return fmt.Errorf("%s antwortet gerade nicht richtig (Fehler %d). Versuch es gleich nochmal.", r.URL.Hostname(), a.StatusCode)
	}
	if err := os.MkdirAll(filepath.Dir(l.ziel), 0o755); err != nil {
		return schreibFehler(err)
	}
	teil := l.ziel + ".teil"
	f, err := os.OpenFile(teil, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return schreibFehler(err)
	}
	weg := func(e error) error { f.Close(); os.Remove(teil); return e }
	grenze := l.groesse
	if grenze == 0 {
		grenze = 100 << 20
	}
	h, n, puffer := sha1.New(), int64(0), make([]byte, 64<<10)
	for {
		k, err := a.Body.Read(puffer)
		if k > 0 {
			steht.Reset(ladeStillstand)
			if n += int64(k); n > grenze {
				return weg(errKaputt)
			}
			h.Write(puffer[:k])
			if _, e := f.Write(puffer[:k]); e != nil {
				return weg(schreibFehler(e))
			}
			z(int64(k))
		}
		if err == io.EOF {
			break
		}
		if err != nil {
			return weg(fmt.Errorf("Der Download von %s ist abgebrochen. Versuch es nochmal.", r.URL.Hostname()))
		}
	}
	if hex.EncodeToString(h.Sum(nil)) != l.sha1 {
		return weg(errKaputt)
	}
	if err := f.Close(); err != nil {
		return weg(schreibFehler(err))
	}
	if err := os.Rename(teil, l.ziel); err != nil {
		return weg(schreibFehler(err))
	}
	return nil
}

// alles lädt, was fehlt. Was schon da ist und stimmt, bleibt. "sag" bekommt MB und kommt nie doppelt gleichzeitig.
func (pl *mcPlan) alles(ctx context.Context, sag func(string, int, int)) error {
	ctx, stopp := context.WithCancelCause(ctx)
	defer stopp(nil)
	var gesamt, fertig, geladen int64
	for _, l := range pl.ladungen {
		gesamt += l.groesse
	}
	var mu sync.Mutex
	var zuletzt time.Time
	melde := func(da, neu int64) {
		mu.Lock()
		defer mu.Unlock()
		fertig, geladen = fertig+da+neu, geladen+neu
		if time.Since(zuletzt) < 150*time.Millisecond {
			return
		}
		zuletzt = time.Now()
		text := "Spieldateien werden geprüft"
		if geladen > 0 {
			text = "Minecraft wird geladen"
		}
		sag(text, int(max(0, min(fertig, gesamt))>>20), int(gesamt>>20)+1)
	}
	arbeit := make(chan ladung)
	var wg sync.WaitGroup
	for range ladeGleichzeitig {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for l := range arbeit {
				if l.stimmt() {
					melde(l.groesse, 0)
				} else if err := l.laden(ctx, func(k int64) { melde(0, k) }); err != nil {
					stopp(err) // der erste Fehler zählt
					return
				}
				if l.start && runtime.GOOS != "windows" {
					if err := os.Chmod(l.ziel, 0o755); err != nil {
						stopp(schreibFehler(err))
						return
					}
				}
			}
		}()
	}
	func() {
		defer close(arbeit)
		for _, l := range pl.ladungen {
			select {
			case arbeit <- l:
			case <-ctx.Done():
				return
			}
		}
	}()
	wg.Wait()
	if ctx.Err() != nil {
		if e := context.Cause(ctx); !errors.Is(e, context.Canceled) && !errors.Is(e, context.DeadlineExceeded) {
			return e
		}
		return errAbbruch(ctx)
	}
	for _, l := range pl.links {
		if auf, err := os.Readlink(l.ziel); err == nil && auf == l.auf {
			continue
		}
		os.Remove(l.ziel)
		if err := os.MkdirAll(filepath.Dir(l.ziel), 0o755); err != nil {
			return schreibFehler(err)
		}
		if err := os.Symlink(l.auf, l.ziel); err != nil {
			return schreibFehler(err)
		}
	}
	return nil
}

func (p Pfade) direktMarke() string { return filepath.Join(p.direktOrdner(), "fertig.txt") }

// direktDa sagt ohne Internet, wie viele Bytes schon da sind und ob einmal alles komplett war.
func (p Pfade) direktDa(e Einstellungen) (bytes int64, fertig bool) {
	filepath.WalkDir(p.direktOrdner(), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			if i, err := d.Info(); err == nil {
				bytes += i.Size()
			}
		}
		return nil
	})
	b, err := os.ReadFile(p.direktMarke())
	return bytes, err == nil && e.Loader != "" && string(b) == profilName(e.Loader)
}

// direktLaden holt und prüft alles für den Start. Geht auch ohne Anmeldung, zum Beispiel schon beim Einrichten.
func (p Pfade) direktLaden(ctx context.Context, e *Einstellungen, sag func(text string, teil, von int)) (*mcPlan, error) {
	if sag == nil {
		sag = func(string, int, int) {}
	}
	sag("Versionen werden geholt", 0, 1)
	pl, err := p.direktPlan(ctx, e, mcWeltHier())
	if err != nil {
		if ctx.Err() != nil {
			err = errAbbruch(ctx)
		}
		return nil, err
	}
	if err := pl.alles(ctx, sag); err != nil {
		return nil, err
	}
	return pl, schreibFehler(schreiben(p.direktMarke(), []byte(pl.fabric.ID)))
}

// ---- Starten ----

// Schnellstart springt direkt auf einen Server oder in eine Welt. Leer heißt Hauptmenü.
type Schnellstart struct{ Server, Welt string }

func (s Schnellstart) pruefen(p Pfade) error {
	if s.Server != "" {
		m := reServer.FindStringSubmatch(s.Server)
		if m == nil || s.Welt != "" {
			return errServer
		}
		if m[3] != "" {
			if n, _ := strconv.Atoi(m[3][1:]); n < 1 || n > 65535 {
				return errServer
			}
		}
	}
	if s.Welt != "" {
		if _, err := sicherName(s.Welt); err != nil || strings.HasPrefix(s.Welt, "-") || !ordner(filepath.Join(p.Spiel, "saves", s.Welt)) {
			return errWelt
		}
	}
	return nil
}

// argumente baut die ganze Befehlszeile hinter java. Sie enthält den Zugang: nie loggen.
func (pl *mcPlan) argumente(p Pfade, w mcWelt, e Einstellungen, k Konto, zugang string, s Schnellstart) []string {
	wurzel := p.direktOrdner()
	trenner := ":"
	if w.OS == "windows" {
		trenner = ";"
	}
	art := pl.fabric.Type
	if art == "" {
		art = pl.vanilla.Type
	}
	werte := map[string]string{
		"auth_player_name": k.Name, "auth_uuid": k.UUID, "auth_access_token": zugang, "auth_xuid": xuid(zugang), "clientid": "",
		"auth_session": "token:" + zugang + ":" + k.UUID, "user_type": "msa", "user_properties": "{}",
		"version_name": pl.fabric.ID, "version_type": art, "game_directory": p.Spiel,
		"assets_root": filepath.Join(wurzel, "assets"), "assets_index_name": pl.vanilla.AssetIndex.ID,
		"natives_directory": filepath.Join(wurzel, "natives"), "library_directory": filepath.Join(wurzel, "libraries"),
		"classpath": strings.Join(pl.klassen, trenner), "classpath_separator": trenner,
		"launcher_name": "SharpnessLauncher", "launcher_version": appVersion, "path": pl.log,
		"quickPlayMultiplayer": s.Server, "quickPlaySingleplayer": s.Welt,
	}
	kann := map[string]bool{"is_quick_play_multiplayer": s.Server != "", "is_quick_play_singleplayer": s.Welt != ""}
	fuellen := func(x string) string { // nur ein Durchgang: Werte werden nicht nochmal ersetzt
		return rePlatzhalter.ReplaceAllStringFunc(x, func(m string) string { return werte[m[2:len(m)-1]] })
	}
	var r []string
	dazu := func(l []mcArg) {
		for _, a := range l {
			if w.passt(a.Regeln, kann) {
				for _, x := range a.Werte {
					r = append(r, fuellen(x))
				}
			}
		}
	}
	r = append(r, strings.Fields(javaArgs(e))...)
	dazu(pl.vanilla.Arguments.JVM)
	dazu(pl.fabric.Arguments.JVM)
	if pl.log != "" {
		r = append(r, fuellen(pl.vanilla.Logging.Client.Argument))
	}
	r = append(r, pl.fabric.MainClass)
	dazu(pl.vanilla.Arguments.Game)
	dazu(pl.fabric.Arguments.Game)
	return r
}

// xuid steht im Zugang selbst (ein JWT). Fehlt sie, bleibt das Feld leer.
func xuid(zugang string) string {
	t := strings.Split(zugang, ".")
	if len(t) != 3 {
		return ""
	}
	b, _ := base64.RawURLEncoding.DecodeString(t[1])
	var x struct{ Xuid string }
	_ = json.Unmarshal(b, &x)
	if len(x.Xuid) > 20 || strings.Trim(x.Xuid, "0123456789") != "" {
		return ""
	}
	return x.Xuid
}

// Spiellauf ist ein laufendes Spiel. Cmd nur zum Beenden benutzen (Cmd.Process.Kill), nie Cmd.String() loggen.
type Spiellauf struct {
	Cmd    *exec.Cmd
	Beginn time.Time
	Ende   chan struct{} // geht zu, wenn das Spiel aus ist
	code   int
	dauer  time.Duration
}

// Warten wartet auf das Ende. Code 0 heißt normal beendet, alles andere ist ein Absturz oder Abbruch.
func (s *Spiellauf) Warten() (code int, dauer time.Duration) { <-s.Ende; return s.code, s.dauer }

// direktSpielen meldet an, lädt was fehlt und startet. ctx bricht nur bis zum Start ab, danach nicht mehr.
func (p Pfade) direktSpielen(ctx context.Context, clientID string, e *Einstellungen, s Schnellstart, sag func(text string, teil, von int)) (*Spiellauf, error) {
	if err := s.pruefen(p); err != nil {
		return nil, err
	}
	if sag != nil {
		sag("Du wirst angemeldet", 0, 1)
	}
	if _, _, err := p.kontoLaden(ctx, clientID); err != nil {
		return nil, err
	}
	pl, err := p.direktLaden(ctx, e, sag)
	if err != nil {
		return nil, err
	}
	// Nach einem langen Download nochmal: aus dem Speicher, oder neu, falls abgelaufen oder abgemeldet.
	k, zugang, err := p.kontoLaden(ctx, clientID)
	if err != nil {
		return nil, err
	}
	if sag != nil {
		sag("Minecraft startet", 1, 1)
	}
	return p.starten(pl, *e, k, zugang, s)
}

func (p Pfade) starten(pl *mcPlan, e Einstellungen, k Konto, zugang string, s Schnellstart) (*Spiellauf, error) {
	if !k.gueltig() || zugang == "" {
		return nil, errNichtAngemeldt
	}
	if err := s.pruefen(p); err != nil {
		return nil, err
	}
	natives := filepath.Join(p.direktOrdner(), "natives")
	for _, o := range []string{filepath.Join(p.Spiel, "logs"), filepath.Join(natives, "java"), filepath.Join(natives, "jna"), filepath.Join(natives, "lwjgl"), filepath.Join(natives, "netty")} {
		if err := os.MkdirAll(o, 0o755); err != nil {
			return nil, schreibFehler(err)
		}
	}
	f, err := os.OpenFile(filepath.Join(p.Spiel, "logs", "start.log"), os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, schreibFehler(err)
	}
	log := &ohneZugang{ziel: f, geheim: []byte(zugang)}
	c := exec.Command(pl.java, pl.argumente(p, mcWeltHier(), e, k, zugang, s)...)
	c.Dir, c.Stdout, c.Stderr, c.WaitDelay = p.Spiel, log, log, 5*time.Second
	for _, v := range os.Environ() { // fremde Java-Schalter vom PC sollen das Spiel nicht stören
		n, _, _ := strings.Cut(strings.ToUpper(v), "=")
		if !slices.Contains([]string{"_JAVA_OPTIONS", "JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "CLASSPATH"}, n) {
			c.Env = append(c.Env, v)
		}
	}
	losgeloest(c)
	l := &Spiellauf{Cmd: c, Beginn: time.Now(), Ende: make(chan struct{})}
	if err := c.Start(); err != nil {
		f.Close()
		return nil, errors.New("Java ließ sich nicht starten. Blockiert dein Virenschutz den Launcher?")
	}
	go func() {
		c.Wait()
		log.zu()
		l.code, l.dauer = c.ProcessState.ExitCode(), time.Since(l.Beginn)
		close(l.Ende)
	}()
	return l, nil
}

// ohneZugang schreibt die Ausgabe vom Spiel ins Log und macht den Zugang unkenntlich.
// Meldet nie einen Fehler: sonst liest keiner mehr mit und das Spiel bleibt hängen.
type ohneZugang struct {
	ziel   io.WriteCloser
	geheim []byte
	rest   []byte // könnte der Anfang vom Zugang sein
}

func (o *ohneZugang) Write(b []byte) (int, error) {
	n := len(b)
	b = bytes.ReplaceAll(append(o.rest, b...), o.geheim, []byte("<geheim>"))
	k := min(len(b), len(o.geheim)-1)
	for k > 0 && !bytes.HasPrefix(o.geheim, b[len(b)-k:]) {
		k--
	}
	o.ziel.Write(b[:len(b)-k])
	o.rest = slices.Clone(b[len(b)-k:])
	return n, nil
}

func (o *ohneZugang) zu() {
	if len(o.rest) > 8 { // ein halber Zugang bleibt draußen
		o.rest = []byte("<geheim>")
	}
	o.ziel.Write(o.rest)
	o.ziel.Close()
}
