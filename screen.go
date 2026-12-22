// Screen view: the helper's page asks over and over, and gets back only the parts
// of the screen that changed since it last asked.
package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/draw"
	"image/jpeg"
	"net/http"
	"strconv"
	"time"
)

const (
	tileSize    = 128
	jpegQuality = 70
	frameGap    = 80 * time.Millisecond // at most about 12 looks a second
	idleWait    = 2 * time.Second       // how long to wait for something to change
)

// changed returns the areas of now that differ from before: whole tiles, with
// neighbours in a row joined. All of now is returned when there is nothing to compare.
func changed(before, now *image.RGBA) []image.Rectangle {
	bounds := now.Bounds()
	all := before == nil || before.Bounds() != bounds
	var areas []image.Rectangle
	for y := bounds.Min.Y; y < bounds.Max.Y; y += tileSize {
		var run image.Rectangle
		for x := bounds.Min.X; x < bounds.Max.X; x += tileSize {
			tile := image.Rect(x, y, x+tileSize, y+tileSize).Intersect(bounds)
			if all || differs(before, now, tile) {
				run = run.Union(tile)
			} else if !run.Empty() {
				areas, run = append(areas, run), image.Rectangle{}
			}
		}
		if !run.Empty() {
			areas = append(areas, run)
		}
	}
	return areas
}

func differs(a, b *image.RGBA, area image.Rectangle) bool {
	width := area.Dx() * 4
	for y := area.Min.Y; y < area.Max.Y; y++ {
		i, j := a.PixOffset(area.Min.X, y), b.PixOffset(area.Min.X, y)
		if !bytes.Equal(a.Pix[i:i+width], b.Pix[j:j+width]) {
			return true
		}
	}
	return false
}

// pack writes a frame: width, height and tile count, then for each tile its
// position, size in bytes and JPEG. Numbers are big endian.
func pack(img *image.RGBA, areas []image.Rectangle) ([]byte, error) {
	var out, one bytes.Buffer
	put := func(v any) { binary.Write(&out, binary.BigEndian, v) }
	put([3]uint16{uint16(img.Bounds().Dx()), uint16(img.Bounds().Dy()), uint16(len(areas))})
	for _, area := range areas {
		one.Reset()
		if err := jpeg.Encode(&one, img.SubImage(area), &jpeg.Options{Quality: jpegQuality}); err != nil {
			return nil, err
		}
		put([2]uint16{uint16(area.Min.X), uint16(area.Min.Y)})
		put(uint32(one.Len()))
		out.Write(one.Bytes())
	}
	return out.Bytes(), nil
}

// monitor cuts one monitor out of the picture of them all, when asked for by number.
func (s *session) monitor(img *image.RGBA, wanted string) (*image.RGBA, int, int, int) {
	var areas []image.Rectangle
	if s.monitors != nil {
		areas = s.monitors()
	}
	n, err := strconv.Atoi(wanted)
	if err != nil || n < 1 || n > len(areas) {
		return img, 0, 0, max(1, len(areas))
	}
	area := areas[n-1].Intersect(img.Bounds())
	if area.Empty() {
		return img, 0, 0, len(areas)
	}
	out := image.NewRGBA(image.Rect(0, 0, area.Dx(), area.Dy()))
	draw.Draw(out, out.Bounds(), img, area.Min, draw.Src)
	return out, area.Min.X, area.Min.Y, len(areas)
}

func (s *session) screen(w http.ResponseWriter, r *http.Request) {
	if !s.allowed(r) {
		fail(w, 403, "not allowed")
		return
	}
	if s.grab == nil {
		fail(w, 404, "screen view is not available on this system yet")
		return
	}
	s.viewing.Lock() // one look at a time
	defer s.viewing.Unlock()
	if r.URL.Query().Has("full") {
		s.shown = nil
	}
	if time.Since(s.viewed) > 30*time.Second {
		s.log.add("Helper is looking at your screen")
	}
	for waited := time.Now(); ; {
		if s.over() {
			fail(w, 403, "access has ended")
			return
		}
		time.Sleep(time.Until(s.viewed.Add(frameGap)))
		s.viewed = time.Now()
		now, err := s.grab()
		if err != nil {
			fail(w, 503, err.Error())
			return
		}
		now, left, top, count := s.monitor(now, r.URL.Query().Get("monitor"))
		areas := changed(s.shown, now)
		if len(areas) == 0 && time.Since(waited) < idleWait && r.Context().Err() == nil {
			continue
		}
		data, err := pack(now, areas)
		if err != nil {
			fail(w, 500, err.Error())
			return
		}
		s.shown = now
		w.Header().Set("Content-Type", "application/octet-stream")
		w.Header().Set("X-Monitors", strconv.Itoa(count))
		w.Header().Set("X-Left", strconv.Itoa(left)) // where this picture is on their screen
		w.Header().Set("X-Top", strconv.Itoa(top))
		w.Header().Set("Cache-Control", "no-store")
		w.Write(data)
		return
	}
}
