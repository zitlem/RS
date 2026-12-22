// A single picture of one monitor, small enough for an AI assistant to read.
package main

import (
	"bytes"
	"image"
	"image/draw"
	"image/jpeg"
	"net/http"
	"strconv"
	"time"
)

const shotEdge = 1280 // longest side of a picture

// shot is the reply: the picture, and which part of the screen it shows.
type shot struct {
	JPEG     []byte `json:"jpeg"`
	Width    int    `json:"width"` // of the picture
	Height   int    `json:"height"`
	Left     int    `json:"left"` // where that part is on the screen, in screen pixels
	Top      int    `json:"top"`
	FullW    int    `json:"full_width"`
	FullH    int    `json:"full_height"`
	Monitor  int    `json:"monitor"` // counted from 1
	Monitors int    `json:"monitors"`
}

// shrink copies area of img, averaging pixels so that neither side exceeds edge.
func shrink(img *image.RGBA, area image.Rectangle, edge int) *image.RGBA {
	w, h := area.Dx(), area.Dy()
	if long := max(w, h); long > edge {
		w, h = max(1, w*edge/long), max(1, h*edge/long)
	}
	out := image.NewRGBA(image.Rect(0, 0, w, h))
	if w == area.Dx() && h == area.Dy() {
		draw.Draw(out, out.Bounds(), img, area.Min, draw.Src)
		return out
	}
	for y := range h {
		y0, y1 := area.Min.Y+y*area.Dy()/h, area.Min.Y+(y+1)*area.Dy()/h
		for x := range w {
			x0, x1 := area.Min.X+x*area.Dx()/w, area.Min.X+(x+1)*area.Dx()/w
			var sum [4]int
			for sy := y0; sy < y1; sy++ {
				for i := img.PixOffset(x0, sy); i < img.PixOffset(x1, sy); i++ {
					sum[i&3] += int(img.Pix[i])
				}
			}
			n := (x1 - x0) * (y1 - y0)
			o := out.PixOffset(x, y)
			for c := range 4 {
				out.Pix[o+c] = uint8(sum[c] / n)
			}
		}
	}
	return out
}

func (s *session) picture(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	allowed := s.state == "accepted" && equal(r.Header.Get("X-Support-Token"), s.token)
	s.mu.Unlock()
	if !allowed {
		fail(w, 403, "not allowed")
		return
	}
	if s.grab == nil {
		fail(w, 404, "screen view is not available on this system yet")
		return
	}
	s.viewing.Lock()
	defer s.viewing.Unlock()
	if s.ctx.Err() != nil || !time.Now().Before(s.deadline) {
		fail(w, 403, "access has ended")
		return
	}
	if time.Since(s.viewed) > 30*time.Second {
		s.log.add("Helper is looking at your screen")
	}
	s.viewed = time.Now()
	img, err := s.grab()
	if err != nil {
		fail(w, 503, err.Error())
		return
	}
	areas := []image.Rectangle{img.Bounds()}
	if s.monitors != nil {
		if found := s.monitors(); len(found) > 0 {
			areas = found
		}
	}
	number := 1
	if v := r.URL.Query().Get("monitor"); v != "" {
		number, err = strconv.Atoi(v)
		if err != nil || number < 1 || number > len(areas) {
			fail(w, 400, "there is no such monitor; there are "+strconv.Itoa(len(areas)))
			return
		}
	}
	area := areas[number-1].Intersect(img.Bounds())
	if area.Empty() {
		fail(w, 503, "that monitor cannot be seen right now")
		return
	}
	small := shrink(img, area, shotEdge)
	var data bytes.Buffer
	if err := jpeg.Encode(&data, small, &jpeg.Options{Quality: 80}); err != nil {
		fail(w, 500, err.Error())
		return
	}
	reply(w, 200, shot{data.Bytes(), small.Bounds().Dx(), small.Bounds().Dy(), area.Min.X, area.Min.Y, area.Dx(), area.Dy(), number, len(areas)})
}
