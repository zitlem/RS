// Files: the helper can look through folders, send a file and take a copy of one.
// Everything sent or taken is shown in the person's window.
package main

import (
	"errors"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const (
	maxUpload  = 90 << 20 // Cloudflare stops an upload at 100 MB
	maxEntries = 2000
)

type entry struct {
	Name string `json:"name"`
	Dir  bool   `json:"dir"`
	Size int64  `json:"size"`
}

// resolve turns what the helper typed into a full path. "~" and relative paths start at home.
func resolve(path, home string) string {
	if path == "~" || strings.HasPrefix(path, "~/") || strings.HasPrefix(path, `~\`) {
		path = strings.TrimLeft(path[1:], `/\`)
	}
	if path == "" {
		return home
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(home, path)
	}
	return filepath.Clean(path)
}

// fileRequest checks the helper and gives the time a transfer needs.
func (s *session) fileRequest(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !s.allowed(r) || s.over() {
		fail(w, 403, "not allowed")
		return "", false
	}
	http.NewResponseController(w).SetReadDeadline(time.Time{}) // a large file takes a while
	home, err := os.UserHomeDir()
	if err != nil {
		fail(w, 500, err.Error())
		return "", false
	}
	return home, true
}

func (s *session) list(w http.ResponseWriter, r *http.Request) {
	home, ok := s.fileRequest(w, r)
	if !ok {
		return
	}
	dir := resolve(r.URL.Query().Get("dir"), home)
	found, err := os.ReadDir(dir)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	s.mu.Lock()
	quiet := time.Since(s.browsed) > 30*time.Second
	s.browsed = time.Now()
	s.mu.Unlock()
	if quiet {
		s.log.add("Helper is looking through your files")
	}
	entries := []entry{}
	for _, f := range found[:min(len(found), maxEntries)] {
		e := entry{Name: f.Name(), Dir: f.IsDir()}
		if info, err := f.Info(); err == nil {
			e.Size = info.Size()
			if info.Mode()&fs.ModeSymlink != 0 { // show where a link leads
				if target, err := os.Stat(filepath.Join(dir, e.Name)); err == nil {
					e.Dir, e.Size = target.IsDir(), target.Size()
				}
			}
		}
		entries = append(entries, e)
	}
	slices.SortStableFunc(entries, func(a, b entry) int {
		if a.Dir != b.Dir {
			if a.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	reply(w, 200, map[string]any{"dir": dir, "parent": filepath.Dir(dir), "separator": string(filepath.Separator),
		"entries": entries, "more": len(found) > maxEntries})
}

func (s *session) download(w http.ResponseWriter, r *http.Request) {
	home, ok := s.fileRequest(w, r)
	if !ok {
		return
	}
	path := resolve(r.URL.Query().Get("path"), home)
	info, err := os.Stat(path)
	if err == nil && !info.Mode().IsRegular() {
		err = errors.New("that is not a file")
	}
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	file, err := os.Open(path)
	if err != nil {
		fail(w, 404, err.Error())
		return
	}
	defer file.Close()
	s.log.add("Helper took a copy of %s (%d bytes)", path, info.Size())
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": info.Name()}))
	w.Header().Set("Cache-Control", "no-store")
	io.CopyN(w, file, info.Size())
}

// free creates name in dir, or "name (1)" and so on, so nothing is ever written over.
func free(dir, name string) (string, error) {
	extension := filepath.Ext(name)
	stem := strings.TrimSuffix(name, extension)
	for n := 0; n < 1000; n++ {
		path := filepath.Join(dir, name)
		if n > 0 {
			path = filepath.Join(dir, stem+" ("+strconv.Itoa(n)+")"+extension)
		}
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err == nil {
			return path, file.Close()
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("too many files with that name")
}

func (s *session) upload(w http.ResponseWriter, r *http.Request) {
	home, ok := s.fileRequest(w, r)
	if !ok {
		return
	}
	query := r.URL.Query()
	name := query.Get("name")
	if !filepath.IsLocal(name) || strings.ContainsAny(name, `/\:`) || name == "." {
		fail(w, 400, "that is not a file name")
		return
	}
	dir := filepath.Join(home, "Downloads")
	if asked := query.Get("dir"); asked != "" {
		dir = resolve(asked, home)
	} else if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		dir = home
	}
	part, err := os.CreateTemp(dir, ".rsd-upload-*")
	if err != nil {
		fail(w, 400, err.Error())
		return
	}
	defer os.Remove(part.Name()) // nothing left behind if this fails
	n, err := io.Copy(part, http.MaxBytesReader(w, r.Body, maxUpload))
	if closeErr := part.Close(); err == nil {
		err = closeErr
	}
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		fail(w, 413, "a file can be at most 90 MB")
		return
	case err != nil:
		fail(w, 400, err.Error())
		return
	}
	path, err := free(dir, name)
	if err == nil {
		os.Chmod(part.Name(), 0o644)
		err = os.Rename(part.Name(), path)
	}
	if err != nil {
		fail(w, 500, err.Error())
		return
	}
	s.log.add("Helper sent you a file: %s (%d bytes)", path, n)
	reply(w, 200, map[string]any{"path": path, "bytes": n})
}
