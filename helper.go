// The helper's side: connect to the person's link, then send commands.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const usage = `Usage:
  rsd [-minutes 60]                   get help: show a link and a code
  rsd connect <link> <code>           help someone: connect to their computer
  rsd shell                          type commands there, like ssh
  rsd gui                            see and control their screen in a window
  rsd run "<command>" [timeout secs]  run a command there
  rsd get <their file> [save as]      take a copy of a file
  rsd put <your file> [their folder]  send a file (to their Downloads folder)
  rsd end                             end the session
  rsd mcp                             give an AI assistant these as tools

The helper can also just open the link in a browser and enter the code.
Send PowerShell to Windows and shell commands to Mac and Linux. "connect" says which.`

// helper holds what the helper's commands need, so tests can replace it.
type helper struct {
	sessionFile string
	saved       *savedSession // when set, the session is kept here and not in a file
	out, errOut io.Writer
	wait        time.Duration // how long to wait for the person to accept
	pause       time.Duration
	newLink     time.Duration // how long to keep trying a link whose name is not known yet
}

type savedSession struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	Shell string `json:"shell"`         // what their commands run in
	Pin   string `json:"pin,omitempty"` // their certificate's fingerprint, in local mode
}

type httpError struct {
	status int
	body   string
}

func (e httpError) Error() string { return fmt.Sprintf("HTTP %d: %s", e.status, e.body) }

var client = &http.Client{Timeout: 100 * time.Second, Transport: tunnelTransport}

// request sends body as JSON, or a GET when there is none, and decodes the reply into out.
func request(url, token string, body, out any) error {
	method, content := "GET", io.Reader(nil)
	if body != nil {
		data, err := json.Marshal(body)
		if err != nil {
			return err
		}
		method, content = "POST", bytes.NewReader(data)
	}
	req, err := http.NewRequest(method, url, content)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "rsd-helper")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Support-Token", token)
	response, err := client.Do(req)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		text, _ := io.ReadAll(io.LimitReader(response.Body, 300))
		return httpError{response.StatusCode, strings.TrimSpace(string(text))}
	}
	return json.NewDecoder(response.Body).Decode(out)
}

// stillWaiting is true when the Accept prompt has simply not been answered yet.
func stillWaiting(err error) bool {
	var status httpError
	if errors.As(err, &status) {
		return status.status == 524 // Cloudflare's "still waiting"
	}
	var network net.Error
	return errors.As(err, &network) && network.Timeout()
}

func (h helper) connect(url, code string) (int, error) {
	url, pin, err := splitPin(url)
	if err != nil {
		return 1, err
	}
	client.Transport = pinnedTransport(pin)
	var asked struct {
		RequestID string `json:"request_id"`
	}
	// A link that was just made can take a while to be known. Nothing has reached
	// them yet when the name is not found, so asking again is safe.
	for began, said := time.Now(), false; ; time.Sleep(h.pause) {
		err := request(url+"/connect", "", map[string]string{"code": code}, &asked)
		var lookup *net.DNSError
		if errors.As(err, &lookup) && time.Since(began) < h.newLink {
			if !said {
				said = true
				fmt.Fprintln(h.out, "Waiting for the new link to start working...")
			}
			continue
		}
		if err != nil {
			return 1, err
		}
		break
	}
	fmt.Fprintln(h.out, "Waiting for them to accept...")
	for deadline := time.Now().Add(h.wait); time.Now().Before(deadline); time.Sleep(h.pause) {
		var reply struct {
			State       string `json:"state"`
			Token       string `json:"token"`
			SecondsLeft int    `json:"seconds_left"`
			System      string `json:"system"`
			Shell       string `json:"shell"`
		}
		switch err := request(url+"/connect/"+asked.RequestID, "", nil, &reply); {
		case stillWaiting(err):
			continue
		case err != nil:
			return 1, err
		}
		switch reply.State {
		case "accepted":
			if err := h.save(savedSession{url, reply.Token, reply.Shell, pin}); err != nil {
				return 1, err
			}
			left := fmt.Sprintf("%d seconds left.", reply.SecondsLeft)
			if reply.SecondsLeft < 0 {
				left = "No time limit."
			}
			fmt.Fprintf(h.out, "Accepted. %s\nTheir system: %s. Send %s commands.\n", left, reply.System, reply.Shell)
			return 0, nil
		case "denied":
			fmt.Fprintln(h.out, "Refused.")
			return 1, nil
		}
	}
	fmt.Fprintln(h.out, "No answer within five minutes.")
	return 1, nil
}

// save keeps the token where only this user can read it.
func (h helper) save(s savedSession) error {
	if h.saved != nil {
		*h.saved = s
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.sessionFile), 0o700); err != nil {
		return err
	}
	data, err := json.Marshal(s)
	if err != nil {
		return err
	}
	os.Remove(h.sessionFile) // an old file keeps its old permissions
	return os.WriteFile(h.sessionFile, data, 0o600)
}

func (h helper) load() (session savedSession, err error) {
	defer func() {
		if err == nil {
			client.Transport = pinnedTransport(session.Pin)
		}
	}()
	if h.saved != nil {
		return *h.saved, nil
	}
	data, err := os.ReadFile(h.sessionFile)
	if errors.Is(err, os.ErrNotExist) {
		return session, errors.New(`not connected; use "rsd connect <link> <code>" first`)
	}
	if err != nil {
		return session, err
	}
	return session, json.Unmarshal(data, &session)
}

func (h helper) run(command string, timeout int) (int, error) {
	session, err := h.load()
	if err != nil {
		return 1, err
	}
	var reply result
	body := map[string]any{"command": command, "timeout": timeout}
	if err := request(session.URL+"/run", session.Token, body, &reply); err != nil {
		return 1, err
	}
	io.WriteString(h.out, reply.Stdout)
	io.WriteString(h.errOut, reply.Stderr)
	if reply.TimedOut {
		return 124, nil
	}
	return reply.ExitCode, nil
}

// command handles "connect" and "run".
func (h helper) command(args []string) int {
	code, err := 2, error(nil)
	switch {
	case args[0] == "connect" && len(args) == 3:
		code, err = h.connect(args[1], args[2])
	case args[0] == "run" && len(args) == 2:
		code, err = h.run(args[1], 60)
	case args[0] == "run" && len(args) == 3:
		seconds, bad := strconv.Atoi(args[2])
		if bad != nil {
			fmt.Fprintln(h.errOut, usage)
			return 2
		}
		code, err = h.run(args[1], seconds)
	case args[0] == "get" && (len(args) == 2 || len(args) == 3):
		code, err = h.get(args[1], append(args, "")[2])
	case args[0] == "put" && (len(args) == 2 || len(args) == 3):
		code, err = h.put(args[1], append(args, "")[2])
	case args[0] == "shell" && len(args) == 1:
		code, err = h.shell(lineReader(os.Stdin))
	case args[0] == "gui" && len(args) == 1:
		code, err = h.gui()
	case args[0] == "end" && len(args) == 1:
		code, err = h.end()
	default:
		fmt.Fprintln(h.errOut, usage)
	}
	if err != nil {
		fmt.Fprintln(h.errOut, "RSD:", err)
		var lookup *net.DNSError
		if errors.As(err, &lookup) {
			fmt.Fprintln(h.errOut, "A new link can take a few seconds to work. Try again.")
		}
	}
	return code
}
