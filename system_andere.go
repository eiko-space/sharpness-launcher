//go:build !windows

package main

import (
	"os"
	"os/exec"
	"strings"
)

func ramGesamt() int           { return 16 }
func oeffne(ziel string) error { return exec.Command("xdg-open", ziel).Start() }
func fensterProgramm() string  { return "" }

// Auf anderen Systemen wird der Minecraft Launcher nur für Tests nachgestellt.
func mcLauncherLaeuft() bool { return os.Getenv("SHARPNESS_LAEUFT") == "1" }
func mcLauncherPfad() string { return os.Getenv("SHARPNESS_MCLAUNCHER") }
func starteMcLauncher() error {
	p := strings.Fields(mcLauncherPfad())
	if len(p) == 0 {
		return errKeinLauncher
	}
	return exec.Command(p[0], p[1:]...).Start()
}
