package main

import (
	"errors"
	"os/exec"
	"syscall"
	"unsafe"
)

var (
	crypt32     = syscall.NewLazyDLL("crypt32.dll")
	dpapiZu     = crypt32.NewProc("CryptProtectData")
	dpapiAuf    = crypt32.NewProc("CryptUnprotectData")
	dpapiFrei   = syscall.NewLazyDLL("kernel32.dll").NewProc("LocalFree")
	dpapiZusatz = []byte("SharpnessLauncher/konto")
	errDPAPI    = errors.New("Windows konnte die Anmeldung nicht verschlüsseln.")
)

type dpapiBlob struct {
	laenge uint32
	daten  *byte
}

func dpapi(proc *syscall.LazyProc, b []byte) ([]byte, error) {
	if len(b) == 0 || proc.Find() != nil {
		return nil, errDPAPI
	}
	ein := dpapiBlob{uint32(len(b)), &b[0]}
	zusatz := dpapiBlob{uint32(len(dpapiZusatz)), &dpapiZusatz[0]}
	var aus dpapiBlob
	const ohneFenster = 1 // CRYPTPROTECT_UI_FORBIDDEN
	r, _, _ := proc.Call(uintptr(unsafe.Pointer(&ein)), 0, uintptr(unsafe.Pointer(&zusatz)), 0, 0, ohneFenster, uintptr(unsafe.Pointer(&aus)))
	if r == 0 || aus.daten == nil {
		return nil, errDPAPI
	}
	defer dpapiFrei.Call(uintptr(unsafe.Pointer(aus.daten)))
	return append([]byte(nil), unsafe.Slice(aus.daten, aus.laenge)...), nil
}

// Mit DPAPI kann nur dieser Windows-Benutzer auf diesem PC die Datei lesen.
func verschluesseln(b []byte) ([]byte, error) { return dpapi(dpapiZu, b) }
func entschluesseln(b []byte) ([]byte, error) { return dpapi(dpapiAuf, b) }

// losgeloest: das Spiel läuft weiter, wenn der Launcher zugeht. Kein HideWindow, sonst bleibt das Spielfenster unsichtbar.
func losgeloest(c *exec.Cmd) {
	const eigeneGruppe, ohneKonsole = 0x200, 0x8
	c.SysProcAttr = &syscall.SysProcAttr{CreationFlags: eigeneGruppe | ohneKonsole}
}

func platteVoll(err error) bool {
	return errors.Is(err, syscall.Errno(112)) || errors.Is(err, syscall.Errno(39))
}
