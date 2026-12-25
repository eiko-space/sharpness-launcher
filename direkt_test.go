package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const testApp = "11111111-2222-3333-4444-555555555555"

// ---- nachgebautes Microsoft, Xbox und Minecraft ----

type falscheDienste struct {
	t                          *testing.T
	adresse                    string
	anmeldungen, auffrischen   atomic.Int32
	pruef                      string // code_challenge
	umleitung                  string
	refresh                    string // gilt gerade
	xbl, xsts, mc, besitz, lic string // Antworten, leer = alles gut
	xblCode, xstsCode, mcCode  int
	profil                     string
	profilCode                 int
	tokenFehler                string
	kurz                       bool // Zugang läuft sofort ab
}

func tauschen[T any](t *testing.T, z *T, neu T) {
	alt := *z
	*z = neu
	t.Cleanup(func() { *z = alt })
}

func dienste(t *testing.T) *falscheDienste {
	d := &falscheDienste{t: t, besitz: `{"items":[{"name":"product_minecraft"},{"name":"game_minecraft"}]}`, lic: `{"items":[]}`,
		profil: `{"id":"00112233445566778899AABBCCDDEEFF","name":"Tester_1"}`, profilCode: 200}
	antw := func(w http.ResponseWriter, code int, s, gut string) {
		if s == "" {
			s, code = gut, 200
		}
		w.WriteHeader(code)
		io.WriteString(w, s)
	}
	lies := func(r *http.Request) string {
		b, _ := io.ReadAll(r.Body)
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("falsche Anfrage %s", r.URL.Path)
		}
		return string(b)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/ms/token", func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		f := r.PostForm
		if d.tokenFehler != "" {
			w.WriteHeader(400)
			fmt.Fprintf(w, `{"error":%q,"error_description":"streng geheim"}`, d.tokenFehler)
			return
		}
		if f.Get("client_id") != testApp || f.Get("scope") != "XboxLive.signin offline_access" || f.Has("client_secret") {
			t.Errorf("token-Anfrage: %v", f)
		}
		switch f.Get("grant_type") {
		case "authorization_code":
			h := sha256.Sum256([]byte(f.Get("code_verifier")))
			if f.Get("code") != "CODE" || f.Get("redirect_uri") != d.umleitung || base64.RawURLEncoding.EncodeToString(h[:]) != d.pruef {
				t.Errorf("PKCE oder Umleitung falsch: %v", f)
			}
			d.anmeldungen.Add(1)
			d.refresh = "R1"
		case "refresh_token":
			if f.Get("refresh_token") != d.refresh {
				w.WriteHeader(400)
				io.WriteString(w, `{"error":"invalid_grant"}`)
				return
			}
			d.refresh = fmt.Sprintf("R%d", d.auffrischen.Add(1)+1)
		}
		fmt.Fprintf(w, `{"access_token":"MSZUGANG","refresh_token":%q,"expires_in":3600}`, d.refresh)
	})
	mux.HandleFunc("/xbl", func(w http.ResponseWriter, r *http.Request) {
		if s := lies(r); !strings.Contains(s, `"d=MSZUGANG"`) || !strings.Contains(s, `"http://auth.xboxlive.com"`) {
			t.Error(s)
		}
		antw(w, d.xblCode, d.xbl, `{"Token":"XBL","DisplayClaims":{"xui":[{"uhs":"H"}]}}`)
	})
	mux.HandleFunc("/xsts", func(w http.ResponseWriter, r *http.Request) {
		if s := lies(r); !strings.Contains(s, `["XBL"]`) || !strings.Contains(s, `"RETAIL"`) || !strings.Contains(s, `rp://api.minecraftservices.com/`) {
			t.Error(s)
		}
		antw(w, d.xstsCode, d.xsts, `{"Token":"XSTS","DisplayClaims":{"xui":[{"uhs":"H"}]}}`)
	})
	mux.HandleFunc("/mc/authentication/login_with_xbox", func(w http.ResponseWriter, r *http.Request) {
		if s := lies(r); s != `{"identityToken":"XBL3.0 x=H;XSTS"}` {
			t.Error(s)
		}
		dauer := 86400
		if d.kurz {
			dauer = 1
		}
		antw(w, d.mcCode, d.mc, fmt.Sprintf(`{"access_token":"MCZUGANG","expires_in":%d}`, dauer))
	})
	mitZugang := func(f http.HandlerFunc) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") != "Bearer MCZUGANG" || r.Method != "GET" {
				t.Error("Zugang fehlt")
			}
			f(w, r)
		}
	}
	mux.HandleFunc("/mc/entitlements/mcstore", mitZugang(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, d.besitz) }))
	mux.HandleFunc("/mc/entitlements/license", mitZugang(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Query().Get("requestId")) != 36 {
			t.Error("requestId")
		}
		io.WriteString(w, d.lic)
	}))
	mux.HandleFunc("/mc/minecraft/profile", mitZugang(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(d.profilCode)
		io.WriteString(w, d.profil)
	}))
	s := httptest.NewServer(mux)
	t.Cleanup(s.Close)
	d.adresse = s.URL
	tauschen(t, &msAnmeldung, s.URL+"/ms")
	tauschen(t, &xblAdresse, s.URL+"/xbl")
	tauschen(t, &xstsAdresse, s.URL+"/xsts")
	tauschen(t, &mcDienste, s.URL+"/mc")
	return d
}

