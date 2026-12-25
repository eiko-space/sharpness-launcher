package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

// UI Automation ist die Windows-Schnittstelle für Vorleseprogramme. Damit wird der Knopf direkt ausgelöst,
// ohne Maus und Tastatur. Die Nummern in ruf() sind die Plätze der Funktionen in uiautomationclient.h.

func versteckt(c *exec.Cmd) { leise(c) }

var (
	kern32 = syscall.NewLazyDLL("kernel32.dll")
	nutz32 = syscall.NewLazyDLL("user32.dll")
	ole32  = syscall.NewLazyDLL("ole32.dll")
	ole32a = syscall.NewLazyDLL("oleaut32.dll")

	enumWindows      = nutz32.NewProc("EnumWindows")
	enumChildWindows = nutz32.NewProc("EnumChildWindows")
	isWindowVisible  = nutz32.NewProc("IsWindowVisible")
	windowProzess    = nutz32.NewProc("GetWindowThreadProcessId")
	prozessPfad      = kern32.NewProc("QueryFullProcessImageNameW")
	paketFamilie     = kern32.NewProc("GetPackageFamilyName")
	coInit           = ole32.NewProc("CoInitializeEx")
	coUninit         = ole32.NewProc("CoUninitialize")
	coCreate         = ole32.NewProc("CoCreateInstance")
	textFrei         = ole32a.NewProc("SysFreeString")
	textLaenge       = ole32a.NewProc("SysStringLen")

	clsidUIA  = syscall.GUID{Data1: 0xff48dba4, Data2: 0x60ef, Data3: 0x4201, Data4: [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e}}
	iidUIA    = syscall.GUID{Data1: 0x30cbe57d, Data2: 0xd9d0, Data3: 0x452a, Data4: [8]byte{0xab, 0x13, 0x7a, 0xc5, 0xac, 0x48, 0x25, 0xee}}
	iidInvoke = syscall.GUID{Data1: 0xfb377fbe, Data2: 0x8ea6, Data3: 0x46d5, Data4: [8]byte{0x9c, 0x73, 0x64, 0x99, 0x64, 0x2d, 0x30, 0x59}}
	iidLegacy = syscall.GUID{Data1: 0x828055ad, Data2: 0x355b, Data3: 0x4435, Data4: [8]byte{0x86, 0xd5, 0x3b, 0x51, 0xc1, 0x4a, 0x9b, 0x1b}}
)

// ---- COM ----

type kom struct{ tafel *[64]uintptr }

// ruf ruft Funktion Nummer n auf. false bei jedem Fehler-Code.
func (k *kom) ruf(n int, a ...uintptr) bool {
	r, _, _ := syscall.SyscallN(k.tafel[n], append([]uintptr{uintptr(unsafe.Pointer(k))}, a...)...)
	return int32(r) >= 0
}

func (k *kom) weg() {
	if k != nil {
		k.ruf(2)
	}
}

// zeiger, zahl und text lesen je einen Wert über einen Ausgabe-Parameter.
func (k *kom) zeiger(n int, a ...uintptr) *kom {
	var z *kom
	if !k.ruf(n, append(a, uintptr(unsafe.Pointer(&z)))...) {
		return nil
	}
	return z
}

func (k *kom) zahl(n int) (int32, bool) {
	var z int32
	ok := k.ruf(n, uintptr(unsafe.Pointer(&z)))
	return z, ok
}

func (k *kom) text(n int) string {
	var b *uint16
	if !k.ruf(n, uintptr(unsafe.Pointer(&b))) || b == nil {
		return ""
	}
	defer textFrei.Call(uintptr(unsafe.Pointer(b)))
	l, _, _ := textLaenge.Call(uintptr(unsafe.Pointer(b)))
	return syscall.UTF16ToString(unsafe.Slice(b, min(int(l), 4096)))
}

// janein liest eine mitgelieferte Ja/Nein-Eigenschaft. ok ist nur true, wenn wirklich eine Antwort kam.
func (k *kom) janein(id uintptr) (wert, ok bool) {
	var v struct { // VARIANT
		art  uint16
		_    [3]uint16
		wert int16
		_    [3]uint16
		_    uintptr
	}
	ok = k.ruf(13, id, 0, uintptr(unsafe.Pointer(&v))) && v.art == 11 // VT_BOOL
	return ok && v.wert != 0, ok
}

// alle sucht unterhalb von k alles, was für Vorleseprogramme sichtbar ist. Die Werte aus "mit" kommen gleich mit,
// sonst wäre jeder einzelne eine eigene Frage an das andere Programm.
func (k *kom) alle(bedingung, mit *kom) (r []*kom) {
	const nachfahren = 4 // TreeScope_Descendants
	l := k.zeiger(8, nachfahren, uintptr(unsafe.Pointer(bedingung)), uintptr(unsafe.Pointer(mit)))
	if l == nil {
		return nil
	}
	defer l.weg()
	n, _ := l.zahl(3)
	for i := range min(n, 5000) {
		if e := l.zeiger(4, uintptr(i)); e != nil {
			r = append(r, e)
		}
	}
	return r
}

