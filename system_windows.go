package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

func leise(c *exec.Cmd) *exec.Cmd {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x08000000}
	return c
}

func ramGesamt() int {
	var m struct {
		Laenge, Last                uint32
		Gesamt, Frei, A, B, C, D, E uint64
	}
	m.Laenge = uint32(unsafe.Sizeof(m))
	r, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GlobalMemoryStatusEx").Call(uintptr(unsafe.Pointer(&m)))
	if r == 0 {
		return 0
	}
	return int((m.Gesamt + 1<<29) >> 30)
}

var shellExecute = syscall.NewLazyDLL("shell32.dll").NewProc("ShellExecuteW")

// oeffne macht dasselbe wie ein Doppelklick im Explorer.
func oeffne(ziel string) error {
	z, err := syscall.UTF16PtrFromString(ziel)
	if err != nil {
		return err
	}
	if r, _, _ := shellExecute.Call(0, 0, uintptr(unsafe.Pointer(z)), 0, 0, 1); r <= 32 {
		return errors.New("Windows konnte das nicht öffnen.")
	}
	return nil
}

func fensterProgramm() string {
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LocalAppData"} {
		for _, r := range []string{`Microsoft\Edge\Application\msedge.exe`, `Google\Chrome\Application\chrome.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`} {
			if d := os.Getenv(v); d != "" {
				if p := filepath.Join(d, r); datei(p) {
					return p
				}
			}
		}
	}
	return ""
}

func mcLauncherLaeuft() bool {
	h, err := syscall.CreateToolhelp32Snapshot(syscall.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(h)
	var p syscall.ProcessEntry32
	p.Size = uint32(unsafe.Sizeof(p))
	for err = syscall.Process32First(h, &p); err == nil; err = syscall.Process32Next(h, &p) {
		if n := strings.ToLower(syscall.UTF16ToString(p.ExeFile[:])); n == "minecraftlauncher.exe" || n == "minecraft.exe" {
			return true
		}
	}
	return false
}

const storeID = `Microsoft.4297127D64EC6_8wekyb3d8bbwe`

func mcLauncherPfad() string {
	for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles"} {
		if p := filepath.Join(os.Getenv(v), "Minecraft Launcher", "MinecraftLauncher.exe"); datei(p) {
			return p
		}
	}
	if d := filepath.Join(os.Getenv("LocalAppData"), "Packages", storeID); ordner(d) {
		return "store"
	}
	return ""
}

func starteMcLauncher() error {
	p := mcLauncherPfad()
	switch p {
	case "":
		return errKeinLauncher
	case "store":
		return oeffne(`shell:AppsFolder\` + storeID + `!Minecraft`)
	}
	return exec.Command(p).Start()
}
