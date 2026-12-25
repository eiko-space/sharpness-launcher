package main

import (
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/base64"
	"encoding/binary"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSpielzeit(t *testing.T) {
	p := neu(t)
	d := filepath.Join(p.Spiel, "logs")
	os.MkdirAll(d, 0o755)
	g := func(n, s string) {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		w.Write([]byte(s))
		w.Close()
		os.WriteFile(filepath.Join(d, n), b.Bytes(), 0o644)
	}
	g("2026-12-23-1.log.gz", "[22:00:00] [x]: a\n  mehr\n[01:00:00] [x]: b\n")
	g("2026-12-01-1.log.gz", "[10:00:00] [x]: a\n[13:30:00] [x]: b\n")
	g("debug-1.log.gz", "[10:00:00] a\n[23:00:00] b\n")
	j := time.Date(2026, 12, 24, 12, 0, 0, 0, time.Local)
	s := p.spielzeit(j)
	will(t, s.Gesamt == 6*3600+1800 && s.Woche[5] == 3*3600 && s.Rang == 2 && s.Bis == 20*3600, "Zeit falsch")
	os.Remove(filepath.Join(d, "2026-12-01-1.log.gz"))
	will(t, p.spielzeit(j).Gesamt == s.Gesamt, "alte Zeit vergessen")
}

func TestServer(t *testing.T) {
	p := neu(t)
	var b bytes.Buffer
	str := func(s string) { binary.Write(&b, binary.BigEndian, uint16(len(s))); b.WriteString(s) }
	b.WriteByte(10)
	str("")
	b.WriteByte(9)
	str("servers")
	b.WriteByte(10)
	binary.Write(&b, binary.BigEndian, int32(2))
	for _, h := range []byte{0, 1} {
		b.WriteByte(8)
		str("name")
		str("Mein Server")
		b.WriteByte(8)
		str("ip")
		str("mc.example.net")
		b.WriteByte(1)
		str("hidden")
		b.WriteByte(h)
		b.WriteByte(0)
	}
	b.WriteByte(0)
	os.MkdirAll(p.Spiel, 0o755)
	f := filepath.Join(p.Spiel, "servers.dat")
	os.WriteFile(f, b.Bytes(), 0o644)
	l := p.server()
	will(t, len(l) == 1 && l[0].Adresse == "mc.example.net", "Serverliste")
	for i := range b.Bytes() {
		os.WriteFile(f, b.Bytes()[:i], 0o644)
		p.server() // darf nie abstürzen
	}
	h, _ := net.Listen("tcp", "127.0.0.1:0")
	defer h.Close()
	go func() {
		c, _ := h.Accept()
		c.Read(make([]byte, 200))
		s := `{"players":{"online":42,"max":100}}`
		var x, y bytes.Buffer
		varint(&x, 0)
		varint(&x, len(s))
		x.WriteString(s)
		varint(&y, x.Len())
		y.Write(x.Bytes())
		c.Write(y.Bytes())
		c.Close()
	}()
	s := fragServer(context.Background(), h.Addr().String())
	will(t, s.An && s.Spieler == 42 && s.Platz == 100, "Server-Antwort")
	will(t, !fragServer(context.Background(), "127.0.0.1:1").An, "toter Server")
}

func TestThemenUndFarbe(t *testing.T) {
	p := neu(t)
	e := p.laden()
	ok(t, p.eigenes(&e))
	still := func(string, int, int) {}
	ok(t, p.packRein("fremd.zip", zipMit(map[string]string{"pack.mcmeta": "{}"})))
	ok(t, p.packAn("fremd.zip"))
	inhalt := func(n string) map[string]uint32 {
		z, err := zip.OpenReader(filepath.Join(p.packs(), n))
		ok(t, err)
		defer z.Close()
		r := map[string]uint32{}
		for _, f := range z.File {
			_, doppelt := r[f.Name]
			will(t, !doppelt, "doppelt "+f.Name)
			r[f.Name] = f.CRC32
		}
		return r
	}
	alle := map[string]map[string]uint32{}
	for _, x := range themen() {
		ok(t, p.themaAn(x.ID, &e, still))
		alle[x.ID] = inhalt(themaDatei(x))
		an := []string{}
		for _, k := range p.packListe() {
			if k.An && k.Datei != farbPack {
				an = append(an, k.Datei)
			}
		}
		will(t, len(an) == 2 && an[0] == themaDatei(x) && an[1] == "fremd.zip", strings.Join(an, ", "))
		will(t, (x.Set != "violett") == datei(filepath.Join(p.packs(), farbPack)), "Farbe "+x.ID)
	}
	schwert := "assets/minecraft/textures/item/netherite_sword.png"
	tnt := "assets/minecraft/textures/block/tnt_side.png"
	will(t, teilVon(schwert) == "schwerter" && teilVon(tnt) == "tnt" && alle["weihnachten"][schwert] != alle["sharpness"][schwert], "Teile")
	ok(t, p.mischen("Mix", "sharpness", map[string]string{"schwerter": "weihnachten"}))
	m := inhalt("Eigenes Mix.zip")
	will(t, m[schwert] == alle["weihnachten"][schwert] && m[tnt] == alle["sharpness"][tnt], "Mischung")
	will(t, len(p.mischungen()) == 1 && p.mischen("../x", "sharpness", nil) != nil && p.mischen("a", "gibtsnicht", nil) != nil, "Prüfung")
	ok(t, p.faerben("violett", ""))
	will(t, !datei(filepath.Join(p.packs(), farbPack)), "Farbe zurück")
	ok(t, p.setSetzen(map[string]any{"fluegelfarbe": "gold"}))
	ok(t, p.themaAn("sharpness", &e, still))
	will(t, p.setLesen()["fluegelfarbe"] == "", "Farbe aus dem Spiel bleibt hängen")
	will(t, p.setSetzen(map[string]any{"fluegelform": "quatsch"}) != nil, "falsches Design geht durch")
	ok(t, p.themaAn("halloween", &e, still))
	will(t, p.setLesen()["fluegelform"] == "phoenix", "Thema bringt sein Design nicht mit")
	ok(t, p.themaAn("sharpness", &e, still))
	will(t, p.setLesen()["fluegelform"] == "kristall" && len(formen) == len(farben), "Design passt nicht zur Farbe")
	r, g, b := drehe(131, 71, 245, -55, 1, 1)
	will(t, b > 200 && g > r, "Eis ist nicht blau")
	r, g, b = drehe(200, 150, 120, -55, 1, 1)
	will(t, r == 200 && g == 150 && b == 120, "Haut gefärbt")
}

func TestSkinUndUmhang(t *testing.T) {
	p := neu(t)
	b, _ := daten.ReadFile("daten/Sharpness_Skin_breit.png")
	n, err := p.skinRein("Test", "data:image/png;base64,"+base64.StdEncoding.EncodeToString(b), []byte(`{"a":1}`))
	ok(t, err)
	l := p.skinListe()
	will(t, len(l) == 1 && l[0].Eigen && string(l[0].Rezept) == `{"a":1}`, "Skin")
	_, err = p.skinRein("Test", "data:image/png;base64,bml4", nil)
	will(t, err != nil && p.skinWeg("Sharpness_Skin_breit.png") != nil, "Prüfung")
	ok(t, p.skinWeg(n))
	will(t, p.umhangSetzen("../main", "eis") != nil, "Umhang-Weg")
	ok(t, p.umhangSetzen("", "eis"))
}

func TestCapeZumThema(t *testing.T) { // jedes Thema bringt sein Cape mit, und jedes Cape gibt es wirklich
	p, e, still := neu(t), Einstellungen{Farbe: "violett"}, func(string, int, int) {}
	ok(t, p.themaAn("halloween", &e, still))
	will(t, datei(p.umhangLicht()), "Leuchtkarte zum Cape")
	b, err := os.ReadFile(p.umhangDatei())
	ok(t, err)
	roh, _ := ui.ReadFile("ui/umhang/kuerbis.png")
	will(t, e.Umhang == "kuerbis" && len(b) > 500 && len(roh) > 500, "Cape zu Halloween")
	ok(t, p.themaAn("sharpness", &e, still))
	will(t, e.Umhang == "" && !datei(p.umhangDatei()) && !datei(p.umhangLicht()), "Cape zum Sharpness-Thema")
	for f, form := range formen {
		_, err := ui.ReadFile("ui/umhang/" + capeZu(f) + ".png")
		will(t, form == "kristall" && capeZu(f) == "" || err == nil && capeZu(f) != "", f)
	}
	for _, c := range []string{"drache", "dornenherz", "mond", "kuerbis", "schneeflocke", "klinge"} { // die gab es schon in Version 3
		ok(t, p.umhangSetzen(c, "eis"))
	}
}

func TestLoadoutWeltShader(t *testing.T) {
	p := neu(t)
	for _, n := range []string{"a", "b"} {
		_, err := p.modRein(n+"-1.jar", jar(n, "1"))
		ok(t, err)
	}
	ok(t, p.modSchalten("b-1.jar", false))
	ok(t, p.loadoutMerken("PvP"))
	ok(t, p.modSchalten("b-1.jar", true))
	_, err := p.modRein("a-2.jar", jar("a", "2")) // Update zwischendurch
	ok(t, err)
	ok(t, p.modSchalten("a-2.jar", false))
	ok(t, p.loadoutAn("PvP"))
	l := p.modListe()
	will(t, l[0].An && !l[1].An, "Loadout")
	w := filepath.Join(p.Spiel, "saves", "Meine Welt")
	os.MkdirAll(filepath.Join(w, "region"), 0o755)
	os.WriteFile(filepath.Join(w, "level.dat"), []byte("x"), 0o644)
	os.WriteFile(filepath.Join(w, "region", "r"), []byte("yy"), 0o644)
	will(t, len(p.welten()) == 1, "Welt")
	ok(t, p.weltSichern("Meine Welt"))
	g, _ := filepath.Glob(filepath.Join(p.Basis, "sicherungen", "*.zip"))
	z, err := zip.OpenReader(g[0])
	ok(t, err)
	will(t, len(z.File) == 2 && z.File[0].Name == "Meine Welt/level.dat", "Sicherung")
	z.Close()
	will(t, p.weltSichern("../x") != nil, "fremder Ordner")
	ok(t, p.shaderRein("s.zip", zipMit(map[string]string{"shaders/a.fsh": "x"})))
	ok(t, p.shaderAn("s.zip"))
	will(t, p.shader()[0].An, "Shader an")
	ok(t, p.shaderAn(""))
	will(t, !p.shader()[0].An && p.shaderRein("t.zip", zipMit(map[string]string{"x": ""})) != nil, "Shader aus")
}

func TestSpielerErkennen(t *testing.T) {
	p := neu(t)
	will(t, p.spielerErkennen() == nil, "niemand da")
	os.WriteFile(filepath.Join(p.Minecraft, "launcher_accounts.json"), []byte(`{"accounts":{"k":{"accessToken":"geheim","minecraftProfile":{"id":"abc","name":"Tester"}}},"activeAccountLocalId":"k"}`), 0o644)
	s := p.spielerErkennen()
	will(t, s != nil && s.Name == "Tester" && s.UUID == "abc", "Name")
}

func TestPacksNachUpdate(t *testing.T) { // alte Packs bekommen beim ersten Start den neuen Inhalt, fremde bleiben, und es kommt keins dazu
	p := neu(t)
	ok(t, p.mischen("Mix", "frost", map[string]string{"menue": "halloween"}))
	alt := zipMit(map[string]string{"pack.mcmeta": "{}"})
	for _, n := range []string{"Eigenes Mix.zip", "SHARPNESS 16x Ostern.zip", "SHARPNESS 16x Frost.zip", "Fremd.zip"} {
		ok(t, schreiben(filepath.Join(p.packs(), n), alt))
	}
	e := p.laden()
	e.Thema, e.SetHash = "frost", "alt"
	ok(t, p.eigenes(&e))
	bild := func(n string) string {
		z, err := zip.OpenReader(filepath.Join(p.packs(), n))
		ok(t, err)
		defer z.Close()
		f, err := z.Open("assets/sharpness/hintergrund.json")
		if err != nil {
			return ""
		}
		b, _ := io.ReadAll(f)
		return string(b)
	}
	will(t, strings.Contains(bild("Eigenes Mix.zip"), "fledermaus"), "Mischung: "+bild("Eigenes Mix.zip"))
	will(t, strings.Contains(bild("SHARPNESS 16x Ostern.zip"), "bluete") && strings.Contains(bild("SHARPNESS 16x Frost.zip"), "schnee"), "Themen")
	will(t, bild("Fremd.zip") == "" && !datei(filepath.Join(p.packs(), "SHARPNESS 16x Sommer.zip")), "fremdes Pack bleibt")
}
