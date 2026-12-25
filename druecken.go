package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// Drückt im offiziellen Minecraft Launcher einmal auf "Spielen", nachdem der User bei uns auf Spielen gedrückt hat.
// Das läuft in einem eigenen Prozess (--druecken): stürzt dort etwas ab, bleibt unser Launcher heil.
// Gedrückt wird nur, wenn alles eindeutig ist. Im Zweifel passiert nichts und der User bekommt einen Hinweis.

var (
	drueckenFrist = 60 * time.Second       // so lange wird auf den Launcher und den Knopf gewartet
	drueckenTakt  = 700 * time.Millisecond // Abstand zwischen zwei Blicken ins Fenster
	spielFrist    = 90 * time.Second       // so lange darf Minecraft danach zum Starten brauchen
	logTakt       = 500 * time.Millisecond
)

var (
	errKeinFenster    = errors.New("Der Minecraft Launcher ist nicht aufgegangen. Öffne ihn selbst und drück dort auf Spielen.")
	errMcAnmelden     = errors.New("Du bist im Minecraft Launcher nicht angemeldet. Melde dich dort einmal an, danach geht es von allein.")
	errFalschesProfil = errors.New("Im Minecraft Launcher ist gerade nicht Java Edition mit dem Profil „Sharpness“ ausgewählt. Wähl es dort einmal aus und drück auf Spielen.")
	errKnopfFehlt     = errors.New("Ich finde den Spielen-Knopf im Minecraft Launcher nicht. Drück ihn dort bitte selbst.")
	errKnopfAus       = errors.New("Der Spielen-Knopf im Minecraft Launcher ist noch gesperrt. Vielleicht lädt er noch was. Drück ihn dort, sobald er geht.")
	errNichtEindeutig = errors.New("Im Minecraft Launcher ist noch eine Frage offen. Schau kurz rein und drück dort selbst.")
	errKeineBedienung = errors.New("Windows lässt mich den Minecraft Launcher nicht bedienen. Drück dort bitte selbst auf Spielen.")
	errDruckAbbruch   = errors.New("Der Start wurde abgebrochen.")
	errDruckUnklar    = errors.New("Ich weiß nicht, ob der Klick im Minecraft Launcher ankam. Schau kurz nach und drück dort sonst selbst.")
	errNurWindows     = errors.New("Das geht nur unter Windows.")
)

// Exit-Codes von --druecken. 0 heißt: der Knopf wurde genau einmal gedrückt.
// Nur bei 10 (und jedem unbekannten Code, z.B. Absturz) ist offen, ob gedrückt wurde. Nie von allein wiederholen.
var druckCodes = []struct {
	code int
	err  error
}{
	{2, errKeinFenster}, {3, errMcAnmelden}, {4, errFalschesProfil}, {5, errKnopfFehlt}, {6, errKnopfAus},
	{7, errNichtEindeutig}, {8, errKeineBedienung}, {9, errDruckAbbruch}, {10, errDruckUnklar}, {64, errNurWindows},
}

func druckCode(err error) int {
	if err == nil {
		return 0
	}
	for _, x := range druckCodes {
		if errors.Is(err, x.err) {
			return x.code
		}
	}
	return 10
}

func druckFehler(code int) error {
	if code == 0 {
		return nil
	}
	for _, x := range druckCodes {
		if x.code == code {
			return x.err
		}
	}
	return errDruckUnklar
}

// drueckenBefehl gehört ganz an den Anfang von main(): if c, ja := drueckenBefehl(os.Args); ja { os.Exit(c) }
func drueckenBefehl(args []string) (code int, ja bool) {
	if len(args) != 2 || args[1] != "--druecken" {
		return 0, false
	}
	return druckCode(druecken(context.Background())), true
}

// ---- Welcher Knopf? ----

type uiKnopf struct {
	Name          string
	An, Sichtbar  bool
	Breite, Hoehe int
}

// Nur genau diese Beschriftungen zählen. "Play Demo", "Kaufen" oder "Installieren" werden nie gedrückt.
var spielWoerter = wortliste("Play", "Spielen", "Jouer", "Jugar", "Gioca", "Speel", "Spelen", "Graj", "Jogar", "Spela", "Spill", "Spil",
	"Pelaa", "Hrát", "Hrať", "Oyna", "Играть", "Грати", "プレイ", "플레이", "开始游戏", "開始遊戲")

// Steht so ein Knopf da, ist niemand angemeldet.
var anmeldeWoerter = wortliste("Microsoft Login", "Sign in", "Log in", "Login", "Sign in with Microsoft", "Anmelden", "Einloggen", "Mit Microsoft anmelden",
	"Microsoft-Anmeldung", "Se connecter", "Connexion", "Iniciar sesión", "Accedi", "Inloggen", "Aanmelden", "Zaloguj się", "Entrar", "Logga in", "Logg inn", "Log ind", "Войти")

