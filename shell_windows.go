package main

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"os/exec"
	"strconv"
	"unicode/utf16"
)

const shellName = "powershell"

func shellCommand(ctx context.Context, command string) *exec.Cmd {
	script := "$ProgressPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8\n" + command
	var raw []byte
	for _, unit := range utf16.Encode([]rune(script)) {
		raw = binary.LittleEndian.AppendUint16(raw, unit)
	}
	cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive",
		"-OutputFormat", "Text", "-EncodedCommand", base64.StdEncoding.EncodeToString(raw))
	cmd.Cancel = func() error {
		return exec.Command("taskkill.exe", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid)).Run()
	}
	return cmd
}

func exitCode(cmd *exec.Cmd) int { return cmd.ProcessState.ExitCode() }
