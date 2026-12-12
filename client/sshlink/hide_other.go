//go:build !windows

package sshlink

import "os/exec"

func hideWindow(*exec.Cmd) {}
