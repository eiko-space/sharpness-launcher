package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"syscall"
	"unicode/utf16"
)

// verweis legt eine Verzeichnisverbindung an (wie "mklink /J"). Dafür braucht Windows keine Admin-Rechte.
func verweis(von, nach string) error {
	nach, err := filepath.Abs(nach)
	if err != nil {
		return err
	}
	if err := os.Mkdir(von, 0o755); err != nil {
		return err
	}
	if err := verbindungSetzen(von, nach); err != nil {
		os.Remove(von)
		return err
	}
	return nil
}

func verbindungSetzen(von, nach string) error {
	const verbindung, setzen, selbst = 0xA0000003, 0x900A4, 0x00200000 | 0x02000000
	echt, schoen := utf16.Encode([]rune(`\??\`+nach)), utf16.Encode([]rune(nach))
	n := 8 + (len(echt)+1+len(schoen)+1)*2
	b := binary.LittleEndian.AppendUint32(nil, verbindung)
	for _, x := range []int{n, 0, 0, len(echt) * 2, (len(echt) + 1) * 2, len(schoen) * 2} {
		b = binary.LittleEndian.AppendUint16(b, uint16(x))
	}
	for _, t := range [][]uint16{echt, {0}, schoen, {0}} {
		for _, x := range t {
			b = binary.LittleEndian.AppendUint16(b, x)
		}
	}
	z, err := syscall.UTF16PtrFromString(von)
	if err != nil {
		return err
	}
	h, err := syscall.CreateFile(z, syscall.GENERIC_WRITE, 0, nil, syscall.OPEN_EXISTING, selbst, 0)
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(h)
	var weg uint32
	return syscall.DeviceIoControl(h, setzen, &b[0], uint32(len(b)), nil, 0, &weg, nil)
}