func seite(t *testing.T, u string) (int, string) {
	a, err := (&http.Client{Transport: &http.Transport{}, Timeout: 5 * time.Second}).Get(u)
	if err != nil {
		t.Error(err)
		return 0, ""
	}
	defer a.Body.Close()
	b, _ := io.ReadAll(a.Body)
	return a.StatusCode, string(b)
}

// browser spielt den Browser: prüft die Adresse und ruft die Umleitung auf.
func (d *falscheDienste) browser(antwort func(q url.Values) []url.Values) func(string) error {
	return func(ziel string) error {
		u, _ := url.Parse(ziel)
		q := u.Query()
		if !strings.HasPrefix(ziel, d.adresse+"/ms/authorize?") || q.Get("client_id") != testApp || q.Get("response_type") != "code" ||
			q.Get("code_challenge_method") != "S256" || q.Get("scope") != "XboxLive.signin offline_access" || len(q.Get("state")) < 40 ||
			!strings.HasPrefix(q.Get("redirect_uri"), "http://localhost:") {
			d.t.Error("Adresse: " + ziel)
		}
		d.pruef, d.umleitung = q.Get("code_challenge"), q.Get("redirect_uri")
		go func() {
			for _, a := range antwort(q) {
				seite(d.t, d.umleitung+"/?"+a.Encode())
			}
		}()
		return nil
	}
}

func gutImBrowser(q url.Values) []url.Values {
	return []url.Values{{"code": {"CODE"}, "state": {q.Get("state")}}}
}

func TestAnmeldenGut(t *testing.T) {
	p, d, ctx := neu(t), dienste(t), context.Background()
	_, _, err := p.kontoLaden(ctx, testApp)
	will(t, err == errNichtAngemeldt, "ohne Anmeldung geladen")
	k, err := p.anmelden(ctx, testApp, d.browser(gutImBrowser))
	ok(t, err)
	will(t, k == Konto{"Tester_1", "00112233445566778899aabbccddeeff"}, fmt.Sprint(k))
	// aus dem Speicher, ohne neue Anfrage
	k2, zugang, err := p.kontoLaden(ctx, testApp)
	ok(t, err)
	will(t, k2 == k && zugang == "MCZUGANG" && d.auffrischen.Load() == 0, "Speicher")
	// nach einem Neustart: Auffrischen, und der neue Schlüssel wird gemerkt
	for i := int32(1); i < 3; i++ {
		delete(kontoSitzungen, p.Basis)
		_, zugang, err = p.kontoLaden(ctx, testApp)
		ok(t, err)
		will(t, zugang == "MCZUGANG" && d.auffrischen.Load() == i, "Auffrischen")
	}
	// auf der Platte liegt nie ein Zugang, und unter Windows auch kein lesbarer Refresh-Schlüssel
	b, _ := os.ReadFile(p.kontoPfad())
	will(t, len(b) > 0 && !bytes.Contains(b, []byte("ZUGANG")), "Zugang gespeichert")
	if runtime.GOOS == "windows" {
		will(t, !bytes.Contains(b, []byte("R3")) && !bytes.Contains(b, []byte("Tester")), "nicht verschlüsselt")
	} else {
		s, _ := os.Stat(p.kontoPfad())
		will(t, s.Mode().Perm() == 0o600, "Rechte")
	}
	k2, da := p.kontoDa()
	will(t, da && k2 == k, "kontoDa")
	_, _, err = p.kontoLaden(ctx, "99999999-2222-3333-4444-555555555555")
	will(t, err == errNeuAnmelden, "andere App")
	ok(t, p.abmelden())
	ok(t, p.abmelden())
	_, da = p.kontoDa()
	_, _, err = p.kontoLaden(ctx, testApp)
	will(t, !da && !datei(p.kontoPfad()) && err == errNichtAngemeldt, "abmelden")
}

