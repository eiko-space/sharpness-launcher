package main

import (
	"bufio"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// Spielzeit kommt aus den Logs, die Minecraft sowieso schreibt. So zählt sie, egal wer das Spiel startet.
type Spielzeit struct {
	Gesamt  int64    `json:"gesamt"` // Sekunden
	Woche   [7]int64 `json:"woche"`  // letzte 7 Tage, heute zuletzt
	Zuletzt int64    `json:"zuletzt"`
	Rang    int      `json:"rang"`
	Ab      int64    `json:"ab"`
	Bis     int64    `json:"bis"` // 0 = höchster Rang
}

var raenge = []int64{0, 5 * 3600, 20 * 3600, 50 * 3600, 100 * 3600}
var reZeit = regexp.MustCompile(`^\[(?:\S+ )?(\d\d):(\d\d):(\d\d)`)

func logDauer(r io.Reader) int64 {
	erst, letzt, tage := int64(-1), int64(0), int64(0)
	s := bufio.NewReaderSize(r, 64<<10)
	for {
		z, weiter, err := s.ReadLine()
		if err != nil {
			break
		}
		for weiter && err == nil {
			_, weiter, err = s.ReadLine()
		}
		m := reZeit.FindSubmatch(z)
		if m == nil {
			continue
		}
		n := func(b []byte) int64 { return int64(b[0]-'0')*10 + int64(b[1]-'0') }
		t := n(m[1])*3600 + n(m[2])*60 + n(m[3])
		if erst < 0 {
			erst = t
		} else if t < letzt-3600 { // über Mitternacht
			tage++
		}
		letzt = t
	}
	if erst < 0 {
		return 0
	}
	return max(0, letzt-erst+tage*86400)
}

func (p Pfade) spielzeit(jetzt time.Time) Spielzeit {
	type merk struct{ Groesse, Dauer, Ende int64 }
	alt, neu := map[string]merk{}, map[string]merk{}
	f := filepath.Join(p.Basis, "zeiten.json")
	if b, err := os.ReadFile(f); err == nil {
		_ = json.Unmarshal(b, &alt)
	}
	d := filepath.Join(p.Spiel, "logs")
	l, _ := os.ReadDir(d)
	for _, x := range l {
		n := x.Name()
		i, err := x.Info()
		if err != nil || !(n == "latest.log" || strings.HasSuffix(n, ".log.gz") && len(n) > 10 && n[4] == '-') {
			continue
		}
		if m, ok := alt[n]; ok && m.Groesse == i.Size() {
			neu[n] = m
			continue
		}
		h, err := os.Open(filepath.Join(d, n))
		if err != nil {
			continue
		}
		m := merk{i.Size(), 0, i.ModTime().Unix()}
		if n == "latest.log" {
			m.Dauer = logDauer(h)
		} else {
			if z, err := gzip.NewReader(h); err == nil {
				m.Dauer = logDauer(io.LimitReader(z, 200<<20))
			}
			if t, err := time.ParseInLocation("2006-01-02", n[:10], jetzt.Location()); err == nil {
				m.Ende = t.Unix() + 12*3600
			}
		}
		h.Close()
		neu[n] = m
	}
	for n, m := range alt { // Minecraft löscht alte Logs, die Zeit bleibt trotzdem
		if _, da := neu[n]; !da && n != "latest.log" {
			neu[n] = m
		}
	}
	if b, err := json.Marshal(neu); err == nil && len(neu) > 0 {
		_ = schreiben(f, b)
	}
	var s Spielzeit
	heute := time.Date(jetzt.Year(), jetzt.Month(), jetzt.Day(), 0, 0, 0, 0, jetzt.Location())
	for _, m := range neu {
		s.Gesamt += m.Dauer
		s.Zuletzt = max(s.Zuletzt, m.Ende)
		t := time.Unix(m.Ende, 0).In(jetzt.Location())
		tag := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, jetzt.Location())
		if k := int(heute.Sub(tag).Hours()/24 + .5); k >= 0 && k < 7 {
			s.Woche[6-k] += m.Dauer
		}
	}
	for i, r := range raenge {
		if s.Gesamt >= r {
			s.Rang, s.Ab, s.Bis = i+1, r, 0
			if i+1 < len(raenge) {
				s.Bis = raenge[i+1]
			}
		}
	}
	return s
}
