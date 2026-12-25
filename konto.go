package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Anmeldung mit dem eigenen Microsoft-Konto: Code-Verfahren mit PKCE im normalen Browser,
// danach Xbox Live, XSTS, Minecraft, Besitz und Profil. Ohne gekauftes Spiel und Profil geht es nicht weiter.

// In Tests umgebogen.
var (
	msAnmeldung = "https://login.microsoftonline.com/consumers/oauth2/v2.0"
	xblAdresse  = "https://user.auth.xboxlive.com/user/authenticate"
	xstsAdresse = "https://xsts.auth.xboxlive.com/xsts/authorize"
	mcDienste   = "https://api.minecraftservices.com"
	kontoWarten = 10 * time.Minute // so lange darf die Anmeldung im Browser dauern
)

// kontoNetz folgt keinen Umleitungen, damit kein Schlüssel bei einem anderen Server landet.
var kontoNetz = &http.Client{
	Timeout:       30 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
}

const msRechte = "XboxLive.signin offline_access"

type Konto struct {
	Name string `json:"name"`
	UUID string `json:"uuid"` // 32 Zeichen ohne Striche
}

var (
	errKeineApp       = errors.New("Es fehlt noch die Client-ID deiner eigenen Azure-App. Trag sie in den Einstellungen ein.")
	errAppFalsch      = errors.New("Microsoft nimmt die Client-ID so nicht an. Die App muss für persönliche Microsoft-Konten sein, unter „Mobile und Desktopanwendungen“ die Adresse http://localhost haben und öffentliche Clientflows erlauben.")
	errAppNichtFrei   = errors.New("Deine Client-ID ist noch nicht für Minecraft freigeschaltet. Das muss Mojang erst erlauben (Formular: aka.ms/mce-reviewappid). Bis dahin geht der Start über den offiziellen Launcher.")
	errNichtAngemeldt = errors.New("Du bist nicht angemeldet. Melde dich zuerst mit deinem Microsoft-Konto an.")
	errNeuAnmelden    = errors.New("Deine Anmeldung ist abgelaufen. Melde dich bitte neu an.")
	errAbgebrochen    = errors.New("Die Anmeldung wurde abgebrochen.")
	errAnmeldeZeit    = errors.New("Die Anmeldung im Browser hat zu lange gedauert. Versuch es nochmal.")
	errNichtGekauft   = errors.New("Auf diesem Microsoft-Konto gibt es Minecraft: Java Edition nicht. Melde dich mit dem Konto an, auf dem du es gekauft hast.")
	errKeinProfil     = errors.New("Dein Konto hat noch keinen Minecraft-Namen. Leg ihn auf minecraft.net oder im offiziellen Launcher fest und versuch es nochmal.")
	errKeinXbox       = errors.New("Dein Microsoft-Konto hat noch kein Xbox-Profil. Melde dich einmal auf xbox.com an, leg es an und versuch es nochmal.")
	errKind           = errors.New("Das ist ein Kinderkonto. Ein Erwachsener muss es erst auf account.microsoft.com/family in eine Familie aufnehmen und Xbox erlauben.")
	errRegion         = errors.New("Xbox Live gibt es in dem Land von deinem Konto nicht, deshalb geht die Anmeldung nicht.")
	errAlter          = errors.New("Xbox will erst dein Alter bestätigt haben. Melde dich auf xbox.com an und mach das dort fertig.")
	errXboxRegeln     = errors.New("Du musst erst die Xbox-Regeln annehmen. Melde dich einmal auf xbox.com an.")
	errXboxGesperrt   = errors.New("Dein Konto ist bei Xbox gesperrt. Auf enforcement.xbox.com steht, warum.")
	errXboxEltern     = errors.New("Die Familien-Einstellungen von deinem Konto erlauben das nicht. Ein Erwachsener kann es auf account.microsoft.com/family ändern.")
	errZuOft          = errors.New("Zu viele Anmeldungen kurz hintereinander. Warte ein paar Minuten.")

	xboxFehler = map[int64]error{
		2148916227: errXboxGesperrt, 2148916229: errXboxEltern, 2148916233: errKeinXbox, 2148916234: errXboxRegeln,
		2148916235: errRegion, 2148916236: errAlter, 2148916237: errAlter, 2148916238: errKind,
	}

	// Azure-IDs sehen immer so aus.
	reClientID = regexp.MustCompile(`^[0-9a-fA-F]{8}(-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12}$`)
	reUUID     = regexp.MustCompile(`^[0-9a-f]{32}$`)
	reName     = regexp.MustCompile(`^[0-9A-Za-z_]{1,16}$`)
)