func TestAnmeldenAblauf(t *testing.T) {
	p, d, ctx := neu(t), dienste(t), context.Background()
	d.kurz = true
	_, err := p.anmelden(ctx, testApp, d.browser(gutImBrowser))
	ok(t, err)
	_, _, err = p.kontoLaden(ctx, testApp)
	ok(t, err)
	will(t, d.auffrischen.Load() == 1, "abgelaufener Zugang benutzt")
	d.refresh = "woanders"
	_, _, err = p.kontoLaden(ctx, testApp)
	will(t, err == errNeuAnmelden, fmt.Sprint(err))
	ok(t, os.WriteFile(p.kontoPfad(), []byte("kaputt"), 0o600))
	_, _, err = p.kontoLaden(ctx, testApp)
	will(t, err == errNeuAnmelden, fmt.Sprint(err))
}

func TestAnmeldenFehler(t *testing.T) {
	xerr := func(n int) string { return fmt.Sprintf(`{"Identity":"0","XErr":%d,"Message":"","Redirect":"x"}`, n) }
	for name, f := range map[string]struct {
		tu   func(d *falscheDienste)
		soll error
	}{
		"kein Xbox":  {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916233), 401 }, errKeinXbox},
		"Regeln":     {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916234), 401 }, errXboxRegeln},
		"Region":     {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916235), 401 }, errRegion},
		"Alter":      {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916236), 401 }, errAlter},
		"Alter 2":    {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916237), 401 }, errAlter},
		"Kind":       {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916238), 401 }, errKind},
		"gesperrt":   {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916227), 401 }, errXboxGesperrt},
		"Eltern":     {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148916229), 401 }, errXboxEltern},
		"unbekannt":  {func(d *falscheDienste) { d.xsts, d.xstsCode = xerr(2148999999), 401 }, nil},
		"XBL kaputt": {func(d *falscheDienste) { d.xbl, d.xblCode = `<html>`, 400 }, nil},
		"XBL 503":    {func(d *falscheDienste) { d.xbl, d.xblCode = `x`, 503 }, nil},
		"nicht frei": {func(d *falscheDienste) {
			d.mc, d.mcCode = `{"path":"/authentication/login_with_xbox","errorMessage":"Invalid app registration, see https://aka.ms/AppRegInfo for more information"}`, 403
		}, errAppNichtFrei},
		"MC 401":         {func(d *falscheDienste) { d.mc, d.mcCode = `{}`, 401 }, nil},
		"zu oft":         {func(d *falscheDienste) { d.mc, d.mcCode = `{}`, 429 }, errZuOft},
		"nicht gekauft":  {func(d *falscheDienste) { d.besitz = `{"items":[{"name":"product_dungeons"}]}` }, errNichtGekauft},
		"kein Profil":    {func(d *falscheDienste) { d.profil, d.profilCode = `{"errorType":"NOT_FOUND"}`, 404 }, errKeinProfil},
		"Profil komisch": {func(d *falscheDienste) { d.profil = `{"id":"x","name":"--demo"}` }, nil},
		"App falsch":     {func(d *falscheDienste) { d.tokenFehler = "unauthorized_client" }, errAppFalsch},
		"App Web":        {func(d *falscheDienste) { d.tokenFehler = "invalid_client" }, errAppFalsch},
		"Code alt":       {func(d *falscheDienste) { d.tokenFehler = "invalid_grant" }, nil},
	} {
		t.Run(name, func(t *testing.T) {
			p, d := neu(t), dienste(t)
			f.tu(d)
			k, err := p.anmelden(context.Background(), testApp, d.browser(gutImBrowser))
			will(t, err != nil && (f.soll == nil || err == f.soll), fmt.Sprint(err))
			will(t, k == Konto{} && !datei(p.kontoPfad()), "trotz Fehler gespeichert")
			for _, x := range []string{"ZUGANG", "XSTS", "CODE", "geheim", "http://127"} {
				will(t, !strings.Contains(err.Error(), x), "Geheimes im Fehler: "+err.Error())
			}
			// derselbe Fehler beim Auffrischen: kein Start
			ok(t, p.kontoSichern(kontoDatei{testApp, "R1", Konto{}}, kontoStandJetzt(), nil))
			d.refresh = "R1"
			var e Einstellungen
			_, err = p.direktSpielen(context.Background(), testApp, &e, Schnellstart{}, nil)
			will(t, err != nil && !ordner(p.direktOrdner()), "ohne gültiges Konto weitergemacht")
		})
	}
	// Game Pass steht nur in license
	p, d := neu(t), dienste(t)
	d.besitz, d.lic = `{"items":[]}`, `{"items":[{"name":"product_game_pass_pc"},{"name":"game_minecraft"}]}`
	_, err := p.anmelden(context.Background(), testApp, d.browser(gutImBrowser))
	ok(t, err)
}

