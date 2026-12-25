package main

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

type Server struct {
	Name    string `json:"name"`
	Adresse string `json:"adresse"`
}

type ServerStand struct {
	An      bool   `json:"an"`
	Spieler int    `json:"spieler"`
	Platz   int    `json:"platz"`
	Ping    int64  `json:"ping"`
	Bild    string `json:"bild"`
}

var errNBT = errors.New("Die Serverliste ist kaputt.")

// nbt liest das Dateiformat von Minecraft, nur zum Lesen von servers.dat.
type nbt struct {
	b []byte
	i int
}

func (n *nbt) nimm(k int) []byte {
	if k < 0 || k > len(n.b)-n.i {
		panic(errNBT)
	}
	n.i += k
	return n.b[n.i-k : n.i]
}
func (n *nbt) text() string { return string(n.nimm(int(binary.BigEndian.Uint16(n.nimm(2))))) }
func (n *nbt) zahl() int    { return int(int32(binary.BigEndian.Uint32(n.nimm(4)))) }
func (n *nbt) wert(art byte, tief int) any {
	if tief > 32 {
		panic(errNBT)
	}
	switch art {
	case 1:
		return n.nimm(1)[0]
	case 2:
		return n.nimm(2)
	case 3, 5:
		return n.nimm(4)
	case 4, 6:
		return n.nimm(8)
	case 7:
		return n.nimm(n.zahl())
	case 8:
		return n.text()
	case 9:
		a, k := n.nimm(1)[0], n.zahl()
		if k > 10000 {
			panic(errNBT)
		}
		l := []any{}
		for j := 0; j < k; j++ {
			l = append(l, n.wert(a, tief+1))
		}
		return l
	case 10:
		m := map[string]any{}
		for {
			a := n.nimm(1)[0]
			if a == 0 {
				return m
			}
			k := n.text()
			m[k] = n.wert(a, tief+1)
		}
	case 11, 12:
		return n.nimm(n.zahl() * int(4*(art-10)))
	}
	panic(errNBT)
}

func (p Pfade) server() (r []Server) {
	r = []Server{}
	b, err := os.ReadFile(filepath.Join(p.Spiel, "servers.dat"))
	if err != nil {
		return
	}
	defer func() { _ = recover() }()
	n := &nbt{b: b}
	if n.nimm(1)[0] != 10 {
		return
	}
	n.text()
	m, _ := n.wert(10, 0).(map[string]any)
	l, _ := m["servers"].([]any)
	for _, x := range l {
		s, _ := x.(map[string]any)
		name, _ := s["name"].(string)
		ip, _ := s["ip"].(string)
		if h, _ := s["hidden"].(byte); ip != "" && h == 0 {
			r = append(r, Server{name, ip})
		}
	}
	return
}

func varint(w *bytes.Buffer, v int) {
	for u := uint32(v); ; {
		if u < 128 {
			w.WriteByte(byte(u))
			return
		}
		w.WriteByte(byte(u&127 | 128))
		u >>= 7
	}
}
func leseVarint(r io.ByteReader) (int, error) {
	v := uint32(0)
	for i := 0; i < 5; i++ {
		b, err := r.ReadByte()
		if err != nil {
			return 0, err
		}
		v |= uint32(b&127) << (7 * i)
		if b < 128 {
			return int(int32(v)), nil
		}
	}
	return 0, errNBT
}

type einByte struct{ io.Reader }

func (e einByte) ReadByte() (byte, error) {
	var b [1]byte
	_, err := io.ReadFull(e, b[:])
	return b[0], err
}

// fragServer fragt wie die Serverliste im Spiel: Spielerzahl und Ping.
func fragServer(ctx context.Context, adresse string) (s ServerStand) {
	ctx, zu := context.WithTimeout(ctx, 4*time.Second)
	defer zu()
	host, port, err := net.SplitHostPort(adresse)
	if err != nil {
		host, port = strings.Trim(adresse, "[]"), "25565"
		if _, l, err := net.DefaultResolver.LookupSRV(ctx, "minecraft", "tcp", host); err == nil && len(l) > 0 {
			host, port = strings.TrimSuffix(l[0].Target, "."), strconv.Itoa(int(l[0].Port))
		}
	}
	start := time.Now()
	c, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return
	}
	defer c.Close()
	s.Ping = time.Since(start).Milliseconds()
	_ = c.SetDeadline(time.Now().Add(4 * time.Second))
	n, _ := strconv.Atoi(port)
	var h, w bytes.Buffer
	varint(&h, 0)
	varint(&h, -1)
	varint(&h, len(host))
	h.WriteString(host)
	h.Write([]byte{byte(n >> 8), byte(n)})
	varint(&h, 1)
	varint(&w, h.Len())
	w.Write(h.Bytes())
	w.Write([]byte{1, 0})
	if _, err = c.Write(w.Bytes()); err != nil {
		return
	}
	e := einByte{c}
	if _, err = leseVarint(e); err != nil {
		return
	}
	if id, err := leseVarint(e); err != nil || id != 0 {
		return
	}
	k, err := leseVarint(e)
	if err != nil || k < 2 || k > 1<<20 {
		return
	}
	b := make([]byte, k)
	if _, err = io.ReadFull(c, b); err != nil {
		return
	}
	var d struct {
		Players struct{ Online, Max int }
		Favicon string
	}
	if json.Unmarshal(b, &d) != nil {
		return
	}
	s.An, s.Spieler, s.Platz = true, d.Players.Online, d.Players.Max
	if strings.HasPrefix(d.Favicon, "data:image/png;base64,") && len(d.Favicon) < 200000 {
		s.Bild = strings.ReplaceAll(d.Favicon, "\n", "")
	}
	return
}
