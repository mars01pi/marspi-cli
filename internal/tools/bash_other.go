//go:build !unix

package tools

import "os/exec"

// Retain CommandContext's direct process cancellation on other platforms.
func configureShell(*exec.Cmd) {}
