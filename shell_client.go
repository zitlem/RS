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

const folderMark = "__rsd_folder__"

func quoteSh(s string) string         { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
func quotePowerShell(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// inFolder wraps a command so that it runs in folder and then says where it ended up.
func inFolder(shell, folder, command string) string {
	mark := folderMark + secret(4)
	if shell == "powershell" {
		where := "$HOME"
		if folder != "" {
			where = quotePowerShell(folder)
		}
		return "#" + mark + "\nSet-Location -LiteralPath " + where + "\n$rsdOk = $true\ntry {\n" + command +
			"\n$rsdOk = $?\n} finally {\n\"`n" + mark + "$((Get-Location).ProviderPath)\"\n}\nif (-not $rsdOk) { exit 1 }"
	}
	where := `"$HOME"`
	if folder != "" {
		where = quoteSh(folder)
	}
	// The trap still reports the folder when the command itself calls exit.
	return "#" + mark + "\ntrap 'printf \"\\n" + mark + "%s\" \"$PWD\"' EXIT\ncd " + where + "\n" + command
}

// outcome splits a reply into what the command printed and the folder it left off in.
func outcome(wrapped, stdout string) (output, folder string) {
	mark, _, _ := strings.Cut(strings.TrimPrefix(wrapped, "#"), "\n")
	at := strings.LastIndex(stdout, mark)
	if at < 0 {
		return stdout, ""
	}
	output = strings.TrimSuffix(strings.TrimSuffix(stdout[:at], "\n"), "\r")
	return output, strings.TrimSpace(stdout[at+len(mark):])
}

type remoteShell struct {
	h       helper
	session savedSession
	folder  string
}

func (r *remoteShell) do(command string) (int, error) {
	wrapped := inFolder(r.session.Shell, r.folder, command)
	var reply result
	body := map[string]any{"command": wrapped, "timeout": maxSeconds}
	if err := request(r.session.URL+"/run", r.session.Token, body, &reply); err != nil {
		return 1, err
	}
	output, folder := outcome(wrapped, reply.Stdout)
	if folder != "" {
		r.folder = folder
	}
	if output != "" {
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