type kontoDatei struct {
	ClientID, Refresh string
	Konto             Konto
}

type kontoSitzung struct {
	clientID, zugang string
	konto            Konto
	bis              time.Time
}

// Zugänge zu Minecraft liegen nur hier im Arbeitsspeicher.
var (
	kontoMu        sync.Mutex // schützt konto.dat, kontoSitzungen und kontoStand
	kontoSitzungen = map[string]kontoSitzung{}
	kontoStand     int        // zählt beim Abmelden hoch
	kontoEinzeln   sync.Mutex // nur eine Auffrischung gleichzeitig
)

func (p Pfade) kontoPfad() string { return filepath.Join(p.Basis, "konto.dat") }

func (p Pfade) kontoLesen() (d kontoDatei, err error) {
	b, err := os.ReadFile(p.kontoPfad())
	if err != nil {
		return d, errNichtAngemeldt
	}
	if b, err = entschluesseln(b); err != nil || json.Unmarshal(b, &d) != nil || d.Refresh == "" {
		return kontoDatei{}, errNeuAnmelden
	}
	return d, nil
}

// kontoSichern speichert nur, wenn sich seit "stand" niemand abgemeldet hat.
func (p Pfade) kontoSichern(d kontoDatei, stand int, s *kontoSitzung) error {
	b, err := json.Marshal(d)
	if err != nil {
		return err
	}
	if b, err = verschluesseln(b); err != nil {
		return errors.New("Die Anmeldung konnte nicht sicher gespeichert werden.")
	}
	kontoMu.Lock()
	defer kontoMu.Unlock()
	if stand != kontoStand {
		return errNichtAngemeldt
	}
	if err := schreiben(p.kontoPfad(), b); err != nil {
		return errors.New("Die Anmeldung konnte nicht gespeichert werden. Ist die Platte voll?")
	}
	if s != nil {
		kontoSitzungen[p.Basis] = *s
	}
	return nil
}

func kontoStandJetzt() int { kontoMu.Lock(); defer kontoMu.Unlock(); return kontoStand }

// kontoDa sagt ohne Internet, wer zuletzt angemeldet war. Nur zum Anzeigen, nicht zum Starten.
func (p Pfade) kontoDa() (Konto, bool) {
	d, err := p.kontoLesen()
	return d.Konto, err == nil
}

// anmelden öffnet die Microsoft-Seite im Browser und wartet auf die Antwort.
func (p Pfade) anmelden(ctx context.Context, clientID string, oeffne func(url string) error) (Konto, error) {
	if !reClientID.MatchString(clientID) {
		return Konto{}, errKeineApp
	}
	stand := kontoStandJetzt()
	code, umleitung, pruef, err := browserCode(ctx, clientID, oeffne)
	if err != nil {
		return Konto{}, err
	}
	zugang, refresh, err := msSchluessel(ctx, url.Values{
		"client_id": {clientID}, "grant_type": {"authorization_code"}, "code": {code},
		"redirect_uri": {umleitung}, "code_verifier": {pruef}, "scope": {msRechte},
	})
	if err != nil {
		if errors.Is(err, errNeuAnmelden) {
			err = errors.New("Microsoft hat die Anmeldung nicht angenommen. Versuch es nochmal.")
		}
		return Konto{}, err
	}
	if refresh == "" {
		return Konto{}, errAppFalsch
	}
	s, err := minecraftAnmelden(ctx, zugang)
	if err != nil {
		return Konto{}, err
	}
	s.clientID = clientID
	return s.konto, p.kontoSichern(kontoDatei{clientID, refresh, s.konto}, stand, &s)
}

// kontoLaden frischt die gespeicherte Anmeldung auf. "zugang" nie speichern, loggen oder an die Oberfläche geben.
func (p Pfade) kontoLaden(ctx context.Context, clientID string) (Konto, string, error) {
	if !reClientID.MatchString(clientID) {
		return Konto{}, "", errKeineApp
	}
	kontoEinzeln.Lock()
	defer kontoEinzeln.Unlock()
	kontoMu.Lock()
	stand, s := kontoStand, kontoSitzungen[p.Basis]
	d, err := p.kontoLesen()
	kontoMu.Unlock()
	if err != nil {
		return Konto{}, "", err
	}
	if d.ClientID != clientID {
		return Konto{}, "", errNeuAnmelden
	}
	if s.clientID == clientID && time.Now().Before(s.bis) {
		return s.konto, s.zugang, nil
	}
	zugang, refresh, err := msSchluessel(ctx, url.Values{
		"client_id": {clientID}, "grant_type": {"refresh_token"}, "refresh_token": {d.Refresh}, "scope": {msRechte},
	})
	if err != nil {
		return Konto{}, "", err
	}
	if refresh != "" && refresh != d.Refresh { // Microsoft tauscht den Schlüssel gern aus: gleich merken
		d.Refresh = refresh
		if err := p.kontoSichern(d, stand, nil); err != nil {
			return Konto{}, "", err
		}
	}
	if s, err = minecraftAnmelden(ctx, zugang); err != nil {
		return Konto{}, "", err
	}
	s.clientID, d.Konto = clientID, s.konto
	if err := p.kontoSichern(d, stand, &s); err != nil {
		return Konto{}, "", err
	}
	return s.konto, s.zugang, nil
}

