package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

func itoa(i int) string { return strconv.Itoa(i) }

// options.txt: nur die Zeilen, die geändert werden, werden angefasst.
func (p Pfade) optLesen() map[string]string {
	r := map[string]string{}
	b, _ := os.ReadFile(p.optionen())
	for _, z := range strings.Split(strings.ReplaceAll(string(b), "\r", ""), "\n") {
		if k, v, ok := strings.Cut(z, ":"); ok {
			r[k] = v
		}
	}
	return r
}

func (p Pfade) optSetzen(neu map[string]string) error {
	b, err := os.ReadFile(p.optionen())
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	t := strings.TrimRight(strings.ReplaceAll(string(b), "\r", ""), "\n")
	if t == "" {
		t = "version:" + datenVersion
	}
	z, da := strings.Split(t, "\n"), map[string]bool{}
	for i, x := range z {
		k, _, _ := strings.Cut(x, ":")
		if v, ok := neu[k]; ok {
			z[i], da[k] = k+":"+v, true
		}
	}
	keys := []string{}
	for k := range neu {
		if !da[k] {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	for _, k := range keys {
		z = append(z, k+":"+neu[k])
	}
	return schreiben(p.optionen(), []byte(strings.Join(z, "\n")+"\n"))
}

// Erlaubte Tweaks mit Grenzen. Alles andere wird abgelehnt.
type grenze struct {
	art      string // bool, int, zahl
	min, max float64
}

var tweaks = map[string]grenze{
	"enableVsync": {"bool", 0, 0}, "fullscreen": {"bool", 0, 0}, "bobView": {"bool", 0, 0}, "entityShadows": {"bool", 0, 0},
	"ao": {"bool", 0, 0}, "autoJump": {"bool", 0, 0}, "toggleSprint": {"bool", 0, 0}, "toggleCrouch": {"bool", 0, 0}, "vignette": {"bool", 0, 0},
	"maxFps": {"int", 30, 260}, "guiScale": {"int", 0, 6}, "renderDistance": {"int", 2, 32}, "simulationDistance": {"int", 5, 32},
	"particles": {"int", 0, 2}, "attackIndicator": {"int", 0, 2}, "biomeBlendRadius": {"int", 0, 7}, "mipmapLevels": {"int", 0, 4},
	"fov": {"zahl", -1, 1}, "gamma": {"zahl", 0, 1}, "fovEffectScale": {"zahl", 0, 1}, "damageTiltStrength": {"zahl", 0, 1},
	"screenEffectScale": {"zahl", 0, 1}, "darknessEffectScale": {"zahl", 0, 1}, "entityDistanceScaling": {"zahl", .5, 5},
	"mouseSensitivity": {"zahl", 0, 1}, "chatScale": {"zahl", 0, 1}, "glintStrength": {"zahl", 0, 1},
	"renderClouds": {"wolken", 0, 0},
	"toggleAttack": {"bool", 0, 0}, "toggleUse": {"bool", 0, 0}, "invertYMouse": {"bool", 0, 0}, "invertXMouse": {"bool", 0, 0}, "showSubtitles": {"bool", 0, 0},
	"hideServerAddress": {"bool", 0, 0}, "reducedDebugInfo": {"bool", 0, 0}, "autoSuggestions": {"bool", 0, 0}, "chatColors": {"bool", 0, 0}, "chatLinks": {"bool", 0, 0},
	"advancedItemTooltips": {"bool", 0, 0}, "pauseOnLostFocus": {"bool", 0, 0}, "hideLightningFlashes": {"bool", 0, 0}, "darkMojangStudiosBackground": {"bool", 0, 0},
	"highContrastBlockOutline": {"bool", 0, 0}, "cutoutLeaves": {"bool", 0, 0}, "directionalAudio": {"bool", 0, 0}, "hideSplashTexts": {"bool", 0, 0},
	"glintSpeed": {"zahl", 0, 1}, "chatOpacity": {"zahl", 0, 1}, "textBackgroundOpacity": {"zahl", 0, 1}, "chatLineSpacing": {"zahl", 0, 1}, "chatWidth": {"zahl", 0, 1},
	"chatHeightFocused": {"zahl", 0, 1}, "chatHeightUnfocused": {"zahl", 0, 1}, "mouseWheelSensitivity": {"zahl", .01, 10}, "panoramaScrollSpeed": {"zahl", 0, 1}, "chunkSectionFadeInTime": {"zahl", 0, 2},
	"sprintWindow": {"int", 0, 10}, "menuBackgroundBlurriness": {"int", 0, 10}, "chatVisibility": {"int", 0, 2}, "weatherRadius": {"int", 3, 10}, "cloudRange": {"int", 2, 128}, "maxAnisotropyBit": {"int", 1, 3},
	"soundCategory_master": {"zahl", 0, 1}, "soundCategory_music": {"zahl", 0, 1}, "soundCategory_record": {"zahl", 0, 1}, "soundCategory_weather": {"zahl", 0, 1}, "soundCategory_block": {"zahl", 0, 1},
	"soundCategory_hostile": {"zahl", 0, 1}, "soundCategory_neutral": {"zahl", 0, 1}, "soundCategory_player": {"zahl", 0, 1}, "soundCategory_ambient": {"zahl", 0, 1}, "soundCategory_voice": {"zahl", 0, 1}, "soundCategory_ui": {"zahl", 0, 1},
	"improvedTransparency": {"bool", 0, 0}, "exclusiveFullscreen": {"bool", 0, 0}, "showAutosaveIndicator": {"bool", 0, 0}, "discrete_mouse_scroll": {"bool", 0, 0}, "rotateWithMinecart": {"bool", 0, 0}, "hideMatchedNames": {"bool", 0, 0}, "saveChatDrafts": {"bool", 0, 0}, "skipMultiplayerWarning": {"bool", 0, 0},
	"modelPart_cape": {"bool", 0, 0}, "modelPart_hat": {"bool", 0, 0}, "modelPart_jacket": {"bool", 0, 0}, "modelPart_left_sleeve": {"bool", 0, 0}, "modelPart_right_sleeve": {"bool", 0, 0}, "modelPart_left_pants_leg": {"bool", 0, 0}, "modelPart_right_pants_leg": {"bool", 0, 0},
	"prioritizeChunkUpdates": {"int", 0, 2}, "chatDelay": {"zahl", 0, 6}, "notificationDisplayTime": {"zahl", .5, 10}, "inactivityFpsLimit": {"sparen", 0, 0},
	"mainHand": {"hand", 0, 0},
}

// Tasten, die der Launcher zeigt. Alles andere stellt man im Spiel ein.
var tasten = map[string]string{
	"forward": "key.keyboard.w", "back": "key.keyboard.s", "left": "key.keyboard.a", "right": "key.keyboard.d", "jump": "key.keyboard.space", "sneak": "key.keyboard.left.shift", "sprint": "key.keyboard.left.control",
	"attack": "key.mouse.left", "use": "key.mouse.right", "pickItem": "key.mouse.middle", "swapOffhand": "key.keyboard.f", "drop": "key.keyboard.q", "inventory": "key.keyboard.e", "chat": "key.keyboard.t", "playerlist": "key.keyboard.tab", "togglePerspective": "key.keyboard.f5",
	"hotbar.1": "key.keyboard.1", "hotbar.2": "key.keyboard.2", "hotbar.3": "key.keyboard.3", "hotbar.4": "key.keyboard.4", "hotbar.5": "key.keyboard.5", "hotbar.6": "key.keyboard.6", "hotbar.7": "key.keyboard.7", "hotbar.8": "key.keyboard.8", "hotbar.9": "key.keyboard.9",
	"sharpness.menu": "key.keyboard.j", "sharpness.zoom": "key.keyboard.c",
}

var tastenWert = regexp.MustCompile(`^key\.(keyboard\.[a-z0-9.]{1,24}|mouse\.(left|right|middle|[4-8]))$`)

func (p Pfade) tastenLesen() map[string]string {
	o, r := p.optLesen(), map[string]string{}
	for k, v := range tasten {
		if x := o["key_key."+k]; x != "" {
			v = x
		}
		r[k] = v
	}
	return r
}

func (p Pfade) tastenSetzen(m map[string]string) error {
	r := map[string]string{}
	for k, v := range m {
		if tasten[k] == "" || !tastenWert.MatchString(v) {
			return errors.New("Diese Taste geht nicht.")
		}
		r["key_key."+k] = v
	}
	return p.optSetzen(r)
}

func tweakPruefen(k, v string) (string, error) {
	g, ok := tweaks[k]
	falsch := errors.New("Der Wert für " + k + " geht nicht.")
	if !ok {
		return "", falsch
	}
	switch g.art {
	case "bool":
		if v == "true" || v == "false" {
			return v, nil
		}
	case "wolken":
		v = strings.Trim(v, `"`)
		if v == "true" || v == "false" || v == "fast" {
			return `"` + v + `"`, nil
		}
	case "sparen":
		if v = strings.Trim(v, `"`); v == "afk" || v == "minimized" {
			return `"` + v + `"`, nil
		}
	case "hand":
		if v = strings.Trim(v, `"`); v == "left" || v == "right" {
			return `"` + v + `"`, nil
		}
	default:
		f, err := strconv.ParseFloat(v, 64)
		if err == nil && f >= g.min && f <= g.max {
			if g.art == "int" {
				return itoa(int(f)), nil
			}
			return strconv.FormatFloat(f, 'f', -1, 64), nil
		}
	}
	return "", falsch
}

func (p Pfade) tweaksSetzen(m map[string]string) error {
	r := map[string]string{}
	for k, v := range m {
		x, err := tweakPruefen(k, v)
		if err != nil {
			return err
		}
		r[k] = x
	}
	r["graphicsPreset"] = `"custom"`
	return p.optSetzen(r)
}

type Pack struct {
	Datei string `json:"datei"`
	Text  string `json:"text"`
	Bild  string `json:"bild"`
	An    bool   `json:"an"`
	Eigen bool   `json:"eigen"`
}

func packText(b []byte) string {
	var d struct{ Pack struct{ Description any } }
	if json.Unmarshal(bytes.TrimPrefix(b, []byte("\xef\xbb\xbf")), &d) != nil {
		return ""
	}
	var s strings.Builder
	var lauf func(any)
	lauf = func(x any) {
		switch t := x.(type) {
		case string:
			s.WriteString(t)
		case []any:
			for _, y := range t {
				lauf(y)
			}
		case map[string]any:
			lauf(t["text"])
			lauf(t["extra"])
		}
	}
	lauf(d.Pack.Description)
	r, aus := []rune(s.String()), []rune{}
	for i := 0; i < len(r); i++ {
		if r[i] == '§' {
			i++
			continue
		}
		aus = append(aus, r[i])
	}
	return string(aus)
}

func (p Pfade) aktivePacks() []string {
	l := []string{}
	_ = json.Unmarshal([]byte(p.optLesen()["resourcePacks"]), &l)
	return l
}

// packListe: oben steht das Pack, das im Spiel gewinnt.
func (p Pfade) packListe() []Pack {
	alle := map[string]Pack{}
	l, _ := os.ReadDir(p.packs())
	for _, x := range l {
		n := x.Name()
		f, k := filepath.Join(p.packs(), n), Pack{Datei: n, Eigen: istEigen(n)}
		if x.IsDir() {
			b, err := os.ReadFile(filepath.Join(f, "pack.mcmeta"))
			if err != nil {
				continue
			}
			k.Text = packText(b)
			b, _ = os.ReadFile(filepath.Join(f, "pack.png"))
			if len(b) < 2<<20 {
				k.Bild = pngURL(b)
			}
		} else {
			z, err := zip.OpenReader(f)
			if err != nil {
				continue
			}
			b := ausZip(&z.Reader, "pack.mcmeta", 1<<20)
			k.Text, k.Bild = packText(b), pngURL(ausZip(&z.Reader, "pack.png", 2<<20))
			z.Close()
			if b == nil {
				continue
			}
		}
		alle[n] = k
	}
	r, an := []Pack{}, p.aktivePacks()
	slices.Reverse(an)
	for _, x := range an {
		n, ok := strings.CutPrefix(x, "file/")
		if k, da := alle[n]; ok && da {
			k.An = true
			r = append(r, k)
			delete(alle, n)
		}
	}
	rest := []string{}
	for n := range alle {
		rest = append(rest, n)
	}
	slices.Sort(rest)
	for _, n := range rest {
		r = append(r, alle[n])
	}
	return r
}

// packReihe setzt die aktiven Packs, erstes = ganz oben. Eingebaute Packs bleiben unten drin.
func (p Pfade) packReihe(oben []string) error {
	da := map[string]bool{}
	for _, k := range p.packListe() {
		da[k.Datei] = true
	}
	neu, gesehen := []string{}, map[string]bool{}
	for _, x := range p.aktivePacks() {
		if !strings.HasPrefix(x, "file/") {
			neu = append(neu, x)
		}
	}
	if !slices.Contains(neu, "vanilla") {
		neu = append([]string{"vanilla"}, neu...)
	}
	for i := len(oben) - 1; i >= 0; i-- {
		if !da[oben[i]] || gesehen[oben[i]] {
			return errors.New("Das Pack ist nicht mehr da.")
		}
		gesehen[oben[i]] = true
		neu = append(neu, "file/"+oben[i])
	}
	var b bytes.Buffer
	c := json.NewEncoder(&b)
	c.SetEscapeHTML(false)
	_ = c.Encode(neu)
	return p.optSetzen(map[string]string{"resourcePacks": strings.TrimSpace(b.String()), "incompatibleResourcePacks": "[]"})
}

func (p Pfade) packAn(n string) error {
	oben := []string{n}
	for _, k := range p.packListe() {
		if k.An && k.Datei != n {
			oben = append(oben, k.Datei)
		}
	}
	return p.packReihe(oben)
}

func (p Pfade) packRein(name string, b []byte) error {
	n, err := sicherName(name)
	if err != nil {
		return err
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil || !strings.HasSuffix(strings.ToLower(n), ".zip") {
		return errors.New("Das ist kein Texture Pack. Packs enden mit .zip.")
	}
	if ausZip(z, "pack.mcmeta", 1<<20) == nil {
		return errors.New("In der ZIP fehlt pack.mcmeta. Vielleicht steckt das Pack in einem Ordner in der ZIP.")
	}
	if f := filepath.Join(p.packs(), n); datei(f) {
		if err := p.wegwerfen(f); err != nil {
			return err
		}
	}
	return schreiben(filepath.Join(p.packs(), n), b)
}

func (p Pfade) packWeg(n string) error {
	n, err := sicherName(n)
	if err != nil {
		return err
	}
	an, war := []string{}, false
	for _, k := range p.packListe() {
		if k.An && k.Datei != n {
			an = append(an, k.Datei)
		}
		war = war || k.An && k.Datei == n
	}
	if err := p.wegwerfen(filepath.Join(p.packs(), n)); err != nil {
		return err
	}
	if war {
		return p.packReihe(an)
	}
	return nil
}

func (p Pfade) packLaden(ctx context.Context, projekt string, sag func(string)) error {
	v, err := mrVersion(ctx, projekt, "")
	if err != nil {
		return err
	}
	u, name, sha := v.haupt()
	sag(name)
	b, err := holeMod(ctx, u, sha)
	if err != nil {
		return err
	}
	if err = p.packRein(name, b); err != nil {
		return err
	}
	return p.packAn(name)
}

// uebernehmen kopiert Einstellungen, Server und Packs aus dem normalen Minecraft. Dort wird nichts verändert.
func (p Pfade) uebernehmen(was map[string]bool) (int, error) {
	n := 0
	if was["optionen"] {
		b, err := os.ReadFile(filepath.Join(p.Minecraft, "options.txt"))
		if err != nil {
			return n, errors.New("Im normalen Minecraft liegen keine Einstellungen.")
		}
		alt := p.optLesen()
		if err := schreiben(p.optionen(), b); err != nil {
			return n, err
		}
		reihe := alt["resourcePacks"]
		if reihe == "" {
			reihe = `["vanilla"]`
		}
		if err := p.optSetzen(map[string]string{"resourcePacks": reihe, "incompatibleResourcePacks": "[]"}); err != nil {
			return n, err
		}
		n++
	}
	if was["server"] {
		b, err := os.ReadFile(filepath.Join(p.Minecraft, "servers.dat"))
		if err != nil {
			return n, errors.New("Im normalen Minecraft liegt keine Serverliste.")
		}
		ziel := filepath.Join(p.Spiel, "servers.dat")
		if datei(ziel) {
			if err := p.wegwerfen(ziel); err != nil {
				return n, err
			}
		}
		if err := schreiben(ziel, b); err != nil {
			return n, err
		}
		n++
	}
	if was["packs"] {
		l, _ := os.ReadDir(filepath.Join(p.Minecraft, "resourcepacks"))
		for _, x := range l {
			if x.IsDir() || !strings.HasSuffix(strings.ToLower(x.Name()), ".zip") || datei(filepath.Join(p.packs(), x.Name())) {
				continue
			}
			b, err := os.ReadFile(filepath.Join(p.Minecraft, "resourcepacks", x.Name()))
			if err == nil && p.packRein(x.Name(), b) == nil {
				n++
			}
		}
	}
	return n, nil
}
