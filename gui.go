// "rsd gui": the screen, mouse and keyboard in a window of their own, using the same
// session as the terminal. The window is Chrome or Edge without its address bar.
package main

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// browsers lists the programs that can show a page as a window of its own.
func browsers() []string {
	switch runtime.GOOS {
	case "darwin":
		var found []string
		for _, name := range []string{"Google Chrome", "Microsoft Edge", "Brave Browser", "Chromium"} {
			found = append(found, "/Applications/"+name+".app/Contents/MacOS/"+name)
		}
		return found
	case "windows":
		var found []string
		for _, root := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), os.Getenv("LocalAppData")} {
			if root != "" {
				found = append(found, filepath.Join(root, `Google\Chrome\Application\chrome.exe`),
					filepath.Join(root, `Microsoft\Edge\Application\msedge.exe`))
			}
		}
		return found
	}
	return []string{"google-chrome", "chromium", "chromium-browser", "microsoft-edge", "brave-browser"}
}

// openWindow shows address in a window of its own, or else in the usual browser.
var openWindow = func(address string) error {
	for _, name := range browsers() {
		if path, err := exec.LookPath(name); err == nil {
			return launch(exec.Command(path, "--app="+address))
		}
	}
	switch runtime.GOOS {
	case "darwin":
		return launch(exec.Command("open", address))
	case "windows":
		return launch(exec.Command("rundll32", "url.dll,FileProtocolHandler", address))
	}
	return launch(exec.Command("xdg-open", address))
}

func launch(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// handOff gives the window the token without putting it on a command line, where other
// users of this computer could read it: a local address that redirects once.
func handOff(target string, wait time.Duration) (string, <-chan struct{}, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", nil, err
	}
	path := "/" + secret(16)
	done := make(chan struct{})
	taken := make(chan struct{}, 1)
	server := &http.Server{ReadHeaderTimeout: 5 * time.Second}
	server.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		select {
		case taken <- struct{}{}:
			http.Redirect(w, r, target, http.StatusFound)
		default:
			http.NotFound(w, r)
		}
	})
	go server.Serve(listener)
	go func() {
		defer close(done)
		select {
		case <-taken:
			taken <- struct{}{}
			time.Sleep(time.Second) // let the reply arrive
		case <-time.After(wait):
		}
		server.Close()
	}()
	return "http://" + listener.Addr().String() + path, done, nil
}

func (h helper) gui() (int, error) {
	session, err := h.load()
	if err != nil {
		return 1, err
	}
	var on struct {
		Screen *bool `json:"screen"`
	}
	if err := request(session.URL+"/alive", session.Token, nil, &on); err != nil {
		return 1, err
	}
	if on.Screen == nil {
		return 1, errors.New("their RSD is too old for this; open the link in a browser instead")
	}
	address, done, err := handOff(session.URL+"/#token="+url.QueryEscape(session.Token), 20*time.Second)
	if err != nil {
		return 1, err
	}
	if err := openWindow(address); err != nil {
		return 1, fmt.Errorf("could not open a window: %w", err)
	}
	if !*on.Screen {
		fmt.Fprintln(h.errOut, "Their system does not share its screen; the window has commands and files.")
	}
	<-done
	return 0, nil
}