const (
	artKnopf      = 50000 // UIA_ButtonControlTypeId
	wertRahmen    = 30001
	wertProzess   = 30002
	wertArt       = 30003
	wertName      = 30005
	wertAn        = 30010
	wertVersteckt = 30022
	musterInvoke  = 10000
	musterLegacy  = 10018
)

func (k *kom) knopf() uiKnopf {
	an, ok1 := k.janein(wertAn)
	weg, ok2 := k.janein(wertVersteckt)
	var r struct{ L, O, R, U int32 }
	k.ruf(75, uintptr(unsafe.Pointer(&r)))
	return uiKnopf{Name: k.text(55), An: ok1 && an, Sichtbar: ok2 && !weg, Breite: int(r.R - r.L), Hoehe: int(r.U - r.O)}
}

// muster holt die Bedien-Schnittstelle, wenn der Knopf sie hat.
func (k *kom) muster(id uintptr, iid *syscall.GUID) *kom {
	u := k.zeiger(16, id)
	if u == nil {
		return nil
	}
	defer u.weg()
	return u.zeiger(0, uintptr(unsafe.Pointer(iid)))
}

// ---- Welches Fenster? ----

var (
	fensterListe []uintptr // nur im einen COM-Thread benutzt
	fensterMerk  = syscall.NewCallback(func(h, _ uintptr) uintptr { fensterListe = append(fensterListe, h); return 1 })
)

// istMcLauncher prüft den Besitzer vom Fenster: das Store-Paket oder das bekannte Programm im Programme-Ordner.
func istMcLauncher(pid uint32) bool {
	h, err := syscall.OpenProcess(0x1000, false, pid) // PROCESS_QUERY_LIMITED_INFORMATION
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	puffer := make([]uint16, 32768)
	n := uint32(len(puffer))
	if r, _, _ := prozessPfad.Call(uintptr(h), 0, uintptr(unsafe.Pointer(&puffer[0])), uintptr(unsafe.Pointer(&n))); r == 0 {
		return false
	}
	pfad := syscall.UTF16ToString(puffer[:n])
	name := strings.ToLower(filepath.Base(pfad))
	if name != "minecraftlauncher.exe" && name != "minecraft.exe" {
		return false
	}
	if paketFamilie.Find() == nil {
		f := make([]uint16, 256)
		l := uint32(len(f))
		if r, _, _ := paketFamilie.Call(uintptr(h), uintptr(unsafe.Pointer(&l)), uintptr(unsafe.Pointer(&f[0]))); r == 0 {
			return strings.EqualFold(syscall.UTF16ToString(f), storeID)
		}
	}
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "ProgramW6432"} {
		if d := os.Getenv(v); d != "" && strings.EqualFold(filepath.Dir(pfad), filepath.Join(d, "Minecraft Launcher")) {
			return true
		}
	}
	return false
}

func fensterPid(h uintptr) (pid uint32) {
	windowProzess.Call(h, uintptr(unsafe.Pointer(&pid)))
	return
}

func launcherFenster() (r []uintptr) {
	fensterListe = nil
	enumWindows.Call(fensterMerk, 0)
	for _, h := range fensterListe {
		if s, _, _ := isWindowVisible.Call(h); s != 0 && istMcLauncher(fensterPid(h)) {
			r = append(r, h)
		}
	}
	return r
}

// unterFenster sind alle Fenster in h. In einem davon zeichnet Chromium die Seite.
func unterFenster(h uintptr) []uintptr {
	fensterListe = nil
	enumChildWindows.Call(h, fensterMerk, 0)
	return fensterListe[:min(len(fensterListe), 50)]
}

// ---- Ablauf ----

// druecken wartet auf den offiziellen Launcher und drückt dort genau einmal auf Spielen.
// nil heißt nur: der Knopf wurde ausgelöst. Ob das Spiel kommt, prüft drueckenUndWarten.
func druecken(ctx context.Context) error {
	if runtime.GOARCH == "386" {
		return errKeineBedienung
	}
	ctx, zu := context.WithTimeout(ctx, drueckenFrist)
	defer zu()
	var tor einmal
	var lage atomic.Int32 // Code vom letzten Grund, warum noch nicht gedrückt wurde
	lage.Store(int32(druckCode(errKeinFenster)))
	fertig := make(chan error, 1)
	go func() { fertig <- drueckenImThread(ctx, &tor, &lage) }()
	grund := func() error {
		if ctx.Err() == context.Canceled {
			return errDruckAbbruch
		}
		return druckFehler(int(lage.Load()))
	}
	select {
	case err := <-fertig:
		if err == errDruckAbbruch {
			return grund()
		}
		return err
	case <-ctx.Done():
		if tor.sperren() { // ab jetzt wird sicher nicht mehr gedrückt, auch wenn Windows gerade hängt
			return grund()
		}
		select {
		case err := <-fertig:
			return err
		case <-time.After(10 * time.Second):
			return errDruckUnklar
		}
	}
}

