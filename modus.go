package main

import (
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
)

// Fertige Modi: dieselbe Liste wie in der Sharpness-Mod. Der eigene Stand wird vorher gemerkt, in derselben Datei, die auch die Mod benutzt.
type modus struct {
	ID     string            `json:"id"`
	Name   string            `json:"name"`
	Text   string            `json:"text"`
	Punkte []string          `json:"punkte"`
	Set    map[string]any    `json:"set"`
	Opt    map[string]string `json:"opt"`
}
type modusStand struct {
	Set map[string]any    `json:"set"`
	Opt map[string]string `json:"opt"`
}

func modusListe() (normal map[string]string, l []modus) {
	var d struct {
		Normal map[string]string
		Modi   []modus
	}
	b, _ := ui.ReadFile("ui/modi.json")
	_ = json.Unmarshal(b, &d)
	return d.Normal, d.Modi
}

func (p Pfade) modusDatei() string {
	return filepath.Join(filepath.Dir(p.set()), "sharpness", "modus.json")
}

func (p Pfade) modusMerk() (s modusStand, ok bool) {
	b, err := os.ReadFile(p.modusDatei())
	return s, err == nil && json.Unmarshal(b, &s) == nil && s.Set != nil && s.Opt != nil
}

// modusJetzt nennt den Modus, der gerade genau so eingestellt ist, sonst "eigen".
func (p Pfade) modusJetzt() string {
	_, l := modusListe()
	m := p.setLesen()
suche:
	for _, x := range l {
		for k, v := range x.Set {
			a, za := v.(float64)
			b, zb := m[k].(float64)
			if za != zb || za && math.Abs(a-b) > .001 || !za && v != m[k] {
				continue suche
			}
		}
		return x.ID
	}
	return "eigen"
}

func (p Pfade) modusSetzen(id string) error {
	normal, l := modusListe()
	da := p.modusJetzt()
	if id == da {
		return nil
	}
	merk, ok := p.modusMerk()
	if id == "eigen" {
		if !ok {
			return errors.New("Es ist noch kein eigener Stand gemerkt.")
		}
		if err := p.setSetzen(merk.Set); err != nil {
			return err
		}
		return p.tweaksSetzen(merk.Opt)
	}
	for _, x := range l {
		if x.ID != id {
			continue
		}
		if da == "eigen" {
			merk = modusStand{map[string]any{}, map[string]string{}}
			m, o := p.setLesen(), p.optLesen()
			for k := range x.Set {
				merk.Set[k] = m[k]
			}
			for k, v := range normal {
				if w, gibt := o[k]; gibt {
					v = strings.Trim(w, `"`)
				}
				merk.Opt[k] = v
			}
			b, _ := json.MarshalIndent(merk, "", "  ")
			if err := schreiben(p.modusDatei(), b); err != nil {
				return err
			}
		}
		opt := map[string]string{}
		for _, m := range []map[string]string{normal, merk.Opt, x.Opt} {
			for k, v := range m {
				opt[k] = v
			}
		}
		if err := p.setSetzen(x.Set); err != nil {
			return err
		}
		return p.tweaksSetzen(opt)
	}
	return errors.New("Diesen Modus gibt es nicht.")
}
