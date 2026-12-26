package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

//go:embed ui
var ui embed.FS

// Empfohlene Mods. Gibt es eine noch nicht für 26.4.1, wird sie einfach ausgelassen.
type Empfehlung struct {
	Slug  string `json:"slug"`
	Name  string `json:"name"`
	Wozu  string `json:"wozu"`
	Basis bool   `json:"basis"`
}

var empfohlen = []Empfehlung{
	{"fabric-api", "Fabric API", "Brauchen viele andere Mods", true},
	{"sodium", "Sodium", "Deutlich mehr FPS", true},
	{"lithium", "Lithium", "Weniger Rechenarbeit, weniger Ruckler", true},
	{"ferrite-core", "FerriteCore", "Spart Arbeitsspeicher", true},
	{"immediatelyfast", "ImmediatelyFast", "Schnelleres HUD und Text", true},
	{"entityculling", "Entity Culling", "Rechnet nicht, was du nicht siehst", true},
	{"modmenu", "Mod Menu", "Mod-Liste direkt im Spiel", true},
	{"essential", "Essential", "Freunde in deine Welt einladen, ganz ohne Server. Fragt im Spiel einmal nach Alter und Regeln", false},
	{"ok-zoomer", "Ok Zoomer", "Zoom auf Taste C", false},
	{"iris", "Iris", "Shader", false},
	{"dynamic-fps", "Dynamic FPS", "Spart Strom, wenn du raustabbst", false},
	{"sodium-extra", "Sodium Extra", "Mehr Grafik-Schalter", false},
	{"appleskin", "AppleSkin", "Zeigt Sättigung am Essen", false},
	{"totemcounter", "Totem Counter", "Zählt, wie viele Totems jemand schon verbraucht hat", false},
	{"ukus-armor-hud", "Uku's Armor HUD", "Zeigt deine Rüstung und wie lange sie noch hält", false},
	{"mouse-tweaks", "Mouse Tweaks", "Schneller Items verschieben", false},
	{"simple-voice-chat", "Simple Voice Chat", "Reden mit Leuten in der Nähe. Nur mit angeschlossenem Mikrofon einbauen, sonst kann das Spiel abstürzen", false},
}

type Arbeit struct {
	Laeuft  bool     `json:"laeuft"`
	Was     string   `json:"was"`
	Schritt string   `json:"schritt"`
	Teil    int      `json:"teil"`
	Von     int      `json:"von"`
	Fehler  string   `json:"fehler"`
	Hinweis []string `json:"hinweis"`
	Nr      int      `json:"nr"`
	Spiel   bool     `json:"spiel"`
	Absturz bool     `json:"absturz"`
	Update  string   `json:"update"` // neue Version ist drin, gilt ab dem nächsten Start
}

type App struct {
	p      Pfade
	token  string
	host   string
	mu     sync.Mutex // schützt alle Dateien im Launcher-Ordner
	amu    sync.Mutex
	arbeit Arbeit
	offen  atomic.Int32
	zuhoer atomic.Int64
	spiel  atomic.Bool // läuft gerade direkt vom Launcher aus
	halt   context.CancelFunc
}

func (a *App) stand() Arbeit { a.amu.Lock(); defer a.amu.Unlock(); return a.arbeit }
func (a *App) sag(f func(*Arbeit)) {
	a.amu.Lock()
	f(&a.arbeit)
	a.amu.Unlock()
}

// starte lässt immer nur eine große Aufgabe gleichzeitig laufen.
func (a *App) starte(was string, f func(ctx context.Context) error) error {
	return a.starteMit(was, 20*time.Minute, true, f)
}

// starteMit: ohne sperren bleibt der Rest vom Launcher benutzbar, zum Beispiel während der Anmeldung im Browser.
func (a *App) starteMit(was string, zeit time.Duration, sperren bool, f func(ctx context.Context) error) error {
	a.amu.Lock()
	defer a.amu.Unlock()
	if a.arbeit.Laeuft {
		return errors.New("Es läuft noch was. Warte kurz, bis es fertig ist.")
	}
	a.arbeit = Arbeit{Spiel: a.spiel.Load(), Laeuft: true, Was: was, Nr: a.arbeit.Nr + 1, Hinweis: []string{}}
	ctx, zu := context.WithTimeout(context.Background(), zeit)
	a.halt = zu
	go func() {
		defer zu()
		if sperren {
			a.mu.Lock()
		}
		err := func() (err error) {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("Da ist was schiefgelaufen: %v", r)
				}
			}()
			return f(ctx)
		}()
		if sperren {
			a.mu.Unlock()
		}
		if err != nil && errors.Is(ctx.Err(), context.Canceled) {
			err = errors.New("Abgebrochen.")
		}
		a.sag(func(x *Arbeit) {
			x.Laeuft = false
			if err != nil {
				x.Fehler = err.Error()
			}
		})
	}()
	return nil
}

