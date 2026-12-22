// "rsd shell": a prompt that feels like a remote shell. Each command still runs on its
// own, so the folder is carried from one to the next by the helper's side.
package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"
)

type remoteShell struct {
	h       helper
	session savedSession
	folder  string
}

func (r *remoteShell) do(command string) (int, error) {
	var reply result
	body := map[string]any{"command": command, "timeout": maxSeconds, "folder": r.folder}
	if err := request(r.session.URL+"/run", r.session.Token, body, &reply); err != nil {
		return 1, err
	}
	if reply.Folder != "" {
		r.folder = reply.Folder
	}
	if output := reply.Stdout; output != "" {
		fmt.Fprint(r.h.out, strings.TrimSuffix(output, "\n")+"\n")
	}
	io.WriteString(r.h.errOut, reply.Stderr)
	if reply.TimedOut {
		fmt.Fprintf(r.h.errOut, "Stopped: a command can run for %d seconds.\n", maxSeconds)
		return 124, nil
	}
	return reply.ExitCode, nil
}

func (r *remoteShell) prompt() string {
	if r.session.Shell == "powershell" {
		return "PS " + r.folder + "> "
	}
	return r.folder + "$ "
}

// lineReader reads one line at a time, with editing and history when it is a terminal.
func lineReader(input *os.File) func(prompt string) (string, error) {
	fd := int(input.Fd())
	if !term.IsTerminal(fd) {
		lines := bufio.NewScanner(input)
		return func(string) (string, error) {
			if !lines.Scan() {
				return "", io.EOF
			}
			return lines.Text(), nil
		}
	}
	editor := term.NewTerminal(struct {
		io.Reader
		io.Writer
	}{input, os.Stdout}, "")
	return func(prompt string) (string, error) {
		// Only while typing: a command's output and Ctrl+C behave as usual.
		old, err := term.MakeRaw(fd)
		if err != nil {
			return "", err
		}
		defer term.Restore(fd, old)
		if width, height, err := term.GetSize(int(os.Stdout.Fd())); err == nil && width > 0 && height > 0 {
			editor.SetSize(width, height)
		}
		editor.SetPrompt(prompt)
		return editor.ReadLine()
	}
}

func (h helper) shell(read func(prompt string) (string, error)) (int, error) {
	session, err := h.load()
	if err != nil {
		return 1, err
	}
	if session.Shell == "" {
		return 1, errors.New(`connect again first: "rsd connect <link> <code>"`)
	}
	r := &remoteShell{h: h, session: session}
	if _, err := r.do(""); err != nil { // finds their home folder
		return 1, err
	}
	if r.folder == "" {
		fmt.Fprintln(h.errOut, "Their RSD is too old to remember folders; each command starts fresh.")
	}
	fmt.Fprintf(h.errOut, "Commands run in %s on their computer. \"gui\" shows the screen, \"exit\" leaves.\n", session.Shell)
	last := 0
	for {
		line, err := read(r.prompt())
		if errors.Is(err, io.EOF) {
			fmt.Fprintln(h.errOut)
			return last, nil
		}
		if err != nil {
			return 1, err
		}
		switch strings.TrimSpace(line) {
		case "":
		case "exit", "quit":
			return last, nil
		case "gui":
			if _, err := h.gui(); err != nil {
				fmt.Fprintln(h.errOut, "RSD:", err)
			}
		default:
			last, err = r.do(line)
			var status httpError
			if errors.As(err, &status) && status.status == 403 {
				return 1, errors.New("access has ended")
			}
			if err != nil {
				fmt.Fprintln(h.errOut, "RSD:", err)
			}
		}
	}
}