func drueckenImThread(ctx context.Context, tor *einmal, lage *atomic.Int32) error {
	runtime.LockOSThread() // COM gehört zum Thread. Er endet mit dieser Funktion.
	if r, _, _ := coInit.Call(0, 0); int32(r) < 0 {
		return errKeineBedienung
	}
	defer coUninit.Call()
	var uia *kom
	const imProzess = 1
	if r, _, _ := coCreate.Call(uintptr(unsafe.Pointer(&clsidUIA)), 0, imProzess, uintptr(unsafe.Pointer(&iidUIA)), uintptr(unsafe.Pointer(&uia))); int32(r) < 0 || uia == nil {
		return errKeineBedienung
	}
	defer uia.weg()
	sichtbar := uia.zeiger(18) // ControlViewCondition
	if sichtbar == nil {
		return errKeineBedienung
	}
	defer sichtbar.weg()
	mit := uia.zeiger(20) // CreateCacheRequest
	if mit == nil {
		return errKeineBedienung
	}
	defer mit.weg()
	for _, w := range []uintptr{wertRahmen, wertProzess, wertArt, wertName, wertAn, wertVersteckt} {
		if !mit.ruf(3, w) {
			return errKeineBedienung
		}
	}

	bereit, anmelden := uintptr(0), 0
	for {
		fenster := launcherFenster()
		// Mehrere Fenster (Startbild, Anmeldung, Hauptfenster): der brauchbarste Grund gewinnt.
		grund, dieses := errKeinFenster, uintptr(0)
		for _, h := range fenster {
			gedrueckt, err := fensterPruefen(uia, sichtbar, mit, h, func() bool { return bereit == h && ctx.Err() == nil && tor.druecken() })
			if gedrueckt {
				return err
			}
			if err == nil {
				grund, dieses = nil, h
				break
			}
			if grund == errKeinFenster || grund == errKnopfFehlt {
				grund = err
			}
		}
		bereit = dieses // gedrückt wird erst, wenn beim nächsten Blick immer noch alles stimmt
		if grund == nil {
			grund = errKnopfFehlt
		}
		lage.Store(int32(druckCode(grund)))
		if anmelden++; grund != errMcAnmelden {
			anmelden = 0
		}
		if anmelden >= 8 { // nicht nur kurz beim Laden
			return errMcAnmelden
		}
		select {
		case <-ctx.Done():
			return errDruckAbbruch
		case <-time.After(drueckenTakt):
		}
	}
}

// fensterPruefen liest ein Fenster und drückt, wenn alles passt und darf() ja sagt.
// Chromium baut seinen Baum erst auf, wenn jemand danach fragt. Die ersten Male ist er deshalb oft leer.
func fensterPruefen(uia, bedingung, mit *kom, h uintptr, darf func() bool) (gedrueckt bool, err error) {
	var alle, knoepfe []*kom
	var werte []uiKnopf
	var texte []string
	defer func() {
		for _, e := range alle {
			e.weg()
		}
	}()
	lies := func(h uintptr) {
		w := uia.zeiger(10, h, uintptr(unsafe.Pointer(mit))) // ElementFromHandleBuildCache
		if w == nil {
			return
		}
		for _, e := range append([]*kom{w}, w.alle(bedingung, mit)...) {
			alle = append(alle, e)
			if a, _ := e.zahl(53); a == artKnopf {
				k := e.knopf()
				knoepfe, werte, texte = append(knoepfe, e), append(werte, k), append(texte, k.Name)
			} else if len(alle) > 1 { // der Titel vom Fenster zählt nicht
				texte = append(texte, e.text(55))
			}
		}
	}
	lies(h)
	i, err := waehleKnopf(werte)
	if err == errKnopfFehlt {
		for _, k := range unterFenster(h) { // weckt auch den Baum der Seite selbst
			lies(k)
		}
		i, err = waehleKnopf(werte)
	}
	if err != nil {
		return false, err
	}
	if !profilSichtbar(texte) {
		return false, errFalschesProfil
	}
	ziel := knoepfe[i]
	if pid, ok := ziel.zahl(52); ok && pid != 0 && !istMcLauncher(uint32(pid)) || !istMcLauncher(fensterPid(h)) {
		return false, errKnopfFehlt
	}
	m, n := ziel.muster(musterInvoke, &iidInvoke), 3 // Invoke
	if m == nil {
		m, n = ziel.muster(musterLegacy, &iidLegacy), 4 // DoDefaultAction
	}
	if m == nil {
		return false, errKeineBedienung // nie blind klicken
	}
	defer m.weg()
	if !darf() {
		return false, nil
	}
	if !m.ruf(n) {
		return true, errDruckUnklar
	}
	return true, nil
}