// abmelden löscht die gespeicherte Anmeldung und alles davon im Arbeitsspeicher.
func (p Pfade) abmelden() error {
	kontoMu.Lock()
	defer kontoMu.Unlock()
	kontoStand++
	delete(kontoSitzungen, p.Basis)
	if err := os.Remove(p.kontoPfad()); err != nil && !os.IsNotExist(err) {
		return errors.New("Die gespeicherte Anmeldung ließ sich nicht löschen. Versuch es nochmal.")
	}
	return nil
}

func zufall() string {
	b := make([]byte, 32)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// browserCode wartet auf einem zufälligen Port nur auf diesem PC auf die Antwort von Microsoft.
func browserCode(ctx context.Context, clientID string, oeffne func(string) error) (code, umleitung, pruef string, err error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return "", "", "", errors.New("Die Anmeldung konnte nicht vorbereitet werden. Blockiert dein Virenschutz den Launcher?")
	}
	port := l.Addr().(*net.TCPAddr).Port
	umleitung = fmt.Sprintf("http://localhost:%d", port)
	pruef = zufall()
	zustand := zufall()
	h := sha256.Sum256([]byte(pruef))

	type antwort struct {
		code string
		err  error
	}
	da := make(chan antwort, 1)
	srv := &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		k := w.Header()
		k.Set("Content-Type", "text/html; charset=utf-8")
		k.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
		k.Set("Referrer-Policy", "no-referrer")
		k.Set("Cache-Control", "no-store")
		k.Set("Connection", "close")
		q := r.URL.Query()
		if r.Method != "GET" || r.URL.Path != "/" || !q.Has("code") && !q.Has("error") {
			w.WriteHeader(404)
			return
		}
		// Falscher state: nicht von unserer Anfrage. Ignorieren und weiter warten.
		if subtle.ConstantTimeCompare([]byte(q.Get("state")), []byte(zustand)) != 1 {
			w.WriteHeader(400)
			io.WriteString(w, anmeldeSeite("Das passt nicht zusammen", "Diese Antwort gehört nicht zu deiner Anmeldung. Starte sie im Launcher nochmal."))
			return
		}
		a := antwort{code: q.Get("code")}
		switch {
		case q.Get("error") == "access_denied":
			a.err = errAbgebrochen
		case q.Get("error") == "unauthorized_client" || q.Get("error") == "invalid_request" || q.Get("error") == "invalid_scope":
			a.err = errAppFalsch
		case q.Has("error") || a.code == "":
			a.err = errors.New("Microsoft konnte dich gerade nicht anmelden. Versuch es nochmal.")
		}
		if a.err != nil {
			io.WriteString(w, anmeldeSeite("Nicht angemeldet", "Du kannst dieses Fenster zumachen. Im Launcher steht, was los ist."))
		} else {
			io.WriteString(w, anmeldeSeite("Fast fertig", "Du kannst dieses Fenster zumachen und zurück zum Launcher gehen."))
		}
		select {
		case da <- a:
		default:
		}
	})}
	// Manche Browser fragen localhost zuerst über IPv6.
	if l6, e := net.Listen("tcp6", fmt.Sprintf("[::1]:%d", port)); e == nil {
		go srv.Serve(l6)
	}
	go srv.Serve(l)
	defer func() { // die Seite im Browser noch fertig ausliefern
		c, zu := context.WithTimeout(context.Background(), 2*time.Second)
		defer zu()
		if srv.Shutdown(c) != nil {
			srv.Close()
		}
	}()

	ziel := msAnmeldung + "/authorize?" + url.Values{
		"client_id": {clientID}, "response_type": {"code"}, "redirect_uri": {umleitung}, "response_mode": {"query"},
		"scope": {msRechte}, "state": {zustand}, "prompt": {"select_account"},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(h[:])}, "code_challenge_method": {"S256"},
	}.Encode()
	if oeffne(ziel) != nil {
		return "", "", "", errors.New("Der Browser ging nicht auf. Stell in Windows einen Standardbrowser ein und versuch es nochmal.")
	}
	t := time.NewTimer(kontoWarten)
	defer t.Stop()
	select {
	case a := <-da:
		return a.code, umleitung, pruef, a.err
	case <-t.C:
		return "", "", "", errAnmeldeZeit
	case <-ctx.Done():
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return "", "", "", errAnmeldeZeit
		}
		return "", "", "", errAbgebrochen
	}
}

