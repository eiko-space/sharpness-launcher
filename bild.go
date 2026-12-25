package main

import "encoding/base64"

func profilBild() string {
	b, _ := ui.ReadFile("ui/icon.png")
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(b)
}
