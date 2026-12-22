package main

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"time"
)

const releases = "https://github.com/cloudflare/cloudflared/releases/latest/download/"

// asset is the name of Cloudflare's download for a system.
func asset(goos, goarch string) string {
	switch goos {
	case "windows":
		return "cloudflared-windows-amd64.exe" // there is no arm64 build; Windows emulates this one
	case "darwin":
		return "cloudflared-darwin-" + goarch + ".tgz"
	default:
		return "cloudflared-linux-" + goarch
	}
}

// findCloudflared uses an installed cloudflared, or downloads one into dir.
func findCloudflared(ctx context.Context, dir string) (string, error) {
	if path, err := exec.LookPath("cloudflared"); err == nil {
		return path, nil
	}
	name := "cloudflared"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	fmt.Println("Downloading cloudflared from Cloudflare's GitHub releases...")
	if err := download(ctx, releases+asset(runtime.GOOS, runtime.GOARCH), path); err != nil {
		return "", fmt.Errorf("could not download cloudflared: %w", err)
	}
	return path, nil
}

func download(ctx context.Context, url, path string) error {
	request, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		return err
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != 200 {
		return errors.New(response.Status)
	}
	var source io.Reader = response.Body
	if strings.HasSuffix(url, ".tgz") {
		if source, err = fromTarball(response.Body, "cloudflared"); err != nil {
			return err
		}
	}
	part, err := os.OpenFile(path+".part", os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o700)
	if err != nil {
		return err
	}
	_, err = io.Copy(part, source)
	if closeErr := part.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(path+".part", path)
}

func fromTarball(r io.Reader, name string) (io.Reader, error) {
	unzipped, err := gzip.NewReader(r)
	if err != nil {
		return nil, err
	}
	archive := tar.NewReader(unzipped)
	for {
		header, err := archive.Next()
		if err != nil {
			return nil, fmt.Errorf("%s not found in the download: %w", name, err)
		}
		if header.Typeflag == tar.TypeReg && filepath.Base(header.Name) == name {
			return archive, nil
		}
	}
}

var linkPattern = regexp.MustCompile(`https://[a-z0-9-]+\.trycloudflare\.com`)

func findLink(text string) string {
	for _, link := range linkPattern.FindAllString(text, -1) {
		if link != "https://api.trycloudflare.com" {
			return link
		}
	}
	return ""
}

// linkWatcher reads cloudflared's messages until the link appears.
type linkWatcher struct {
	mu    sync.Mutex
	text  string
	found chan string
}

func (w *linkWatcher) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.found != nil {
		w.text += string(p)
		if link := findLink(w.text); link != "" {
			w.found <- link
			w.found, w.text = nil, ""
		}
	}
	return len(p), nil
}

type tunnel struct {
	url    string
	cmd    *exec.Cmd
	exited chan struct{}
}

func (t *tunnel) close() {
	t.cmd.Process.Kill()
	<-t.exited
}

func openTunnel(ctx context.Context, cloudflared, local string) (*tunnel, error) {
	found := make(chan string, 1)
	cmd := exec.Command(cloudflared, "tunnel", "--no-autoupdate", "--url", local)
	cmd.Stderr = &linkWatcher{found: found}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	t := &tunnel{cmd: cmd, exited: make(chan struct{})}
	go func() { cmd.Wait(); close(t.exited) }()
	select {
	case t.url = <-found:
		return t, nil
	case <-t.exited:
	case <-ctx.Done():
	case <-time.After(40 * time.Second):
	}
	t.close()
	return nil, errors.New("Cloudflare did not give a link; check the internet connection and try again")
}