func anmeldeSeite(titel, text string) string {
	return `<!doctype html><html lang="de"><meta charset="utf-8"><title>Sharpness Launcher</title><style>body{background:#111318;color:#eee;font:18px system-ui,sans-serif;display:grid;place-content:center;min-height:90vh;text-align:center}p{color:#aab}</style><h1>` + titel + `</h1><p>` + text + `</p></html>`
}

// kontoFrage schickt eine Anfrage und gibt Status und Antwort zurück. Inhalte kommen nie in Fehlertexte.
func kontoFrage(ctx context.Context, art, ziel, inhaltsArt, schluessel string, inhalt []byte) (int, []byte, error) {
	r, err := http.NewRequestWithContext(ctx, art, ziel, bytes.NewReader(inhalt))
	if err != nil {
		return 0, nil, errors.New("Die Anmeldung ist falsch eingerichtet.")
	}
	r.Header.Set("User-Agent", "SharpnessLauncher/"+appVersion)
	r.Header.Set("Accept", "application/json")
	if len(inhalt) > 0 {
		r.Header.Set("Content-Type", inhaltsArt)
	}
	if schluessel != "" {
		r.Header.Set("Authorization", "Bearer "+schluessel)
	}
	weg := fmt.Errorf("Keine Verbindung zu %s. Check dein Internet.", r.URL.Hostname())
	a, err := kontoNetz.Do(r)
	if err != nil {
		if errors.Is(ctx.Err(), context.Canceled) {
			return 0, nil, errAbgebrochen
		}
		return 0, nil, weg
	}
	defer a.Body.Close()
	b, err := io.ReadAll(io.LimitReader(a.Body, 4<<20))
	if err != nil {
		return 0, nil, weg
	}
	if a.StatusCode == 429 {
		return 0, nil, errZuOft
	}
	if a.StatusCode >= 500 {
		return 0, nil, fmt.Errorf("%s hat gerade Probleme (Fehler %d). Versuch es später nochmal.", r.URL.Hostname(), a.StatusCode)
	}
	return a.StatusCode, b, nil
}

func kontoJSON(ctx context.Context, ziel string, frage any) (int, []byte, error) {
	b, err := json.Marshal(frage)
	if err != nil {
		return 0, nil, err
	}
	return kontoFrage(ctx, "POST", ziel, "application/json", "", b)
}

func errKomisch(wer string, code int) error {
	return fmt.Errorf("%s hat komisch geantwortet (Fehler %d). Versuch es später nochmal.", wer, code)
}

// msSchluessel holt bei Microsoft Zugang und Refresh-Schlüssel.
func msSchluessel(ctx context.Context, f url.Values) (zugang, refresh string, err error) {
	code, b, err := kontoFrage(ctx, "POST", msAnmeldung+"/token", "application/x-www-form-urlencoded", "", []byte(f.Encode()))
	if err != nil {
		return "", "", err
	}
	var a struct {
		Zugang  string `json:"access_token"`
		Refresh string `json:"refresh_token"`
		Fehler  string `json:"error"`
	}
	kaputt := json.Unmarshal(b, &a) != nil
	switch a.Fehler {
	case "":
	case "invalid_grant", "interaction_required", "login_required", "consent_required":
		return "", "", errNeuAnmelden
	case "unauthorized_client", "invalid_client", "invalid_request", "invalid_scope":
		return "", "", errAppFalsch
	default:
		return "", "", errKomisch("Microsoft", code)
	}
	if kaputt || code != 200 || a.Zugang == "" {
		return "", "", errKomisch("Microsoft", code)
	}
	return a.Zugang, a.Refresh, nil
}

type xboxAntwort struct {
	Token         string
	XErr          int64
	DisplayClaims struct {
		Xui []struct {
			Uhs string `json:"uhs"`
		} `json:"xui"`
	}
}