func (a *App) schritt(s string, teil, von int) {
	a.sag(func(x *Arbeit) { x.Schritt, x.Teil, x.Von = s, teil, von })
}

func (a *App) modsHolen(ctx context.Context, l []string, ab, von int) error {
	geschafft := 0
	var letzter error
	for i, s := range l {
		name := s
		for _, e := range empfohlen {
			if e.Slug == s {
				name = e.Name
			}
		}
		a.schritt(name+" wird geladen", ab+i, von)
		err := a.p.modLaden(ctx, s)
		if err == nil {
			geschafft++
			continue
		}
		letzter = err
		if errors.Is(err, errNichtDa) {
			err = errors.New("gibt es noch nicht für " + mcVersion)
		}
		a.sag(func(x *Arbeit) { x.Hinweis = append(x.Hinweis, name+": "+err.Error()) })
	}
	if geschafft == 0 && letzter != nil {
		if errors.Is(letzter, errNichtDa) {
			return errors.New("Das gibt es noch nicht für " + mcVersion + ".")
		}
		return letzter
	}
	return nil
}

func (a *App) einrichten(ctx context.Context, slugs []string) error {
	p, von := a.p, len(slugs)+3
	e := p.laden()
	a.schritt("Fabric wird eingerichtet", 0, von)
	k := a.konto()
	direkt := k != nil && k.Direkt // dann braucht es den offiziellen Launcher nicht
	if !direkt && len(p.profilDateien()) == 0 {
		return errors.New("Starte den offiziellen Minecraft Launcher einmal und melde dich an. Danach klappt es hier.")
	}
	if !direkt {
		if err := p.fabric(ctx, &e); err != nil {
			return err
		}
	}
	a.schritt("Sharpness-Set wird eingebaut", 1, von)
	if err := p.eigenes(&e); err != nil {
		return err
	}
	if !strings.Contains(p.optLesen()["resourcePacks"], `"file/`) {
		if err := p.themaAn(e.Thema, &e, func(string, int, int) {}); err != nil {
			return err
		}
	}
	if len(slugs) > 0 {
		if err := a.modsHolen(ctx, slugs, 2, von); err != nil {
			return err
		}
	}
	a.schritt("Fertig", von, von)
	e.Fertig = true
	return p.sichern(e)
}

// direkt startet Minecraft ohne den offiziellen Launcher und merkt, wenn es wieder zu ist.
func (a *App) direkt(ctx context.Context, s Schnellstart) error {
	e := a.p.laden()
	if !e.Fertig {
		return errors.New("Richte den Launcher zuerst ein.")
	}
	if err := a.p.eigenes(&e); err != nil {
		return err
	}
	l, err := a.p.direktSpielen(ctx, e.App, &e, s, a.schritt)
	if err != nil {
		return err
	}
	a.spiel.Store(true)
	a.sag(func(x *Arbeit) { x.Spiel = true })
	go func() {
		code, _ := l.Warten()
		a.spiel.Store(false)
		a.sag(func(x *Arbeit) { x.Spiel, x.Absturz = false, code != 0 })
	}()
	return nil
}

