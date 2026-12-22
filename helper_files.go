// The helper's side of files and ending the session.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// transfer sends a request that may take a long time, so it has no time limit.
func (h helper) transfer(method, route string, body io.Reader, size int64) (*http.Response, error) {
	session, err := h.load()
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequest(method, session.URL+route, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
	}
	req.Header.Set("User-Agent", "rsd-helper")
	req.Header.Set("X-Support-Token", session.Token)
	response, err := (&http.Client{Transport: client.Transport}).Do(req)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != 200 {
		defer response.Body.Close()
		text, _ := io.ReadAll(io.LimitReader(response.Body, 300))
		return nil, httpError{response.StatusCode, strings.TrimSpace(string(text))}
	}
	return response, nil
}

func (h helper) get(remote, local string) (int, error) {
	if local == "" { // their path may use either kind of slash
		local = path.Base(strings.ReplaceAll(remote, `\`, "/"))
	}
	response, err := h.transfer("GET", "/file?path="+url.QueryEscape(remote), nil, 0)
	if err != nil {
		return 1, err
	}
	defer response.Body.Close()
	file, err := os.OpenFile(local, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return 1, err // never written over
	}
	n, err := io.Copy(file, response.Body)
	if err = errors.Join(err, file.Close()); err != nil {
		os.Remove(local) // half a file
		return 1, err
	}
	fmt.Fprintf(h.out, "Saved %s (%d bytes).\n", local, n)
	return 0, nil
}

func (h helper) put(local, folder string) (int, error) {
	file, err := os.Open(local)
	if err != nil {
		return 1, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return 1, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxUpload {
		return 1, errors.New("only a single file of at most 90 MB can be sent")
	}
	query := url.Values{"name": {filepath.Base(local)}, "dir": {folder}}
	response, err := h.transfer("POST", "/file?"+query.Encode(), file, info.Size())
	if err != nil {
		return 1, err
	}
	defer response.Body.Close()
	var done struct{ Path string }
	if err := json.NewDecoder(response.Body).Decode(&done); err != nil {
		return 1, err
	}
	fmt.Fprintf(h.out, "Sent. On their computer: %s\n", done.Path)
	return 0, nil
}

func (h helper) end() (int, error) {
	response, err := h.transfer("POST", "/end", nil, 0)
	if err != nil {
		return 1, err
	}
	response.Body.Close()
	fmt.Fprintln(h.out, "The session is over.")
	return 0, nil
}
