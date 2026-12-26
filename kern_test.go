package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func zipMit(m map[string]string) []byte {
	var b bytes.Buffer
	z := zip.NewWriter(&b)
	for n, s := range m {
		w, _ := z.Create(n)
		w.Write([]byte(s))
	}
	z.Close()
	return b.Bytes()
}
func jar(id, v string) []byte {
	return zipMit(map[string]string{"fabric.mod.json": `{"schemaVersion":1,"id":"` + id + `","version":"` + v + `","name":"` + id + "\",\"description\":\"a\nb\"}"})
}
func neu(t *testing.T) Pfade {
	t.Setenv("SHARPNESS_BASIS", t.TempDir())
	p := standardPfade()
	os.MkdirAll(p.Minecraft, 0o755)
	os.WriteFile(filepath.Join(p.Minecraft, "launcher_profiles.json"), []byte(`{"profiles":{"alt":{"name":"Mein Profil","x":1}},"settings":{"keepLauncherOpen":true},"version":3}`), 0o644)
	return p
}
func ok(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func will(t *testing.T, b bool, s string) {
	t.Helper()
	if !b {
		t.Fatal(s)
	}
}

// nachgebautes Modrinth + Fabric
func falschesNetz(t *testing.T, kaputt bool) {
	mux := http.NewServeMux()
	s := httptest.NewTLSServer(mux)
	host := strings.TrimPrefix(s.URL, "https://")
	version := func(id string, dep string) string {
		b := jar(id, "1")
		h := sha512.Sum512(b)
		x := hex.EncodeToString(h[:])
		if kaputt {
			x = "00" + x[2:]
		}
		mux.HandleFunc("/datei/"+id+".jar", func(w http.ResponseWriter, r *http.Request) { w.Write(b) })
		return fmt.Sprintf(`[{"id":"v%s","project_id":"P%s","version_type":"release","files":[{"url":"https://%s/datei/%s.jar","filename":"%s-1.jar","primary":true,"hashes":{"sha512":"%s"}}],"dependencies":[%s]}]`, id, id, host, id, id, x, dep)
	}
	a, b := version("aaa", `{"project_id":"Pbbb","dependency_type":"required"},{"project_id":"Pweg","dependency_type":"optional"}`), version("bbb", `{"project_id":"Paaa","dependency_type":"required"}`)
	for _, n := range []string{"aaa", "Paaa"} {
		mux.HandleFunc("/v2/project/"+n+"/version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, a) })
	}
	mux.HandleFunc("/v2/project/Pbbb/version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, b) })
	c := version("ccc", `{"project_id":"leer","dependency_type":"required"}`)
	mux.HandleFunc("/v2/project/ccc/version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, c) })
	mux.HandleFunc("/v2/project/leer/version", func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("/v2/versions/loader/"+mcVersion, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"loader":{"version":"0.21.0-beta","stable":false}},{"loader":{"version":"0.20.1","stable":true}}]`)
	})
	mux.HandleFunc("/v2/versions/loader/"+mcVersion+"/0.20.1/profile/json", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"id":"fabric-loader-0.20.1-`+mcVersion+`","inheritsFrom":"`+mcVersion+`","mainClass":"x"}`)
	})
	a1, a2, a3, a4 := fabricMeta, modrinthAPI, modrinthCDN, netz
	fabricMeta, modrinthAPI, modrinthCDN, netz = s.URL, s.URL, host, s.Client()
	t.Cleanup(func() { fabricMeta, modrinthAPI, modrinthCDN, netz = a1, a2, a3, a4; s.Close() })
}

func TestEinrichtenUndSpielen(t *testing.T) {
	p := neu(t)
	falschesNetz(t, false)
	merk := filepath.Join(t.TempDir(), "gestartet")
	t.Setenv("SHARPNESS_MCLAUNCHER", "touch "+merk)
	a := &App{p: p}
	ok(t, a.einrichten(context.Background(), []string{"aaa", "leer", "ccc"}))
	l := p.modListe()
	will(t, l[1].Slug == "aaa", "Slug fehlt")
	will(t, len(l) == 3 && l[0].Eigen && l[1].ID == "aaa" && l[2].ID == "bbb", fmt.Sprint("Mods: ", len(l)))
	will(t, len(a.stand().Hinweis) == 2 && strings.Contains(a.stand().Hinweis[1], "nötig") && strings.Contains(a.stand().Hinweis[0], "noch nicht"), "Hinweis fehlt")
	will(t, p.packListe()[0].An && p.packListe()[0].Datei == "SHARPNESS 16x.zip", "Pack nicht an")
	ok(t, a.spielen(context.Background()))
	time.Sleep(200 * time.Millisecond)
	will(t, datei(merk), "Launcher nicht gestartet")
	b, _ := os.ReadFile(p.profilDateien()[0])
	var d struct {
		Profiles map[string]map[string]any
		Settings map[string]any
		Version  int
	}
	ok(t, json.Unmarshal(b, &d))
	s := d.Profiles[profilID]
	will(t, d.Profiles["alt"]["name"] == "Mein Profil" && d.Settings["keepLauncherOpen"] == true && d.Version == 3, "fremde Daten verändert")
	will(t, s["gameDir"] == p.Spiel && s["lastVersionId"] == "fabric-loader-0.20.1-"+mcVersion && strings.Contains(s["javaArgs"].(string), "-Xmx6G"), fmt.Sprint(s))
	will(t, datei(p.profilDateien()[0]+".vor-sharpness"), "keine Sicherung")
	// offener Launcher: ohne Änderung ok, mit Änderung Stopp
	t.Setenv("SHARPNESS_LAEUFT", "1")
	ok(t, a.spielen(context.Background()))
	e := p.laden()
	e.RAM = 3
	ok(t, p.sichern(e))
	will(t, a.spielen(context.Background()) == errLaeuft, "hätte stoppen müssen")
	// ausgeschaltete eigene Mod bleibt aus, gelöschte bleibt weg
	ok(t, p.modSchalten("Sharpness-Mod.jar", false))
	e = p.laden()
	ok(t, p.eigenes(&e))
	will(t, !p.modListe()[0].An, "Mod wieder an")
	ok(t, p.modWeg("Sharpness-Mod.jar"))
	ok(t, p.eigenes(&e))
	will(t, len(p.modListe()) == 2, "Mod wieder da")
}

func TestKaputterDownload(t *testing.T) {
	p := neu(t)
	falschesNetz(t, true)
	will(t, p.modLaden(context.Background(), "aaa") != nil && len(p.modListe()) == 0, "falsche Prüfsumme angenommen")
	_, err := holeMod(context.Background(), "https://example.com/x.jar", "")
	will(t, err != nil, "fremder Server erlaubt")
}

func TestKaputtesProfilBleibt(t *testing.T) {
	p := neu(t)
	f := p.profilDateien()[0]
	os.WriteFile(f, []byte("{halb"), 0o644)
	will(t, p.profil(Einstellungen{Loader: "1", RAM: 4}, false) != nil, "kaputte Datei überschrieben")
	b, _ := os.ReadFile(f)
	will(t, string(b) == "{halb", "kaputte Datei verändert")
}

func TestModsUndPacks(t *testing.T) {
	p := neu(t)
	_, err := p.modRein("x-1.jar", jar("x", "1"))
	ok(t, err)
	ok(t, p.modSchalten("x-1.jar", false))
	_, err = p.modRein("x-2.jar", jar("x", "2"))
	ok(t, err)
	l := p.modListe()
	will(t, len(l) == 1 && l[0].Version == "2" && !l[0].An, "alte Version nicht ersetzt")
	k, _ := os.ReadDir(p.papierkorb())
	will(t, len(k) == 1, "alte Version nicht im Papierkorb")
	for _, n := range []string{"../x.jar", `..\x.jar`, "C:x.jar", "", "x.zip", ".x.jar"} {
		_, err := p.modRein(n, jar("y", "1"))
		will(t, err != nil, "Name erlaubt: "+n)
		will(t, p.modWeg(n) != nil, "Löschen erlaubt: "+n)
	}
	pk := zipMit(map[string]string{"pack.mcmeta": `{"pack":{"description":[{"text":"§aGrün"}," & mehr"]}}`})
	for _, n := range []string{"A.zip", "B & C.zip"} {
		ok(t, p.packRein(n, pk))
		ok(t, p.packAn(n))
	}
	will(t, p.optLesen()["resourcePacks"] == `["vanilla","file/A.zip","file/B & C.zip"]`, p.optLesen()["resourcePacks"])
	will(t, p.packListe()[0].Text == "Grün & mehr", p.packListe()[0].Text)
	ok(t, p.packReihe([]string{"A.zip", "B & C.zip"}))
	will(t, p.packListe()[0].Datei == "A.zip", "Reihenfolge")
	will(t, p.packReihe([]string{"gibtsnicht.zip"}) != nil, "unbekanntes Pack")
	ok(t, p.packWeg("A.zip"))
	will(t, p.optLesen()["resourcePacks"] == `["vanilla","file/B & C.zip"]`, "Pack noch drin")
}

func TestTweaks(t *testing.T) {
	p := neu(t)
	os.MkdirAll(p.Spiel, 0o755)
	os.WriteFile(p.optionen(), []byte("version:5141\r\nmaxFps:60\r\nkey_key.jump:key.keyboard.space\r\nlang:de_de\r\n"), 0o644)
	ok(t, p.tweaksSetzen(map[string]string{"maxFps": "260", "renderClouds": "false", "fov": "0.25"}))
	b, _ := os.ReadFile(p.optionen())
	will(t, string(b) == "version:5141\nmaxFps:260\nkey_key.jump:key.keyboard.space\nlang:de_de\nfov:0.25\ngraphicsPreset:\"custom\"\nrenderClouds:\"false\"\n", string(b))
	for k, v := range map[string]string{"maxFps": "9999", "lang": "x", "fov": "NaN", "bobView": "1\nlang:x"} {
		will(t, p.tweaksSetzen(map[string]string{k: v}) != nil, "erlaubt: "+k)
	}
	ok(t, p.setSetzen(map[string]any{"fluegel": false, "pop": 9.0}))
	ok(t, p.setSetzen(map[string]any{"feuer": 0.0}))
	will(t, p.setLesen()["feuer"] == .1, "Low Fire hat eine Grenze")
	ok(t, p.setSetzen(map[string]any{"fklaenge": 99.0, "fkdicke": 2.6, "hand": 0.1, "fk": true}))
	will(t, p.setLesen()["fklaenge"] == 12.0 && p.setLesen()["fkdicke"] == 3.0 && p.setLesen()["hand"] == .4 && p.setLesen()["fk"] == true, "Fadenkreuz und Hand")
	ok(t, p.tweaksSetzen(map[string]string{"inactivityFpsLimit": "minimized", "modelPart_cape": "false"}))
	will(t, p.optLesen()["inactivityFpsLimit"] == `"minimized"` && p.tweaksSetzen(map[string]string{"inactivityFpsLimit": "x"}) != nil, "FPS sparen")
	will(t, p.setLesen()["fluegel"] == false && p.setLesen()["pop"] == 1.2 && p.setSetzen(map[string]any{"fluegel": "x"}) != nil, "Set")
	os.WriteFile(filepath.Join(p.Minecraft, "options.txt"), []byte("version:5141\nresourcePacks:[\"file/alt.zip\"]\nkey_key.jump:key.mouse.5\n"), 0o644)
	n, err := p.uebernehmen(map[string]bool{"optionen": true})
	ok(t, err)
	will(t, n == 1 && p.optLesen()["key_key.jump"] == "key.mouse.5" && p.optLesen()["resourcePacks"] == `["vanilla"]`, fmt.Sprint(p.optLesen()))
}

func TestModi(t *testing.T) {
	p := neu(t)
	os.MkdirAll(p.Spiel, 0o755)
	os.WriteFile(p.optionen(), []byte("version:5141\nrenderDistance:14\nfov:0.25\nrenderClouds:\"fast\"\n"), 0o644)
	ok(t, p.setSetzen(map[string]any{"feuer": .7, "fkfarbe": 5.0, "fluegelform": "daemon"}))
	will(t, p.modusJetzt() == "eigen" && p.modusSetzen("eigen") == nil && p.modusSetzen("gibtsnicht") != nil, "Anfang")
	_, l := modusListe()
	will(t, len(l) == 6, "Liste")
	for _, m := range append(l, l[0]) {
		ok(t, p.modusSetzen(m.ID))
		will(t, p.modusJetzt() == m.ID, m.ID+" ist nicht "+p.modusJetzt())
		for k, v := range m.Opt {
			will(t, strings.Trim(p.optLesen()[k], `"`) == v, m.ID+" "+k)
		}
	}
	ok(t, p.modusSetzen("ueberleben"))
	will(t, p.optLesen()["renderDistance"] == "14" && p.optLesen()["renderClouds"] == `"fast"` && p.setLesen()["fluegelform"] == "daemon", "eigene Optionen kommen zurück")
	ok(t, p.modusSetzen("eigen"))
	will(t, p.modusJetzt() == "eigen" && p.setLesen()["feuer"] == .7 && p.setLesen()["fkfarbe"] == 5.0 && p.optLesen()["fov"] == "0.25", "eigener Stand")
	z, err := zip.OpenReader("daten/Sharpness-Mod.jar")
	ok(t, err)
	defer z.Close()
	f, err := z.Open("assets/sharpness/modi.json")
	ok(t, err)
	a, _ := io.ReadAll(f)
	b, _ := ui.ReadFile("ui/modi.json")
	will(t, bytes.Equal(a, b), "Mod und Launcher haben verschiedene Modi")
}

func TestZugang(t *testing.T) {
	a := &App{p: neu(t), token: "geheim", host: "127.0.0.1:5"}
	frag := func(host, origin, tok string) int {
		r := httptest.NewRequest("GET", "http://"+host+"/api/zustand", nil)
		r.Header.Set("X-Token", tok)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		return w.Code
	}
	will(t, frag("127.0.0.1:5", "", "geheim") == 200, "eigener Zugang")
	will(t, frag("127.0.0.1:5", "", "falsch") == 403 && frag("127.0.0.1:5", "", "") == 403, "ohne Schlüssel")
	will(t, frag("boese.de", "", "geheim") == 403 && frag("127.0.0.1:5", "https://boese.de", "geheim") == 403, "fremde Seite")
}