func (a *App) spielen(ctx context.Context) error {
	if mcLauncherPfad() == "" {
		return errKeinLauncher
	}
	e := a.p.laden()
	if !e.Fertig {
		return errors.New("Richte den Launcher zuerst ein.")
	}
	a.schritt("Alles wird geprüft", 0, 4)
	if err := func() error {
		a.mu.Lock()
		defer a.mu.Unlock()
		if err := a.p.fabric(ctx, &e); err != nil {
			return err
		}
		if err := a.p.eigenes(&e); err != nil {
			return err
		}
		return a.p.profil(e, mcLauncherLaeuft())
	}(); err != nil {
		return err
	}
	a.schritt("Minecraft Launcher geht auf", 1, 4)
	if err := starteMcLauncher(); err != nil {
		return err
	}
	teil := 1
	ok, err := false, errNurWindows
	if e.Klick {
		ok, err = a.p.drueckenUndWarten(ctx, func(s string) { teil++; a.schritt(s, teil, 4) })
	}
	if !ok { // kein Beinbruch: der letzte Klick geht auch von Hand
		h := "Drück jetzt im Minecraft Launcher auf Spielen."
		if err == nil {
			h = "Schau in den Minecraft Launcher. Beim ersten Mal fragt er wegen der Mods nach, bestätige das einmal."
		} else if !errors.Is(err, errNurWindows) {
			h = err.Error()
		}
		a.sag(func(x *Arbeit) { x.Hinweis = append(x.Hinweis, h) })
	}
	return nil
}

type Bild struct {
	Datei string `json:"datei"`
	Zeit  int64  `json:"zeit"`
}

func (p Pfade) bilder() []Bild {
	r := []Bild{}
	l, _ := os.ReadDir(p.screenshots())
	for _, x := range l {
		if i, err := x.Info(); err == nil && i.Mode().IsRegular() && strings.HasSuffix(x.Name(), ".png") {
			r = append(r, Bild{x.Name(), i.ModTime().UnixMilli()})
		}
	}
	slices.SortFunc(r, func(a, b Bild) int { return int(max(-1, min(1, b.Zeit-a.Zeit))) })
	return r[:min(len(r), 200)]
}

func (p Pfade) setLesen() map[string]any {
	m := map[string]any{"fluegel": true, "ketten": true, "cape": true, "totem": true, "schild": true, "elytra": true, "leuchten": true, "funken": true, "augen": true, "pop": .45, "feuer": .4, "groesse": 1.0, "schwung": 1.0, "bewegung": 1.0, "eigenescape": true, "menue": true, "freunde": true, "anfps": true, "ancps": true, "anping": false, "anort": false, "antasten": false, "anruestung": true, "anvorrat": true, "aneffekte": true, "ancombo": true, "anuhr": false, "anreichweite": false, "antempo": false, "ankompass": false, "anserver": false, "hudstil": 0.0, "hudfarbe": 0.0,
		"fk": false, "fkrand": true, "fkform": 0.0, "fkfarbe": 1.0, "fklaenge": 5.0, "fkluecke": 3.0, "fkdicke": 2.0, "hand": 1.0, "handtief": 0.0, "rahmen": false, "rahmenfarbe": 2.0, "rahmendick": 2.0, "treffer": 0.0, "trefferstark": .4, "hell": false, "regen": true, "tafel": true, "boss": true, "tafelgroesse": 1.0,
		"hintergrund": true, "zauber": true, "zoom": 4.0, "anorte": "", "fluegelfarbe": "", "fluegelform": "kristall"}
	var d map[string]any
	b, _ := os.ReadFile(p.set())
	_ = json.Unmarshal(b, &d)
	for k, v := range d {
		if alt, ok := m[k]; ok && fmt.Sprintf("%T", alt) == fmt.Sprintf("%T", v) {
			m[k] = v
		}
	}
	return m
}

// setFrei nimmt eine Wahl aus dem J-Menü zurück, damit das gilt, was gerade im Launcher gewählt wurde.
func (p Pfade) setFrei(k string, v any) error {
	if p.setLesen()[k] == v {
		return nil
	}
	return p.setSetzen(map[string]any{k: v})
}