func TestAnmeldenBrowser(t *testing.T) {
	p, d := neu(t), dienste(t)
	tauschen(t, &kontoWarten, 400*time.Millisecond)
	for name, f := range map[string]struct {
		antw func(q url.Values) []url.Values
		soll error
	}{
		"falscher state": {func(url.Values) []url.Values {
			return []url.Values{{"code": {"BOESE"}, "state": {"x"}}, {"code": {"BOESE"}}}
		}, errAnmeldeZeit},
		"abgelehnt": {func(q url.Values) []url.Values {
			return []url.Values{{"error": {"access_denied"}, "state": {q.Get("state")}}}
		}, errAbgebrochen},
		"App": {func(q url.Values) []url.Values {
			return []url.Values{{"error": {"unauthorized_client"}, "state": {q.Get("state")}}}
		}, errAppFalsch},
		"nichts": {func(url.Values) []url.Values { return nil }, errAnmeldeZeit},
	} {
		_, err := p.anmelden(context.Background(), testApp, d.browser(f.antw))
		will(t, err == f.soll && d.anmeldungen.Load() == 0, name+": "+fmt.Sprint(err))
	}
	// erst eine fremde Antwort, dann die echte
	_, err := p.anmelden(context.Background(), testApp, d.browser(func(q url.Values) []url.Values {
		return append([]url.Values{{"code": {"BOESE"}, "state": {"x"}}}, gutImBrowser(q)...)
	}))
	ok(t, err)
	ctx, zu := context.WithCancel(context.Background())
	_, err = p.anmelden(ctx, testApp, func(string) error { zu(); return nil })
	will(t, err == errAbgebrochen, fmt.Sprint(err))
	_, err = p.anmelden(context.Background(), testApp, func(string) error { return errors.New("x") })
	will(t, err != nil, "Browser ging nicht auf")
	for _, id := range []string{"", "00000000402b5328", "x&y"} {
		_, err = p.anmelden(context.Background(), id, func(string) error { t.Error("Browser auf"); return nil })
		will(t, err == errKeineApp, id)
	}
	// abgemeldet, während die Anmeldung noch lief
	ok(t, p.abmelden())
	will(t, p.kontoSichern(kontoDatei{testApp, "R", Konto{}}, kontoStandJetzt()-1, nil) == errNichtAngemeldt && !datei(p.kontoPfad()), "nach dem Abmelden gespeichert")
}

func TestVerschluesseln(t *testing.T) {
	a, err := verschluesseln([]byte("geheimer Schlüssel"))
	ok(t, err)
	b, err := entschluesseln(a)
	ok(t, err)
	will(t, string(b) == "geheimer Schlüssel", string(b))
	if runtime.GOOS == "windows" {
		will(t, !bytes.Contains(a, []byte("geheimer")), "Klartext")
		a[len(a)/2] ^= 1
		_, err = entschluesseln(a)
		will(t, err != nil, "verändert und trotzdem gelesen")
	}
}

// ---- Regeln und Argumente ----

func TestRegeln(t *testing.T) {
	regeln := func(s string) (l []mcRegel) { ok(t, json.Unmarshal([]byte(s), &l)); return }
	win, arm, x86, lin, mac := mcWelt{"windows", "amd64"}, mcWelt{"windows", "arm64"}, mcWelt{"windows", "386"}, mcWelt{"linux", "amd64"}, mcWelt{"darwin", "arm64"}
	for _, f := range []struct {
		r    string
		w    mcWelt
		soll bool
	}{
		{`[]`, win, true},
		{`[{"action":"allow","os":{"name":"windows"}}]`, win, true},
		{`[{"action":"allow","os":{"name":"windows"}}]`, lin, false},
		{`[{"action":"allow","os":{"name":"osx"}}]`, mac, true},
		{`[{"action":"allow"},{"action":"disallow","os":{"name":"osx"}}]`, mac, false},
		{`[{"action":"allow"},{"action":"disallow","os":{"name":"osx"}}]`, lin, true},
		{`[{"action":"allow","os":{"arch":"x86"}}]`, win, false},
		{`[{"action":"allow","os":{"arch":"x86"}}]`, x86, true},
		{`[{"action":"allow","os":{"arch":"x86"}}]`, arm, false},
		{`[{"action":"allow","os":{"name":"windows","versionRange":{"min":"10.0.17134"}}}]`, win, false},
		{`[{"action":"allow","features":{"is_demo_user":true}}]`, win, false},
		{`[{"action":"allow","features":{"da":true}}]`, win, true},
	} {
		will(t, f.w.passt(regeln(f.r), map[string]bool{"da": true}) == f.soll, fmt.Sprint(f))
	}
}

