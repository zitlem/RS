package main

import (
	"context"
	"io"
	"os"
	"strings"
	"time"
)

type result struct {
	ExitCode int    `json:"exit_code"`
	TimedOut bool   `json:"timed_out"`
	Stdout   string `json:"stdout"`
	Stderr   string `json:"stderr"`
	Folder   string `json:"folder,omitempty"` // where it ended up, when asked for
}

// runCommand runs one command and kills it, with everything it started, when the
// time is up or ctx ends. Output goes to files, so a program the command leaves
// running cannot hold up the reply.
func runCommand(ctx context.Context, command string, limit time.Duration) result {
	out, err := os.CreateTemp("", "rsd-out-*")
	if err != nil {
		return result{ExitCode: 1, Stderr: err.Error()}
	}
	defer discard(out)
	errFile, err := os.CreateTemp("", "rsd-err-*")
	if err != nil {
		return result{ExitCode: 1, Stderr: err.Error()}
	}
	defer discard(errFile)

	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	cmd := shellCommand(ctx, command) // no Stdin: nothing can wait for typing
	cmd.Stdout, cmd.Stderr = out, errFile
	if err := cmd.Start(); err != nil {
		return result{ExitCode: 1, Stderr: err.Error()}
	}
	cmd.Wait()
	res := result{ExitCode: exitCode(cmd), Stdout: readOutput(out), Stderr: plainErrors(readOutput(errFile))}
	if ctx.Err() != nil {
		res.ExitCode, res.TimedOut = 1, true
	}
	return res
}

func readOutput(f *os.File) string {
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		return ""
	}
	data, _ := io.ReadAll(io.LimitReader(f, maxOutput))
	return strings.ToValidUTF8(string(data), "\uFFFD")
}

func discard(f *os.File) { // our own temp files
	f.Close()
	os.Remove(f.Name())
}
