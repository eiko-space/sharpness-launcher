//go:build !windows

package main

import (
	"context"
	"os/exec"
)

func druecken(context.Context) error { return errNurWindows }
func versteckt(*exec.Cmd)            {}
