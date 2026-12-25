package main

import (
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"
)

// ---- Ein nachgemachtes Launcher-Fenster, das seine Knöpfe selbst über UI Automation anbietet, so wie Chromium ----

type falschesTeil struct {
	name         string
	an, knopf    bool
	breit, stumm bool // stumm: Knopf ohne Bedien-Schnittstelle
}

type schnittstelle struct{ tafel *[12]uintptr }

var (
	teile       []falschesTeil // 0 ist das Fenster selbst
	fensterSelb uintptr
	leerBis     time.Time // vorher ist der Baum leer, wie bei Chromium vor der ersten Frage
	flaechen    [][4]schnittstelle
	tafeln      [4][12]uintptr
	uiaKern     = syscall.NewLazyDLL("uiautomationcore.dll")
	iidTeile    = []syscall.GUID{ // Simple, Fragment, FragmentRoot, Invoke
		{Data1: 0xd6dd68d1, Data2: 0x86fd, Data3: 0x4332, Data4: [8]byte{0x86, 0x66, 0x9a, 0xbe, 0xde, 0xa2, 0xd2, 0x4c}},
		{Data1: 0xf7063da8, Data2: 0x8359, Data3: 0x439c, Data4: [8]byte{0x92, 0x97, 0xbb, 0xc5, 0x29, 0x9a, 0x7d, 0x87}},
		{Data1: 0x620ce2a5, Data2: 0xab8f, Data3: 0x40a9, Data4: [8]byte{0x86, 0xcb, 0xde, 0x3c, 0x75, 0x59, 0x9b, 0x58}},
		{Data1: 0x54fcb24b, Data2: 0xe18e, Data3: 0x47a2, Data4: [8]byte{0xb4, 0xd3, 0xec, 0xcb, 0xe7, 0x75, 0x99, 0xa2}},
	}
	iidUnknown = syscall.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
)

func teilNr(ich *schnittstelle) int {
	for i := range flaechen {
		for j := range flaechen[i] {
			if ich == &flaechen[i][j] {
				return i
			}
		}
	}
	return -1
}

type variante struct {
	Art  uint16
	_    [3]uint16
	Wert uintptr
	_    uintptr
}