func (p Pfade) setSetzen(neu map[string]any) error {
	m := p.setLesen()
	g := map[string][2]float64{"pop": {.1, 1.2}, "feuer": {.1, 1}, "groesse": {.5, 1.4}, "schwung": {0, 2}, "bewegung": {0, 2}, "zoom": {2, 10}, "hand": {.4, 1.2}, "handtief": {0, 1}, "rahmendick": {1, 6}, "trefferstark": {.1, .9}, "tafelgroesse": {.5, 1}}
	ganz := map[string][2]float64{"hudstil": {0, 2}, "hudfarbe": {0, 10}, "fkform": {0, 4}, "fkfarbe": {1, 10}, "fklaenge": {1, 12}, "fkluecke": {0, 10}, "fkdicke": {1, 4}, "rahmenfarbe": {1, 10}, "treffer": {0, 10}} // im Spiel ganze Zahlen
	for k, v := range neu {
		alt, ok := m[k]
		if !ok || fmt.Sprintf("%T", alt) != fmt.Sprintf("%T", v) {
			return errors.New("Diese Einstellung gibt es nicht.")
		}
		if f, ist := v.(string); k == "fluegelform" && ist && !istForm(f) {
			return errors.New("Dieses Flügel-Design gibt es nicht.")
		}
		if f, ist := v.(float64); ist {
			if z, da := ganz[k]; da {
				v = max(z[0], min(z[1], math.Round(f)))
			} else {
				v = max(g[k][0], min(g[k][1], f))
			}
		}
		m[k] = v
	}
	b, _ := json.MarshalIndent(m, "", "  ")
	return schreiben(p.set(), b)
}

func (p Pfade) bericht() string {
	var neu string
	var zeit time.Time
	l, _ := os.ReadDir(filepath.Join(p.Spiel, "crash-reports"))
	for _, x := range l {
		if i, err := x.Info(); err == nil && strings.HasSuffix(x.Name(), ".txt") && i.ModTime().After(zeit) {
			neu, zeit = filepath.Join(p.Spiel, "crash-reports", x.Name()), i.ModTime()
		}
	}
	return neu
}

// Konto für die Oberfläche: wer spielt und ob der Direktstart geht.
type KontoInfo struct {
	Name   string `json:"name"`
	UUID   string `json:"uuid"`
	Direkt bool   `json:"direkt"`
}

func (a *App) konto() *KontoInfo {
	if a.p.laden().App != "" {
		if k, ok := a.p.kontoDa(); ok {
			return &KontoInfo{k.Name, k.UUID, true}
		}
	}
	if s := a.p.spielerErkennen(); s != nil {
		return &KontoInfo{s.Name, s.UUID, false}
	}
	if a.p.laden().Start == "prism" { // angemeldet wird in Prism, den Namen kennt Sharpness dann nicht
		return &KontoInfo{"Spieler", "", false}
	}
	return nil
}

func (a *App) zustand() map[string]any {
	p, e := a.p, a.p.laden()
	o := map[string]string{}
	for k, v := range p.optLesen() {
		if _, ok := tweaks[k]; ok {
			o[k] = strings.Trim(v, `"`)
		}
	}
	_, modi := modusListe()
	_, gemerkt := p.modusMerk()
	return map[string]any{
		"modi": modi, "modus": p.modusJetzt(), "modusGemerkt": gemerkt,
		"app": appVersion, "mc": mcVersion, "einstellungen": e, "ramGesamt": ramGesamt(), "zeit": p.spielzeit(time.Now()), "welten": p.welten(), "server": p.server(), "loadouts": p.loadouts(), "shader": p.shader(), "konto": a.konto(), "laeuft": a.spiel.Load(), "papierkorb": p.papierkorbGroesse(),
		"launcher": mcLauncherPfad() != "", "angemeldet": len(p.profilDateien()) > 0,
		"mods": p.modListe(), "packs": p.packListe(), "tweaks": o, "set": p.setLesen(), "themen": themen(), "teile": teileListe(), "mischungen": p.mischungen(), "skins": p.skinListe(), "farbpack": farbPack, "tasten": p.tastenLesen(),
		"empfohlen": empfohlen, "absturz": p.bericht() != "",
		"normal": map[string]bool{"optionen": datei(filepath.Join(p.Minecraft, "options.txt")), "server": datei(filepath.Join(p.Minecraft, "servers.dat")), "packs": ordner(filepath.Join(p.Minecraft, "resourcepacks"))},
	}
}

type Anfrage struct {
	Datei, Projekt, Text, Art, Ziel, Kat, Sort, Name, Farbe string
	An                                                      bool
	Ab                                                      int
	Liste                                                   []string
	Werte                                                   map[string]string
	Set                                                     map[string]any
	Was                                                     map[string]bool
	RAM                                                     int
	Schlau, AutoMod, Figur, AutoThema, Klick, Lebendig      *bool
	Rezept                                                  json.RawMessage
	Breite, Hoehe                                           *int
}