func TestWege(t *testing.T) {
	w, s, err := maven("org.lwjgl:lwjgl:3.4.3:natives-windows")
	ok(t, err)
	will(t, w == "org/lwjgl/lwjgl/3.4.3/lwjgl-3.4.3-natives-windows.jar" && s == "org.lwjgl:lwjgl:natives-windows", w+" "+s)
	w, _, err = maven("net.fabricmc:sponge-mixin:0.17.5+mixin.0.8.7")
	ok(t, err)
	will(t, w == "net/fabricmc/sponge-mixin/0.17.5+mixin.0.8.7/sponge-mixin-0.17.5+mixin.0.8.7.jar", w)
	for _, n := range []string{"", "a:b", "a:b:..", "a:../b:1", "a..b:c:1", "a:b:1:c:d", `a:b\c:1`, "a:b:1@../x"} {
		_, _, err := maven(n)
		will(t, err != nil, "erlaubt: "+n)
	}
	for _, n := range []string{"", ".", "..", "../x", "a/../../x", "/etc/x", `a\..\..\x`, "C:x", "C:/x", "a\x00"} {
		_, err := unter("/tmp/o", n)
		will(t, err != nil, "erlaubt: "+n)
	}
	for u, soll := range map[string]bool{"https://libraries.minecraft.net/x": true, "http://libraries.minecraft.net/x": false, "https://boese.de/x": false,
		"https://libraries.minecraft.net@boese.de/x": false, "https://libraries.minecraft.net.boese.de/": false} {
		x, _ := url.Parse(u)
		will(t, mcErlaubt(x) == soll, u)
	}
}

const testArgumente = `{"game":["--username","${auth_player_name}","--version","${version_name}","--gameDir","${game_directory}","--uuid","${auth_uuid}","--accessToken","${auth_access_token}","--xuid","${auth_xuid}","--clientId","${clientid}",
{"rules":[{"action":"allow","features":{"is_demo_user":true}}],"value":"--demo"},
{"rules":[{"action":"allow","features":{"is_quick_play_singleplayer":true}}],"value":["--quickPlaySingleplayer","${quickPlaySingleplayer}"]},
{"rules":[{"action":"allow","features":{"is_quick_play_multiplayer":true}}],"value":["--quickPlayMultiplayer","${quickPlayMultiplayer}"]}],
"jvm":[{"rules":[{"action":"allow","os":{"name":"windows"}}],"value":"-XX:HeapDumpPath=win"},{"rules":[{"action":"allow","os":{"arch":"x86"}}],"value":["-Xss1M"]},"-Djava.library.path=${natives_directory}/java","-Dminecraft.launcher.brand=${launcher_name}","-cp","${classpath}"]}`

func TestArgumente(t *testing.T) {
	p := neu(t)
	pl := &mcPlan{klassen: []string{"A", "B C"}, log: "L.xml"}
	ok(t, json.Unmarshal([]byte(testArgumente), &pl.vanilla.Arguments))
	ok(t, json.Unmarshal([]byte(`{"id":"fabric-x","type":"release","mainClass":"Knot","arguments":{"game":[],"jvm":["-DFabricMcEmu= net.minecraft.client.main.Main "]}}`), &pl.fabric))
	pl.vanilla.Logging.Client.Argument = "-Dlog4j.configurationFile=${path}"
	zugang := "k." + base64.RawURLEncoding.EncodeToString([]byte(`{"xuid":"2535"}`)) + ".s"
	k := Konto{"Tester", strings.Repeat("a", 32)}
	e := Einstellungen{RAM: 4, Schlau: true}
	l := pl.argumente(p, mcWelt{"windows", "amd64"}, e, k, zugang, Schnellstart{})
	soll := append(strings.Fields(javaArgs(e)), "-XX:HeapDumpPath=win", "-Djava.library.path="+filepath.Join(p.Basis, "minecraft", "natives")+"/java", "-Dminecraft.launcher.brand=SharpnessLauncher", "-cp", "A;B C",
		"-DFabricMcEmu= net.minecraft.client.main.Main ", "-Dlog4j.configurationFile=L.xml", "Knot",
		"--username", "Tester", "--version", "fabric-x", "--gameDir", p.Spiel, "--uuid", k.UUID, "--accessToken", zugang, "--xuid", "2535", "--clientId", "")
	will(t, slices.Equal(l, soll), fmt.Sprintf("%q", l))
	l = pl.argumente(p, mcWelt{"linux", "amd64"}, e, k, "${classpath}", Schnellstart{Server: "mc.beispiel.de:25566"})
	will(t, slices.Contains(l, "A:B C") && !slices.Contains(l, "-XX:HeapDumpPath=win") && slices.Contains(l, "${classpath}"), fmt.Sprintf("%q", l))
	will(t, slices.Equal(l[len(l)-2:], []string{"--quickPlayMultiplayer", "mc.beispiel.de:25566"}), fmt.Sprintf("%q", l))
	will(t, slices.Contains(pl.argumente(p, mcWelt{"windows", "386"}, e, k, "z", Schnellstart{}), "-Xss1M"), "x86")

	os.MkdirAll(filepath.Join(p.Spiel, "saves", "Meine Welt"), 0o755)
	for s, gut := range map[Schnellstart]bool{{}: true, {Server: "a.de"}: true, {Server: "1.2.3.4:25565"}: true, {Server: "[::1]:25565"}: true, {Welt: "Meine Welt"}: true,
		{Server: "--demo"}: false, {Server: "a.de:99999"}: false, {Server: "a b"}: false, {Server: "a.de", Welt: "Meine Welt"}: false, {Welt: "../x"}: false, {Welt: "fehlt"}: false} {
		will(t, (s.pruefen(p) == nil) == gut, fmt.Sprintf("%+v", s))
	}
}