// Steht so ein Knopf da, ist im Launcher eine Rückfrage offen. Die soll der User selbst beantworten.
var frageWoerter = wortliste("Cancel", "Abbrechen", "Annuler", "Cancelar", "Annulla", "Annuleren", "Anuluj", "Avbryt", "Annuller", "Отмена")

func wortliste(l ...string) map[string]bool {
	m := map[string]bool{}
	for _, x := range l {
		m[glatt(x)] = true
	}
	return m
}

// glatt gleicht Groß/Klein und Leerzeichen an, sonst nichts.
func glatt(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// waehleKnopf gibt den einen richtigen Knopf zurück oder den Grund, warum keiner gedrückt wird.
func waehleKnopf(l []uiKnopf) (int, error) {
	var da []int
	anmelden, frage := false, false
	for i, k := range l {
		if !k.Sichtbar || k.Breite <= 0 || k.Hoehe <= 0 {
			continue
		}
		n := glatt(k.Name)
		anmelden = anmelden || anmeldeWoerter[n]
		frage = frage || frageWoerter[n]
		if spielWoerter[n] {
			da = append(da, i)
		}
	}
	switch {
	case anmelden:
		return -1, errMcAnmelden
	case frage:
		return -1, errNichtEindeutig
	case len(da) == 0:
		return -1, errKnopfFehlt
	}
	// Oben gibt es evtl. noch einen Reiter "Spielen". Der echte Knopf ist deutlich größer, sonst lieber nichts tun.
	best := da[0]
	flaeche := func(i int) int { return l[i].Breite * l[i].Hoehe }
	for _, i := range da {
		if flaeche(i) > flaeche(best) {
			best = i
		}
	}
	for _, i := range da {
		if i != best && flaeche(best) < 2*flaeche(i) {
			return -1, errNichtEindeutig
		}
	}
	if !l[best].An {
		return -1, errKnopfAus
	}
	return best, nil
}

// profilSichtbar: nur auf der Java-Seite mit unserem Profil steht "Sharpness" im Fenster.
// Ohne diese Prüfung könnte der Knopf Bedrock oder ein anderes Profil starten.
func profilSichtbar(texte []string) bool {
	for _, t := range texte {
		if n := glatt(t); n == "sharpness" || strings.HasPrefix(n, "sharpness ") {
			return true
		}
	}
	return false
}

// einmal sorgt dafür, dass höchstens einmal gedrückt wird und nach einem Abbruch gar nicht mehr.
type einmal struct{ stand atomic.Int32 }

func (e *einmal) druecken() bool { return e.stand.CompareAndSwap(0, 1) }
func (e *einmal) sperren() bool  { return e.stand.CompareAndSwap(0, 2) }

// ---- Seite von unserem Launcher ----

var druckProgramm = func(ctx context.Context) (*exec.Cmd, error) { // in Tests umgebogen
	ich, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return exec.CommandContext(ctx, ich, "--druecken"), nil
}

// drueckenExtern startet uns selbst mit --druecken und übersetzt den Exit-Code zurück.
func drueckenExtern(ctx context.Context) error {
	ctx, zu := context.WithTimeout(ctx, drueckenFrist+20*time.Second)
	defer zu()
	c, err := druckProgramm(ctx)
	if err != nil {
		return errKeineBedienung
	}
	versteckt(c)
	if c.Start() != nil {
		return errKeineBedienung
	}
	if err := c.Wait(); err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return errDruckUnklar // mittendrin beendet
	}
	return druckFehler(c.ProcessState.ExitCode())
}

// logAnfang reicht, um einen neuen Spielstart zu erkennen: Minecraft fängt latest.log jedes Mal neu an.
func (p Pfade) logAnfang() []byte {
	f, err := os.Open(filepath.Join(p.Spiel, "logs", "latest.log"))
	if err != nil {
		return nil
	}
	defer f.Close()
	b, _ := io.ReadAll(io.LimitReader(f, 60))
	return b
}

// drueckenUndWarten drückt und schaut dann, ob Minecraft wirklich startet.
// gestartet=false ohne Fehler heißt: gedrückt, aber es kam kein Spiel. Meist fragt der Launcher beim ersten Mal
// wegen der Mods nach. Diese Frage muss der User selbst beantworten.
func (p Pfade) drueckenUndWarten(ctx context.Context, sag func(string)) (gestartet bool, err error) {
	if sag == nil {
		sag = func(string) {}
	}
	vorher := p.logAnfang()
	sag("Minecraft Launcher wird gestartet")
	if err := drueckenExtern(ctx); err != nil {
		return false, err
	}
	sag("Minecraft startet")
	ende := time.After(spielFrist)
	for {
		if b := p.logAnfang(); len(b) >= 10 && !bytes.Equal(b, vorher[:min(len(vorher), len(b))]) {
			return true, nil
		}
		select {
		case <-time.After(logTakt):
		case <-ende:
			return false, nil
		case <-ctx.Done():
			return false, errDruckAbbruch
		}
	}
}