func (a *App) tu(r *http.Request, was string, q Anfrage) (any, error) {
	p := a.p
	switch was { // ohne Sperre: ändern keine Dateien oder laufen im Hintergrund
	case "einrichten":
		return nil, a.starte("einrichten", func(c context.Context) error { return a.einrichten(c, q.Liste) })
	case "anmelden":
		if app := p.laden().App; app != "" {
			return nil, a.starteMit("anmelden", 12*time.Minute, false, func(c context.Context) error {
				a.schritt("Meld dich in deinem Browser an", 0, 1)
				_, err := p.anmelden(c, app, oeffne)
				return err
			})
		}
		return nil, starteMcLauncher()
	case "spielen":
		if k := a.konto(); k != nil && k.Direkt {
			if a.spiel.Load() {
				return nil, errors.New("Minecraft läuft schon.")
			}
			return nil, a.starteMit("spielen", 3*time.Hour, true, func(c context.Context) error { return a.direkt(c, Schnellstart{Server: q.Text}) })
		}
		if p.laden().Start == "prism" {
			return nil, a.starteMit("spielen", 15*time.Minute, false, func(c context.Context) error { return a.ueberPrism(c, q.Text) })
		}
		return nil, a.starteMit("spielen", 4*time.Minute, false, a.spielen)
	case "abbrechen":
		a.amu.Lock()
		defer a.amu.Unlock()
		if a.arbeit.Laeuft && a.halt != nil {
			a.halt()
		}
		return nil, nil
	case "mod-laden":
		return nil, a.starte("laden", func(c context.Context) error { return a.modsHolen(c, []string{q.Projekt}, 0, 1) })
	case "mods-aktualisieren":
		return nil, a.starte("aktualisieren", func(c context.Context) error {
			l := []string{}
			for _, m := range p.modListe() {
				if m.Projekt != "" {
					l = append(l, m.Projekt)
				}
			}
			err := a.modsHolen(c, l, 0, len(l))
			e := p.laden()
			e.Letzte = time.Now().Unix()
			_ = p.sichern(e)
			return err
		})
	case "pack-laden":
		return nil, a.starte("laden", func(c context.Context) error {
			a.schritt("Texture Pack wird geladen", 0, 1)
			err := p.packLaden(c, q.Projekt, func(string) {})
			if errors.Is(err, errNichtDa) {
				err = errors.New("Das Pack gibt es noch nicht für " + mcVersion + ".")
			}
			return err
		})
	case "sprueche":
		return sprueche(q.Name), nil
	case "mod-info":
		return modSeite(r.Context(), q.Projekt)
	case "tasten":
		return nil, p.tastenSetzen(q.Werte)
	case "symbole":
		return symbole(r.Context()), nil
	case "suche":
		if q.Art != "mod" && q.Art != "resourcepack" && q.Art != "shader" {
			return nil, errName
		}
		l, n, err := suche(r.Context(), q.Text, q.Art, q.Kat, q.Sort, max(0, q.Ab))
		return map[string]any{"treffer": l, "gesamt": n}, err
	case "shader-laden":
		return nil, a.starte("laden", func(c context.Context) error {
			a.schritt("Shader wird geladen", 0, 1)
			err := p.shaderLaden(c, q.Projekt)
			if errors.Is(err, errNichtDa) {
				err = errors.New("Den Shader gibt es noch nicht für " + mcVersion + ".")
			}
			return err
		})
	case "farbe":
		return nil, a.starte("farbe", func(context.Context) error {
			e := p.laden()
			if _, ok := farben[q.Farbe]; !ok {
				return errName
			}
			if !q.An { // An = nur die Farbe. Sonst kommen die Flügel und das Cape dazu mit
				e.Umhang = capeZu(q.Farbe)
			}
			if e.SetHash != "" {
				if err := p.faerben(q.Farbe, e.Umhang); err != nil {
					return err
				}
			}
			e.Farbe = q.Farbe
			if err := p.setFrei("fluegelfarbe", ""); err != nil {
				return err
			}
			if !q.An { // An = nur die Farbe, das Design bleibt
				if err := p.setFrei("fluegelform", formen[q.Farbe]); err != nil {
					return err
				}
			}
			return p.sichern(e)
		})
	case "thema":
		return nil, a.starte("thema", func(context.Context) error {
			e := p.laden()
			if q.An { // von selbst wegen der Jahreszeit
				e.Saison = q.Name
			}
			return p.themaAn(q.Name, &e, a.schritt)
		})
	case "mischen":
		return nil, a.starte("mischen", func(context.Context) error {
			a.schritt("Dein Pack wird gebaut", 0, 1)
			return p.mischen(q.Name, q.Art, q.Werte)
		})
	case "welt-sichern":
		return nil, a.starte("sichern", func(context.Context) error {
			a.schritt(q.Datei+" wird gesichert", 0, 1)
			return p.weltSichern(q.Datei)
		})
	case "server-stand":
		for _, s := range p.server() {
			if s.Adresse == q.Text {
				return fragServer(r.Context(), s.Adresse), nil
			}
		}
		return nil, errors.New("Den Server kenne ich nicht.")
	case "oeffnen":
		if q.Projekt != "" && kennung.MatchString(q.Projekt) {
			return nil, oeffne("https://modrinth.com/project/" + q.Projekt)
		}
		z := map[string]string{"spiel": p.Spiel, "mods": p.mods(), "packs": p.packs(), "bilder": p.screenshots(), "skins": p.skins(), "log": filepath.Join(p.Spiel, "logs", "latest.log"), "absturz": p.bericht(), "papierkorb": p.papierkorb(), "welten": filepath.Join(p.Spiel, "saves"), "sicherungen": filepath.Join(p.Basis, "sicherungen"), "shader": p.shaderOrdner(),
			"skinseite": "https://www.minecraft.net/msaprofile/mygames/editskin", "minecraft": "https://www.minecraft.net/download", "azure": "https://entra.microsoft.com/#view/Microsoft_AAD_RegisteredApps/ApplicationsListBlade", "freigabe": "https://aka.ms/mce-reviewappid", "mojang": "https://help.minecraft.net/hc/en-us/articles/16254801392141"}[q.Ziel]
		if z == "" {
			return nil, errors.New("Da gibt es noch nichts.")
		}
		if !strings.HasPrefix(z, "https://") && !strings.HasSuffix(z, ".log") && !strings.HasSuffix(z, ".txt") {
			if err := os.MkdirAll(z, 0o755); err != nil {
				return nil, err
			}
		} else if !strings.HasPrefix(z, "https://") && !datei(z) {
			return nil, errors.New("Da gibt es noch nichts. Starte das Spiel zuerst einmal.")
		}
		return nil, oeffne(z)
	}
	if !a.mu.TryLock() {
		return nil, errors.New("Es läuft noch was. Warte kurz, bis es fertig ist.")
	}
	defer a.mu.Unlock()
	switch was {
	case "mod-schalten":
		return nil, p.modSchalten(q.Datei, q.An)
	case "mod-weg":
		return nil, p.modWeg(q.Datei)
	case "pack-reihe":
		return nil, p.packReihe(q.Liste)
	case "pack-weg":
		return nil, p.packWeg(q.Datei)
	case "modus":
		return nil, p.modusSetzen(q.Name)
	case "tweaks":
		return nil, p.tweaksSetzen(q.Werte)
	case "set":
		return nil, p.setSetzen(q.Set)
	case "uebernehmen":
		n, err := p.uebernehmen(q.Was)
		return map[string]int{"anzahl": n}, err
	case "umhang":
		e := p.laden()
		if err := p.umhangSetzen(q.Name, e.Farbe); err != nil {
			return nil, err
		}
		e.Umhang = q.Name
		if err := p.setFrei("eigenescape", true); err != nil {
			return nil, err
		}
		return nil, p.sichern(e)
	case "skin-rein":
		n, err := p.skinRein(q.Name, q.Text, q.Rezept)
		if err != nil {
			return nil, err
		}
		e := p.laden()
		e.Skin = n
		return n, p.sichern(e)
	case "skin-weg":
		return nil, p.skinWeg(q.Datei)
	case "pack-an":
		if istThema(q.Datei) && q.Datei != farbPack {
			return nil, p.themaPackAn(q.Datei)
		}
		return nil, p.packAn(q.Datei)
	case "abmelden":
		return nil, p.abmelden()
	case "app":
		id := strings.ToLower(strings.TrimSpace(q.Text))
		if id != "" && !reClientID.MatchString(id) {
			return nil, errors.New("Das ist keine Client-ID. Sie sieht so aus: 12345678-1234-1234-1234-123456789abc")
		}
		e := p.laden()
		if e.App != id {
			if err := p.abmelden(); err != nil {
				return nil, err
			}
		}
		e.App = id
		return nil, p.sichern(e)
	case "loadout-merken":
		return nil, p.loadoutMerken(q.Name)
	case "loadout-an":
		return nil, p.loadoutAn(q.Name)
	case "loadout-weg":
		return nil, p.loadoutWeg(q.Name)
	case "shader-an":
		return nil, p.shaderAn(q.Datei)
	case "papierkorb-leeren":
		return nil, os.RemoveAll(p.papierkorb())
	case "java":
		e := p.laden()
		if q.AutoMod != nil {
			e.AutoMod = *q.AutoMod
		}
		if q.Figur != nil {
			e.Figur = *q.Figur
		}
		if q.AutoThema != nil {
			e.AutoThema = *q.AutoThema
		}
		if q.Lebendig != nil {
			e.Lebendig = *q.Lebendig
		}
		if q.Klick != nil {
			e.Klick = *q.Klick
		}
		if slices.Contains([]string{"prism", "mc"}, q.Art) {
			e.Start = q.Art
		}
		if q.Breite != nil && q.Hoehe != nil {
			e.Breite, e.Hoehe = max(0, min(*q.Breite, 7680)), max(0, min(*q.Hoehe, 4320))
		}
		if q.RAM != 0 {
			e.RAM = max(2, min(q.RAM, 16))
		}
		if q.Schlau != nil {
			e.Schlau = *q.Schlau
		}
		return nil, p.sichern(e)
	case "skin":
		if n, err := sicherName(q.Datei); err != nil || !datei(filepath.Join(p.skins(), n)) {
			return nil, errName
		}
		e := p.laden()
		e.Skin = q.Datei
		return nil, p.sichern(e)
	}
	return nil, errors.New("Das kenne ich nicht.")
}

