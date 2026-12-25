//go:build !windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// Außerhalb von Windows (nur zum Entwickeln) schützt allein das Dateirecht 0600, das schreiben() setzt.
func verschluesseln(b []byte) ([]byte, error) { return b, nil }
func entschluesseln(b []byte) ([]byte, error) { return b, nil }

func losgeloest(c *exec.Cmd) { c.SysProcAttr = &syscall.SysProcAttr{Setsid: true} }

func platteVoll(err error) bool { return errors.Is(err, syscall.ENOSPC) }

func verweis(von, nach string) error { return os.Symlink(nach, von) }