type merker struct{ bytes.Buffer }

func (*merker) Close() error { return nil }

func TestOhneZugang(t *testing.T) {
	geheim := "eyJabc.eyJdef.sig-123"
	text := "Start " + geheim + " Mitte eyJ " + geheim + geheim + " Ende eyJabc"
	for n := 1; n < len(text); n++ {
		m := &merker{}
		o := &ohneZugang{ziel: m, geheim: []byte(geheim)}
		for b := []byte(text); len(b) > 0; b = b[min(n, len(b)):] {
			k, err := o.Write(b[:min(n, len(b))])
			will(t, err == nil && k == min(n, len(b)), "Write")
		}
		o.zu()
		will(t, m.String() == "Start <geheim> Mitte eyJ <geheim><geheim> Ende eyJabc", fmt.Sprintf("%d: %s", n, m.String()))
	}
}

// ---- Laden mit nachgebautem Mojang ----

func falschesMojang(t *testing.T) (treffer *atomic.Int32, dateien map[string][]byte) {
	treffer, dateien = &atomic.Int32{}, map[string][]byte{}
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, da := dateien[r.URL.Path]
		if !da {
			w.WriteHeader(404)
			return
		}
		treffer.Add(1)
		w.Write(b)
	}))
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	rein := func(weg string, b []byte) string {
		dateien[weg] = b
		return fmt.Sprintf(`"sha1":"%s","size":%d,"url":"%s%s"`, sha1Hex(b), len(b), s.URL, weg)
	}
	ton := []byte("ein Ton")
	h := sha1Hex(ton)
	rein("/o/"+h[:2]+"/"+h, ton)
	w := mcWeltHier()
	java := fmt.Sprintf(`{"files":{"bin":{"type":"directory"},%q:{"type":"file","executable":true,"downloads":{"raw":{%s}}},"legal/a":{"type":"file","downloads":{"raw":{%s}}},"legal/b":{"type":"link","target":"a"}}}`,
		w.javaDatei(), rein("/java", []byte("#!/bin/sh\necho \"$@\"\nexit 3\n")), rein("/legal", []byte("x")))
	rein("/alle.json", []byte(fmt.Sprintf(`{%q:{"java-test":[{"manifest":{%s}}]}}`, w.javaName(), rein("/java.json", []byte(java)))))
	version := fmt.Sprintf(`{"id":%q,"type":"release","mainClass":"M","assetIndex":{"id":"36",%s},"javaVersion":{"component":"java-test"},"downloads":{"client":{%s}},
"logging":{"client":{"argument":"-Dl=${path}","file":{"id":"c.xml",%s}}},"arguments":%s,
"libraries":[{"name":"a:b:1","downloads":{"artifact":{"path":"a/b/1/b-1.jar",%s}}},{"name":"a:doppelt:1","downloads":{"artifact":{"path":"a/doppelt/1/doppelt-1.jar",%s}}},{"name":"a:nie:1","rules":[{"action":"allow","os":{"name":"osx"}}],"downloads":{"artifact":{"path":"a/nie/1/nie-1.jar","sha1":"","url":""}}}]}`,
		mcVersion, rein("/36.json", []byte(fmt.Sprintf(`{"objects":{"x":{"hash":%q,"size":%d},"y":{"hash":%q,"size":%d}}}`, h, len(ton), h, len(ton)))), rein("/client.jar", []byte("client")),
		rein("/c.xml", []byte("<x/>")), testArgumente, rein("/b.jar", []byte("b")), rein("/d1.jar", []byte("alt")))
	rein("/versionen.json", []byte(fmt.Sprintf(`{"versions":[{"id":"1"},{"id":%q,%s}]}`, mcVersion, rein("/v.json", []byte(version)))))
	rein("/maven/a/doppelt/2/doppelt-2.jar", []byte("neu"))
	dateien["/maven/a/doppelt/2/doppelt-2.jar.sha1"] = []byte(sha1Hex([]byte("neu")) + "\n")
	dateien["/v2/versions/loader/"+mcVersion] = []byte(`[{"loader":{"version":"9.9.9","stable":true}}]`)
	dateien["/v2/versions/loader/"+mcVersion+"/9.9.9/profile/json"] = []byte(fmt.Sprintf(`{"id":%q,"inheritsFrom":%q,"type":"release","mainClass":"Knot","arguments":{"game":[],"jvm":["-DF= x "]},"libraries":[{"name":"a:doppelt:2","url":"%s/maven/"}]}`, profilName("9.9.9"), mcVersion, s.URL))
	tauschen(t, &mcVersionen, s.URL+"/versionen.json")
	tauschen(t, &mcJava, s.URL+"/alle.json")
	tauschen(t, &mcObjekte, s.URL+"/o")
	tauschen(t, &fabricMeta, s.URL)
	tauschen(t, &mcHosts, map[string]bool{u.Host: true})
	tauschen(t, &netz, s.Client())
	c := *s.Client()
	c.CheckRedirect = mcNetz.CheckRedirect
	tauschen(t, &mcNetz, &c)
	tauschen(t, &ladePause, time.Millisecond)
	return
}