func (a *App) darf(r *http.Request) bool {
	t := r.Header.Get("X-Token")
	if t == "" {
		t = r.URL.Query().Get("t")
	}
	if o := r.Header.Get("Origin"); o != "" && o != "http://"+a.host {
		return false
	}
	return r.Host == a.host && subtle.ConstantTimeCompare([]byte(t), []byte(a.token)) == 1
}

func antwort(w http.ResponseWriter, x any, err error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if err != nil {
		w.WriteHeader(400)
		x = map[string]string{"fehler": err.Error()}
	} else if x == nil {
		x = map[string]bool{"ok": true}
	}
	_ = json.NewEncoder(w).Encode(x)
}

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; font-src 'self'; img-src 'self' data: https://cdn.modrinth.com; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	if r.Host != a.host {
		http.Error(w, "nein", 403)
		return
	}
	w2, api := strings.CutPrefix(r.URL.Path, "/api/")
	if !api {
		sub, _ := fs.Sub(ui, "ui")
		http.FileServerFS(sub).ServeHTTP(w, r)
		return
	}
	if !a.darf(r) {
		http.Error(w, "nein", 403)
		return
	}
	switch {
	case w2 == "ereignisse" && r.Method == "GET":
		a.ereignisse(w, r)
	case w2 == "zustand" && r.Method == "GET":
		antwort(w, a.zustand(), nil)
	case (w2 == "bild" || w2 == "skinbild") && r.Method == "GET":
		n, err := sicherName(r.URL.Query().Get("n"))
		if err != nil || !strings.HasSuffix(n, ".png") {
			http.Error(w, "nein", 404)
			return
		}
		d := a.p.screenshots()
		if w2 == "skinbild" {
			d = a.p.skins()
		}
		http.ServeFile(w, r, filepath.Join(d, n))
	case w2 == "rein" && r.Method == "POST":
		b, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 600<<20))
		if err != nil {
			antwort(w, nil, errors.New("Die Datei ist zu groß."))
			return
		}
		if !a.mu.TryLock() {
			antwort(w, nil, errors.New("Es läuft noch was. Warte kurz, bis es fertig ist."))
			return
		}
		defer a.mu.Unlock()
		n := r.URL.Query().Get("n")
		if r.URL.Query().Get("art") == "pack" {
			if err = a.p.packRein(n, b); err == nil {
				err = a.p.packAn(n)
			}
			antwort(w, nil, err)
			return
		}
		m, err := a.p.modRein(n, b)
		antwort(w, m, err)
	case w2 == "textur" && r.Method == "GET":
		b := textur(r.URL.Query().Get("thema"), r.URL.Query().Get("n"))
		if b == nil {
			http.Error(w, "nein", 404)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "private, max-age=3600")
		_, _ = w.Write(b)
	case r.Method == "POST":
		var q Anfrage
		if err := json.NewDecoder(io.LimitReader(r.Body, 1<<20)).Decode(&q); err != nil && err != io.EOF {
			antwort(w, nil, errors.New("Die Anfrage war kaputt."))
			return
		}
		x, err := a.tu(r, w2, q)
		antwort(w, x, err)
	default:
		http.Error(w, "nein", 404)
	}
}