func klickMerken(s string) {
	f, _ := os.OpenFile(os.Getenv("SHARPNESS_KLICKS"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	f.WriteString(s + "\n")
	f.Close()
}

func tafelnBauen() {
	const nein = 0x80004002
	cb := syscall.NewCallback
	frage := cb(func(ich *schnittstelle, iid *syscall.GUID, aus **schnittstelle) uintptr {
		n := teilNr(ich)
		*aus = nil
		if *iid == iidUnknown {
			*aus = &flaechen[n][0]
			return 0
		}
		for j, x := range iidTeile {
			if *iid == x && (j < 2 || j == 2 && n == 0 || j == 3 && teile[n].knopf) {
				*aus = &flaechen[n][j]
				return 0
			}
		}
		return nein
	})
	zaehl := cb(func(*schnittstelle) uintptr { return 1 })
	null := cb(func(_ *schnittstelle, aus *uintptr) uintptr { *aus = 0; return 0 })
	for i := range tafeln {
		tafeln[i][0], tafeln[i][1], tafeln[i][2] = frage, zaehl, zaehl
	}
	// Simple
	tafeln[0][3] = cb(func(_ *schnittstelle, aus *int32) uintptr { *aus = 2; return 0 }) // ServerSideProvider
	tafeln[0][4] = cb(func(ich *schnittstelle, id uintptr, aus **schnittstelle) uintptr {
		*aus = nil
		if n := teilNr(ich); int32(id) == musterInvoke && teile[n].knopf && !teile[n].stumm {
			*aus = &flaechen[n][3]
		}
		return 0
	})
	tafeln[0][5] = cb(func(ich *schnittstelle, id uintptr, aus *variante) uintptr {
		t := teile[teilNr(ich)]
		*aus = variante{}
		ja := func(b bool) {
			aus.Art = 11 // VT_BOOL
			if b {
				aus.Wert = 0xffff
			}
		}
		switch int32(id) {
		case 30003:
			aus.Art, aus.Wert = 3, 50020 // Text
			if t.knopf {
				aus.Wert = artKnopf
			}
		case 30005:
			p, _ := syscall.UTF16PtrFromString(t.name)
			aus.Art = 8
			aus.Wert, _, _ = ole32a.NewProc("SysAllocString").Call(uintptr(unsafe.Pointer(p)))
		case 30010:
			ja(t.an)
		case 30022:
			ja(false)
		case 30016, 30017:
			ja(true)
		}
		return 0
	})
	tafeln[0][6] = cb(func(ich *schnittstelle, aus *uintptr) uintptr {
		*aus = 0
		if teilNr(ich) == 0 {
			uiaKern.NewProc("UiaHostProviderFromHwnd").Call(fensterSelb, uintptr(unsafe.Pointer(aus)))
		}
		return 0
	})
	// Fragment
	tafeln[1][3] = cb(func(ich *schnittstelle, wohin uintptr, aus **schnittstelle) uintptr {
		*aus = nil
		n, z := teilNr(ich), -1
		switch wohin {
		case 0:
			if n > 0 {
				z = 0
			}
		case 1:
			if n > 0 && n+1 < len(teile) {
				z = n + 1
			}
		case 2:
			if n > 1 {
				z = n - 1
			}
		case 3:
			if n == 0 && time.Now().After(leerBis) {
				z = 1
			}
		case 4:
			if n == 0 && time.Now().After(leerBis) {
				z = len(teile) - 1
			}
		}
		if z >= 0 {
			*aus = &flaechen[z][1]
		}
		return 0
	})
	tafeln[1][4] = cb(func(ich *schnittstelle, aus *uintptr) uintptr {
		*aus = 0
		if n := teilNr(ich); n > 0 {
			a, _, _ := ole32a.NewProc("SafeArrayCreateVector").Call(3, 0, 2)
			for i, v := range []int32{3, int32(n)} { // UiaAppendRuntimeId
				j := int32(i)
				ole32a.NewProc("SafeArrayPutElement").Call(a, uintptr(unsafe.Pointer(&j)), uintptr(unsafe.Pointer(&v)))
			}
			*aus = a
		}
		return 0
	})
	tafeln[1][5] = cb(func(ich *schnittstelle, aus *[4]float64) uintptr {
		n := teilNr(ich)
		*aus = [4]float64{20, float64(20 + 40*n), 80, 30}
		if teile[n].breit {
			aus[2] = 300
		}
		return 0
	})
	tafeln[1][6] = null
	tafeln[1][7] = zaehl
	tafeln[1][8] = cb(func(_ *schnittstelle, aus **schnittstelle) uintptr { *aus = &flaechen[0][2]; return 0 })
	// FragmentRoot
	tafeln[2][3], tafeln[2][4] = null, null
	// Invoke
	tafeln[3][3] = cb(func(ich *schnittstelle) uintptr { klickMerken(teile[teilNr(ich)].name); return 0 })
}

// Kein Test: zeigt das Fenster. SHARPNESS_FENSTER = "Titel|Knopf|-Knopf aus|#Text|~Knopf ohne Bedienung". Ein ! vor dem Titel
// lässt den Baum erst leer. Großbuchstaben heißen: großer Knopf.
func TestHelferFenster(t *testing.T) {
	l := strings.Split(os.Getenv("SHARPNESS_FENSTER"), "|")
	if len(l) < 2 {
		return
	}
	runtime.LockOSThread()
	coInit.Call(0, 2)
	if strings.HasPrefix(l[0], "!") {
		l[0], leerBis = l[0][1:], time.Now().Add(4*time.Second)
	}
	for i, n := range l {
		x := falschesTeil{name: strings.TrimLeft(n, "-#~"), an: n[0] != '-', knopf: i > 0 && n[0] != '#', stumm: n[0] == '~'}
		x.breit = x.name == strings.ToUpper(x.name)
		teile = append(teile, x)
	}
	flaechen = make([][4]schnittstelle, len(teile))
	for i := range flaechen {
		for j := range flaechen[i] {
			flaechen[i][j].tafel = &tafeln[j]
		}
	}
	tafelnBauen()
	u := func(s string) *uint16 { p, _ := syscall.UTF16PtrFromString(s); return p }
	def, neues := nutz32.NewProc("DefWindowProcW"), nutz32.NewProc("CreateWindowExW")
	k := struct {
		Groesse, Stil             uint32
		Proc                      uintptr
		A, B                      int32
		Inst, Icon, Zeiger, Farbe uintptr
		Menue, Name               *uint16
		Klein                     uintptr
	}{Name: u("FalscherLauncher")}
	k.Groesse = uint32(unsafe.Sizeof(k))
	k.Proc = syscall.NewCallback(func(h, m, w, l uintptr) uintptr {
		if m == 0x3d && int32(l) == -25 { // WM_GETOBJECT, UiaRootObjectId
			fensterSelb = h
			r, _, _ := uiaKern.NewProc("UiaReturnRawElementProvider").Call(h, w, l, uintptr(unsafe.Pointer(&flaechen[0][0])))
			return r
		}
		r, _, _ := def.Call(h, m, w, l)
		return r
	})
	nutz32.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&k)))
	neues.Call(0, uintptr(unsafe.Pointer(k.Name)), uintptr(unsafe.Pointer(u(l[0]))), 0x10CF0000, 10, 10, 600, 500, 0, 0, 0, 0)
	var m [16]uint64
	for {
		if r, _, _ := nutz32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		nutz32.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&m)))
		nutz32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&m)))
	}
}