func TestDirektLaden(t *testing.T) {
	p, ctx := neu(t), context.Background()
	treffer, dateien := falschesMojang(t)
	e := p.laden()
	letzte := 0
	pl, err := p.direktLaden(ctx, &e, func(_ string, teil, von int) {
		will(t, teil <= von, "Fortschritt")
		letzte++
	})
	ok(t, err)
	wurzel := p.direktOrdner()
	lib := func(x string) string { return filepath.Join(wurzel, "libraries", filepath.FromSlash(x)) }
	will(t, slices.Equal(pl.klassen, []string{lib("a/doppelt/2/doppelt-2.jar"), lib("a/b/1/b-1.jar"), filepath.Join(wurzel, "versions", mcVersion, mcVersion+".jar")}), fmt.Sprint(pl.klassen))
	will(t, letzte > 0 && e.Loader == "9.9.9" && datei(pl.java) && datei(pl.log), "Dateien fehlen")
	b, fertig := p.direktDa(e)
	will(t, fertig && b > 100, "direktDa")
	will(t, !ordner(filepath.Join(p.Minecraft, "versions")), ".minecraft angefasst")

	// nochmal: nur Versionsliste und Java-Liste kommen neu
	vor := treffer.Load()
	_, err = p.direktLaden(ctx, &e, nil)
	ok(t, err)
	will(t, treffer.Load()-vor == 2, fmt.Sprint(treffer.Load()-vor))
	// gleich große, aber kaputte Datei wird ersetzt
	ok(t, os.WriteFile(pl.klassen[1], []byte("X"), 0o644))
	vor = treffer.Load()
	_, err = p.direktLaden(ctx, &e, nil)
	ok(t, err)
	n, _ := os.ReadFile(pl.klassen[1])
	will(t, string(n) == "b" && treffer.Load()-vor == 3, "nicht repariert")
	// ohne Internet reicht, was da ist
	liste := dateien["/versionen.json"]
	delete(dateien, "/versionen.json")
	_, err = p.direktLaden(ctx, &e, nil)
	ok(t, err)
	dateien["/versionen.json"] = liste
	// kaputter Download bleibt nie liegen
	dateien["/b.jar"] = []byte("Z")
	os.Remove(pl.klassen[1])
	_, err = p.direktLaden(ctx, &e, nil)
	will(t, err == errKaputt && !datei(pl.klassen[1]) && !datei(pl.klassen[1]+".teil"), fmt.Sprint(err))
	// fremder Server
	dateien["/versionen.json"] = []byte(fmt.Sprintf(`{"versions":[{"id":%q,"sha1":"%s","url":"https://boese.de/x"}]}`, mcVersion, strings.Repeat("0", 40)))
	_, err = p.direktLaden(ctx, &e, nil)
	will(t, err == errFremd, fmt.Sprint(err))
}

