package main

import (
	"archive/zip"
	"bytes"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
)

// Klingenfarbe: Farbton drehen (Grad), Sättigung und Tiefe. Dieselben Werte stehen in ui/kern.js.
var farben = map[string][3]float64{"violett": {0, 1, 1}, "eis": {-55, 1, 1}, "blut": {94, 1.05, 1.45}, "gift": {-115, .9, 1}, "gold": {143, 1, 1}, "rosa": {58, 1, 1}, "chrom": {0, 0, 1}, "kuerbis": {121, 1.1, 1.25}}

// jede Farbe hat ihr eigenes Flügel-Design (Ordner in der Mod und in ui/fluegel)
var formen = map[string]string{"violett": "kristall", "eis": "frost", "blut": "daemon", "gift": "natter", "gold": "engel", "rosa": "falter", "chrom": "mecha", "kuerbis": "phoenix"}

func istForm(id string) bool {
	for _, f := range formen {
		if f == id {
			return true
		}
	}
	return false
}

const farbPack = "Sharpness-Klingenfarbe.zip"

// drehe ändert nur Lila-Töne. Chrom, Haut und Schwarz bleiben (gleich wie drehe in figur.js).
func drehe(r8, g8, b8 uint8, grad, satt, tiefe float64) (uint8, uint8, uint8) {
	r, g, b := float64(r8)/255, float64(g8)/255, float64(b8)/255
	hi, lo := max(r, g, b), min(r, g, b)
	c := hi - lo
	if c == 0 {
		return r8, g8, b8
	}
	var h float64
	switch hi {
	case r:
		h = math.Mod((g-b)/c+6, 6)
	case g:
		h = (b-r)/c + 2
	default:
		h = (r-g)/c + 4
	}
	h *= 60
	if h < 225 || h > 325 {
		return r8, g8, b8
	}
	l := (hi + lo) / 2
	tief := math.Pow(l, tiefe) // über 1 werden helle Töne satter statt rosa
	s := min(1, c/(1-math.Abs(2*l-1)+1e-6)*satt)
	l = tief
	C := (1 - math.Abs(2*l-1)) * s
	q := math.Mod(math.Mod(h+grad, 360)+360, 360) / 60
	x := C * (1 - math.Abs(math.Mod(q, 2)-1))
	m := l - C/2
	t := [][3]float64{{C, x, 0}, {x, C, 0}, {0, C, x}, {0, x, C}, {x, 0, C}, {C, 0, x}}[min(int(q), 5)]
	f := func(v float64) uint8 { return uint8(math.Round(max(0, min(1, v+m)) * 255)) }
	return f(t[0]), f(t[1]), f(t[2])
}

func faerbePNG(b []byte, f [3]float64) ([]byte, error) {
	i, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	n, ok := i.(*image.NRGBA)
	if !ok {
		n = image.NewNRGBA(i.Bounds())
		for y := i.Bounds().Min.Y; y < i.Bounds().Max.Y; y++ {
			for x := i.Bounds().Min.X; x < i.Bounds().Max.X; x++ {
				n.SetNRGBA(x, y, color.NRGBAModel.Convert(i.At(x, y)).(color.NRGBA))
			}
		}
	}
	for k := 0; k+3 < len(n.Pix); k += 4 {
		n.Pix[k], n.Pix[k+1], n.Pix[k+2] = drehe(n.Pix[k], n.Pix[k+1], n.Pix[k+2], f[0], f[1], f[2])
	}
	var w bytes.Buffer
	err = (&png.Encoder{CompressionLevel: png.BestSpeed}).Encode(&w, n)
	return w.Bytes(), err
}

// faerbeZip färbt alle Bilder in einem Pack um. nimm sagt, welche Dateien mitkommen und wie sie heißen.
func faerbeZip(roh []byte, f [3]float64, nimm func(string) bool, dazu map[string][]byte) ([]byte, error) {
	z, err := zip.NewReader(bytes.NewReader(roh), int64(len(roh)))
	if err != nil {
		return nil, err
	}
	type teil struct {
		n   string
		b   []byte
		err error
	}
	l := []*teil{}
	var g sync.WaitGroup
	platz := make(chan int, max(1, runtime.NumCPU()-1))
	for _, x := range z.File {
		if x.FileInfo().IsDir() || !nimm(x.Name) {
			continue
		}
		t := &teil{n: x.Name}
		l = append(l, t)
		g.Add(1)
		go func() {
			defer g.Done()
			platz <- 1
			defer func() { <-platz }()
			r, err := x.Open()
			if err != nil {
				t.err = err
				return
			}
			defer r.Close()
			if t.b, t.err = io.ReadAll(r); t.err == nil && strings.HasSuffix(t.n, ".png") {
				t.b, t.err = faerbePNG(t.b, f)
			}
		}()
	}
	g.Wait()
	var w bytes.Buffer
	a := zip.NewWriter(&w)
	rein := func(n string, b []byte) error {
		m := zip.Deflate
		if strings.HasSuffix(n, ".png") {
			m = zip.Store
		}
		x, err := a.CreateHeader(&zip.FileHeader{Name: n, Method: m})
		if err == nil {
			_, err = x.Write(b)
		}
		return err
	}
	for _, t := range l {
		if t.err == nil {
			t.err = rein(t.n, t.b)
		}
		if t.err != nil {
			return nil, t.err
		}
	}
	for n, b := range dazu {
		if err := rein(n, b); err != nil {
			return nil, err
		}
	}
	if err := a.Close(); err != nil {
		return nil, err
	}
	return w.Bytes(), nil
}

func istEigen(n string) bool { return istThema(n) }

// faerben bringt Flügel, Cape, Totem und Schild im Spiel auf die gewählte Farbe.
func (p Pfade) faerben(farbe, umhang string) error {
	f, ok := farben[farbe]
	if !ok {
		return errors.New("Diese Farbe gibt es nicht.")
	}
	an := []string{}
	for _, k := range p.packListe() {
		if k.An && k.Datei != farbPack {
			an = append(an, k.Datei)
		}
	}
	z := filepath.Join(p.packs(), farbPack)
	if farbe == "violett" {
		if err := offen(os.Remove(z)); err != nil && !os.IsNotExist(err) {
			return err
		}
	} else {
		mod, _ := daten.ReadFile("daten/Sharpness-Mod.jar")
		icon, _ := ui.ReadFile("ui/icon.png")
		bild, err := faerbePNG(icon, f)
		if err != nil {
			return err
		}
		b, err := faerbeZip(mod, f, func(n string) bool { return strings.HasPrefix(n, "assets/sharpness/textures/") }, map[string][]byte{
			"pack.png": bild, "pack.mcmeta": []byte(`{"pack":{"description":"Farbe für Flügel, Cape, Totem und Schild","min_format":15,"max_format":999,"pack_format":15,"supported_formats":[15,999]}}`)})
		if err != nil {
			return err
		}
		if err := offen(schreiben(z, b)); err != nil {
			return err
		}
		an = append([]string{farbPack}, an...)
	}
	if err := p.packReihe(an); err != nil {
		return err
	}
	return p.umhangSetzen(umhang, farbe)
}