func TestDrueckenFenster(t *testing.T) {
	programme := t.TempDir()
	for _, v := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		t.Setenv(v, programme)
	}
	kopie := func(weg string) string {
		z := filepath.Join(programme, weg)
		ok(t, os.MkdirAll(filepath.Dir(z), 0o755))
		a, err := os.Open(os.Args[0])
		ok(t, err)
		defer a.Close()
		b, err := os.Create(z)
		ok(t, err)
		_, err = io.Copy(b, a)
		ok(t, err)
		ok(t, b.Close())
		return z
	}
	echt, fremd := kopie(`Minecraft Launcher\MinecraftLauncher.exe`), kopie(`Woanders\MinecraftLauncher.exe`)
	tauschen(t, &drueckenFrist, 7*time.Second)
	for _, f := range []struct {
		name, prog, inhalt, klicks string
		soll                       error
	}{
		{"gut", echt, "Minecraft Launcher|Spielen|Installieren|#Sharpness|SPIELEN", "SPIELEN\n", nil},
		{"Baum kommt später", echt, "!Minecraft Launcher|SPIELEN|#Sharpness fabric-loader-1-2", "SPIELEN\n", nil},
		{"Rückfrage", echt, "Minecraft Launcher|PLAY|Cancel|#Sharpness", "", errNichtEindeutig},
		{"ohne Bedienung", echt, "Minecraft Launcher|~SPIELEN|#Sharpness", "", errKeineBedienung},
		{"anderes Profil", echt, "Minecraft Launcher|SPIELEN|#Neueste Version", "", errFalschesProfil},
		{"nicht angemeldet", echt, "Minecraft Launcher|MICROSOFT LOGIN|#Sharpness", "", errMcAnmelden},
		{"gesperrt", echt, "Minecraft Launcher|-SPIELEN|#Sharpness", "", errKnopfAus},
		{"Demo", echt, "Minecraft Launcher|PLAY DEMO|BUY|INSTALL|#Sharpness", "", errKnopfFehlt},
		{"fremdes Programm", fremd, "Minecraft Launcher|SPIELEN|#Sharpness", "", errKeinFenster},
	} {
		t.Run(f.name, func(t *testing.T) {
			klicks := filepath.Join(t.TempDir(), "klicks.txt")
			c := exec.Command(f.prog, "-test.run=^TestHelferFenster$")
			c.Env = append(os.Environ(), "SHARPNESS_FENSTER="+f.inhalt, "SHARPNESS_KLICKS="+klicks)
			ok(t, c.Start())
			defer func() { c.Process.Kill(); c.Wait() }()
			start := time.Now()
			err := druecken(context.Background())
			time.Sleep(300 * time.Millisecond)
			b, _ := os.ReadFile(klicks)
			t.Logf("%v nach %s, Klicks %q", err, time.Since(start).Round(time.Millisecond), b)
			will(t, err == f.soll && string(b) == f.klicks, "falsch")
		})
	}
}