func TestStartenUndCode(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("das Test-Java ist ein Shell-Skript")
	}
	p := neu(t)
	falschesMojang(t)
	e := p.laden()
	pl, err := p.direktLaden(context.Background(), &e, nil)
	ok(t, err)
	k := Konto{"Tester", strings.Repeat("a", 32)}
	_, err = p.starten(pl, e, Konto{}, "x", Schnellstart{})
	will(t, err == errNichtAngemeldt, "ohne Konto")
	_, err = p.starten(pl, e, k, "", Schnellstart{})
	will(t, err == errNichtAngemeldt, "ohne Zugang")
	l, err := p.starten(pl, e, k, "SEHRGEHEIM", Schnellstart{})
	ok(t, err)
	code, dauer := l.Warten()
	b, _ := os.ReadFile(filepath.Join(p.Spiel, "logs", "start.log"))
	will(t, code == 3 && dauer > 0 && strings.Contains(string(b), "--accessToken <geheim>") && !strings.Contains(string(b), "SEHRGEHEIM"), string(b))
}

// ---- echt, nur von Hand: SHARPNESS_ECHT=<Ordner> xvfb-run -a go test -run TestEcht -v -timeout 30m ----
// Lädt wirklich alles und startet das Spiel mit einem ausgedachten Konto, das es nur hier im Test gibt.

func TestEcht(t *testing.T) {
	heim := os.Getenv("SHARPNESS_ECHT")
	if heim == "" {
		t.Skip("nur von Hand")
	}
	t.Setenv("SHARPNESS_BASIS", heim)
	p := standardPfade()
	e := p.laden()
	e.RAM = 3
	start, zuletzt := time.Now(), time.Time{}
	pl, err := p.direktLaden(context.Background(), &e, func(s string, teil, von int) {
		if time.Since(zuletzt) > 5*time.Second {
			zuletzt = time.Now()
			t.Logf("%s %d/%d", s, teil, von)
		}
	})
	ok(t, err)
	t.Logf("geladen in %s, %d Dateien", time.Since(start), len(pl.ladungen))
	start = time.Now()
	pl, err = p.direktLaden(context.Background(), &e, nil)
	ok(t, err)
	b, fertig := p.direktDa(e)
	t.Logf("nochmal geprüft in %s, %d MB, fertig %v", time.Since(start), b>>20, fertig)
	for _, w := range []mcWelt{{"windows", "amd64"}, {"windows", "arm64"}, {"darwin", "arm64"}} { // nur planen
		x, err := p.direktPlan(context.Background(), &e, w)
		ok(t, err)
		a := x.argumente(p, w, e, Konto{"Tester", strings.Repeat("0", 32)}, strings.Repeat("x", 2500), Schnellstart{})
		t.Logf("%v: %d Dateien, Java %s, Befehlszeile %d Zeichen", w, len(x.ladungen), filepath.Base(x.java), len(strings.Join(a, " ")))
	}
	if os.Getenv("DISPLAY") == "" {
		t.Skip("kein Bildschirm")
	}
	log := filepath.Join(p.Spiel, "logs", "latest.log")
	os.Remove(log) // nicht auf ein altes Log hereinfallen
	const zugang = "ausgedachter-zugang-nur-fuer-den-test"
	l, err := p.starten(pl, e, Konto{"Tester", "00000000000040008000000000000001"}, zugang, Schnellstart{})
	ok(t, err)
	defer func() { l.Cmd.Process.Kill(); l.Warten() }()
	da := false
	for ende := time.Now().Add(6 * time.Minute); time.Now().Before(ende) && !da; time.Sleep(time.Second) {
		select {
		case <-l.Ende:
			c, d := l.Warten()
			b, _ := os.ReadFile(filepath.Join(p.Spiel, "logs", "start.log"))
			t.Fatalf("Spiel zu früh aus: Code %d nach %s\n%s", c, d, b[max(0, len(b)-6000):])
		default:
		}
		b, _ := os.ReadFile(log)
		da = bytes.Contains(b, []byte("Sound engine started")) && bytes.Contains(b, []byte("Created: "))
	}
	time.Sleep(20 * time.Second)
	if z := os.Getenv("SHARPNESS_FOTO"); z != "" {
		out, err := exec.Command("import", "-window", "root", z).CombinedOutput()
		t.Logf("Foto: %v %s", err, out)
	}
	b2, _ := os.ReadFile(log)
	t.Logf("%s", b2)
	will(t, da, "Titelbild kam nicht")
	b2, _ = os.ReadFile(filepath.Join(p.Spiel, "logs", "start.log"))
	will(t, len(b2) > 0 && !bytes.Contains(b2, []byte(zugang)), "start.log")
}
