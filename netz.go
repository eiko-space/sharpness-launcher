package main

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"
)

// In Tests umgebogen.
var (
	fabricMeta  = "https://meta.fabricmc.net"
	modrinthAPI = "https://api.modrinth.com"
	modrinthCDN = "cdn.modrinth.com"
)

var netz = &http.Client{Timeout: 4 * time.Minute}

func hole(ctx context.Context, u string, grenze int64) ([]byte, error) {
	r, err := http.NewRequestWithContext(ctx, "GET", u, nil)
	if err != nil {
		return nil, err
	}
	r.Header.Set("User-Agent", "SharpnessLauncher/"+appVersion)
	a, err := netz.Do(r)
	if err != nil {
		return nil, fmt.Errorf("Keine Verbindung zu %s. Check dein Internet.", r.URL.Hostname())
	}
	defer a.Body.Close()
	if a.StatusCode == 404 {
		return nil, errNichtDa
	}
	if a.StatusCode != 200 {
		return nil, fmt.Errorf("%s antwortet gerade nicht richtig (Fehler %d). Versuch es gleich nochmal.", r.URL.Hostname(), a.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(a.Body, grenze+1))
	if err != nil {
		return nil, fmt.Errorf("Der Download von %s ist abgebrochen. Versuch es nochmal.", r.URL.Hostname())
	}
	if int64(len(b)) > grenze {
		return nil, errors.New("Die Datei ist zu groß.")
	}
	return b, nil
}

var errNichtDa = errors.New("Das gibt es dort nicht.")

func holeJSON(ctx context.Context, u string, z any) error {
	b, err := hole(ctx, u, 16<<20)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, z) != nil {
		return errors.New("Die Antwort aus dem Internet war kaputt. Versuch es nochmal.")
	}
	return nil
}

// holeMod lädt nur vom Modrinth-Server und nimmt die Datei nur, wenn die Prüfsumme stimmt.
func holeMod(ctx context.Context, u, sha string) ([]byte, error) {
	p, err := url.Parse(u)
	if err != nil || p.Host != modrinthCDN {
		return nil, errors.New("Der Download kommt nicht von Modrinth, deshalb lade ich ihn nicht.")
	}
	b, err := hole(ctx, u, 300<<20)
	if err != nil {
		return nil, err
	}
	s := sha512.Sum512(b)
	if hex.EncodeToString(s[:]) != sha {
		return nil, errors.New("Die Datei kam kaputt an. Versuch es nochmal.")
	}
	return b, nil
}