func xboxFrage(ctx context.Context, ziel string, frage any) (t, uhs string, err error) {
	code, b, err := kontoJSON(ctx, ziel, frage)
	if err != nil {
		return "", "", err
	}
	var a xboxAntwort
	kaputt := json.Unmarshal(b, &a) != nil
	if e := xboxFehler[a.XErr]; e != nil {
		return "", "", e
	}
	if a.XErr != 0 {
		return "", "", fmt.Errorf("Xbox lässt dein Konto gerade nicht rein (Fehler %d). Melde dich einmal auf xbox.com an und schau, was dort steht.", a.XErr)
	}
	if kaputt || code != 200 || a.Token == "" || len(a.DisplayClaims.Xui) == 0 || a.DisplayClaims.Xui[0].Uhs == "" {
		return "", "", errKomisch("Xbox", code)
	}
	return a.Token, a.DisplayClaims.Xui[0].Uhs, nil
}

// minecraftAnmelden macht aus dem Microsoft-Zugang einen für Minecraft und prüft Besitz und Profil.
func minecraftAnmelden(ctx context.Context, msZugang string) (s kontoSitzung, err error) {
	xbl, _, err := xboxFrage(ctx, xblAdresse, map[string]any{
		"Properties":   map[string]any{"AuthMethod": "RPS", "SiteName": "user.auth.xboxlive.com", "RpsTicket": "d=" + msZugang},
		"RelyingParty": "http://auth.xboxlive.com", "TokenType": "JWT",
	})
	if err != nil {
		return s, err
	}
	xsts, uhs, err := xboxFrage(ctx, xstsAdresse, map[string]any{
		"Properties":   map[string]any{"SandboxId": "RETAIL", "UserTokens": []string{xbl}},
		"RelyingParty": "rp://api.minecraftservices.com/", "TokenType": "JWT",
	})
	if err != nil {
		return s, err
	}
	code, b, err := kontoJSON(ctx, mcDienste+"/authentication/login_with_xbox", map[string]string{"identityToken": "XBL3.0 x=" + uhs + ";" + xsts})
	if err != nil {
		return s, err
	}
	if code == 403 && strings.Contains(strings.ToLower(string(b)), "invalid app registration") {
		return s, errAppNichtFrei
	}
	var z struct {
		Zugang string `json:"access_token"`
		Dauer  int    `json:"expires_in"`
	}
	if code != 200 || json.Unmarshal(b, &z) != nil || z.Zugang == "" {
		return s, errKomisch("Minecraft", code)
	}
	if err := besitzPruefen(ctx, z.Zugang); err != nil {
		return s, err
	}
	code, b, err = kontoFrage(ctx, "GET", mcDienste+"/minecraft/profile", "", z.Zugang, nil)
	if err != nil {
		return s, err
	}
	if code == 404 {
		return s, errKeinProfil
	}
	var pr struct{ ID, Name string }
	if code != 200 || json.Unmarshal(b, &pr) != nil {
		return s, errKomisch("Minecraft", code)
	}
	k := Konto{pr.Name, strings.ToLower(strings.ReplaceAll(pr.ID, "-", ""))}
	if !k.gueltig() {
		return s, errKomisch("Minecraft", code)
	}
	return kontoSitzung{zugang: z.Zugang, konto: k, bis: time.Now().Add(time.Duration(z.Dauer)*time.Second - 10*time.Minute)}, nil
}

func (k Konto) gueltig() bool { return reName.MatchString(k.Name) && reUUID.MatchString(k.UUID) }

// besitzPruefen: Käufe stehen in mcstore, der Game Pass nur in license.
func besitzPruefen(ctx context.Context, zugang string) error {
	id := make([]byte, 16)
	rand.Read(id)
	id[6], id[8] = id[6]&0x0f|0x40, id[8]&0x3f|0x80
	h := hex.EncodeToString(id)
	anfrage := h[:8] + "-" + h[8:12] + "-" + h[12:16] + "-" + h[16:20] + "-" + h[20:]
	for _, w := range []string{"/entitlements/mcstore", "/entitlements/license?requestId=" + anfrage} {
		code, b, err := kontoFrage(ctx, "GET", mcDienste+w, "", zugang, nil)
		if err != nil {
			return err
		}
		var l struct{ Items []struct{ Name string } }
		if code != 200 || json.Unmarshal(b, &l) != nil {
			return errKomisch("Minecraft", code)
		}
		for _, x := range l.Items {
			if x.Name == "game_minecraft" || x.Name == "product_minecraft" {
				return nil
			}
		}
	}
	return errNichtGekauft
}