// ereignisse schickt den Fortschritt. Ist kein Fenster mehr verbunden, beendet sich der Launcher.
func (a *App) ereignisse(w http.ResponseWriter, r *http.Request) {
	a.offen.Add(1)
	defer func() { a.offen.Add(-1); a.zuhoer.Store(time.Now().UnixNano()) }()
	w.Header().Set("Content-Type", "text/event-stream")
	c := http.NewResponseController(w)
	alt := ""
	for i := 0; ; i++ {
		b, _ := json.Marshal(a.stand())
		if s := string(b); s != alt || i%50 == 0 {
			alt = s
			if _, err := fmt.Fprintf(w, "data: %s\n\n", s); err != nil || c.Flush() != nil {
				return
			}
		}
		select {
		case <-r.Context().Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (a *App) adresse() string { return "http://" + a.host + "/#" + a.token }

func fenster(p Pfade, adresse string) error {
	if f := fensterProgramm(); f != "" {
		return exec.Command(f, "--app="+adresse, "--window-size=1280,800", "--user-data-dir="+filepath.Join(p.Basis, "fenster"), "--no-first-run", "--no-default-browser-check").Start()
	}
	return oeffne(adresse)
}

func main() {
	if code, ja := drueckenBefehl(os.Args); ja {
		os.Exit(code)
	}
	p := standardPfade()
	sperre := filepath.Join(p.Basis, "laeuft.txt")
	if b, err := os.ReadFile(sperre); err == nil { // läuft schon: nur ein neues Fenster öffnen
		if u, err := url.Parse(strings.TrimSpace(string(b))); err == nil && strings.HasPrefix(u.Host, "127.0.0.1:") {
			c := http.Client{Timeout: 2 * time.Second}
			if a, err := c.Get("http://" + u.Host + "/api/zustand?t=" + url.QueryEscape(u.Fragment)); err == nil {
				a.Body.Close()
				if a.StatusCode == 200 {
					_ = fenster(p, u.String())
					return
				}
			}
		}
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		os.Exit(1)
	}
	t := make([]byte, 24)
	_, _ = rand.Read(t)
	a := &App{p: p, token: hex.EncodeToString(t), host: l.Addr().String()}
	a.arbeit.Hinweis = []string{}
	a.zuhoer.Store(time.Now().Add(50 * time.Second).UnixNano()) // beim Start länger warten
	_ = os.MkdirAll(p.Spiel, 0o755)
	_ = schreiben(sperre, []byte(a.adresse()))
	go func() { _ = (&http.Server{Handler: a, ReadHeaderTimeout: 10 * time.Second}).Serve(l) }()
	go a.updaten()
	if len(os.Args) < 2 || os.Args[1] != "--ohne-fenster" {
		if err := fenster(p, a.adresse()); err != nil {
			_ = oeffne(a.adresse())
		}
	}
	for {
		time.Sleep(time.Second)
		if a.offen.Load() == 0 && !a.stand().Laeuft && !a.spiel.Load() && time.Since(time.Unix(0, a.zuhoer.Load())) > 10*time.Second {
			_ = os.Remove(sperre)
			return
		}
	}
}
