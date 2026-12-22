// The macOS functions used for screen view and control, found while running so that
// the program can be built anywhere, without Apple's tools.
package main

import (
	"errors"
	"image"
	"math"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"

	"github.com/ebitengine/purego"
)

type cgPoint struct{ x, y float64 }
type cgSize struct{ width, height float64 }
type cgRect struct {
	origin cgPoint
	size   cgSize
}

var mac struct {
	activeDisplays func(max uint32, ids *uint32, count *uint32) int32
	displayBounds  func(display uint32) cgRect
	displayImage   func(display uint32) uintptr
	imageRelease   func(img uintptr)

	colorSpace     func() uintptr
	bitmapContext  func(data *byte, width, height, bits, stride uintptr, space uintptr, info uint32) uintptr
	interpolation  func(ctx uintptr, quality int32)
	drawImage      func(ctx uintptr, area cgRect, img uintptr)
	contextRelease func(ctx uintptr)
	releaseSpace   func(space uintptr)

	newEvent      func(source uintptr) uintptr
	eventLocation func(event uintptr) cgPoint
	mouseEvent    func(source uintptr, kind uint32, at cgPoint, button uint32) uintptr
	keyEvent      func(source uintptr, key uint16, down bool) uintptr
	wheelEvent    func(source uintptr, units uint32, wheels uint32, first, second, third int32) uintptr
	eventText     func(event uintptr, length uintptr, text *uint16)
	eventFlags    func(event uintptr) uint64
	setFlags      func(event uintptr, flags uint64)
	setField      func(event uintptr, field uint32, value int64)
	post          func(tap uint32, event uintptr)
	release       func(object uintptr)

	canSee, askToSee, canControl, askToControl func() bool
}

var loadMac = sync.OnceValue(func() (err error) {
	defer func() { // a function missing from this version of macOS
		if problem := recover(); problem != nil {
			err = errors.New("this version of macOS does not offer screen view")
		}
	}()
	graphics, err := purego.Dlopen("/System/Library/Frameworks/ApplicationServices.framework/ApplicationServices", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return err
	}
	for name, function := range map[string]any{
		"CGGetActiveDisplayList": &mac.activeDisplays, "CGDisplayBounds": &mac.displayBounds,
		"CGDisplayCreateImage": &mac.displayImage, "CGImageRelease": &mac.imageRelease,
		"CGColorSpaceCreateDeviceRGB": &mac.colorSpace, "CGBitmapContextCreate": &mac.bitmapContext,
		"CGContextSetInterpolationQuality": &mac.interpolation, "CGContextDrawImage": &mac.drawImage,
		"CGContextRelease": &mac.contextRelease, "CGColorSpaceRelease": &mac.releaseSpace,
		"CGEventCreate": &mac.newEvent, "CGEventGetLocation": &mac.eventLocation,
		"CGEventCreateMouseEvent": &mac.mouseEvent, "CGEventCreateKeyboardEvent": &mac.keyEvent,
		"CGEventCreateScrollWheelEvent2": &mac.wheelEvent, "CGEventKeyboardSetUnicodeString": &mac.eventText,
		"CGEventGetFlags": &mac.eventFlags, "CGEventSetFlags": &mac.setFlags,
		"CGEventSetIntegerValueField": &mac.setField, "CGEventPost": &mac.post, "CFRelease": &mac.release,
		"CGPreflightScreenCaptureAccess": &mac.canSee, "CGRequestScreenCaptureAccess": &mac.askToSee,
		"CGPreflightPostEventAccess": &mac.canControl, "CGRequestPostEventAccess": &mac.askToControl,
	} {
		purego.RegisterLibFunc(function, graphics, name)
	}
	return nil
})

// prepare asks for the permissions screen view needs, and says what is missing.
func prepare() string {
	if loadMac() != nil {
		return ""
	}
	stayAwake()
	var missing []string
	if !mac.canSee() {
		mac.askToSee()
		missing = append(missing, "Screen & System Audio Recording")
	}
	if !mac.canControl() {
		mac.askToControl()
		missing = append(missing, "Accessibility")
	}
	if len(missing) == 0 {
		return ""
	}
	return "To let a helper see and control this screen, open System Settings > Privacy & Security\n" +
		"and allow your terminal app under " + strings.Join(missing, " and ") + ".\n" +
		"Then quit the terminal app, open it and paste the line again. Commands work without this."
}

// stayAwake wakes the display and keeps it on until this program ends, since a
// sleeping display shows the helper nothing.
func stayAwake() {
	for _, args := range [][]string{{"-u", "-t", "2"}, {"-d", "-i", "-w", strconv.Itoa(os.Getpid())}} {
		cmd := exec.Command("/usr/bin/caffeinate", args...)
		if cmd.Start() == nil {
			go cmd.Wait()
		}
	}
}

// displays gives each display's place in points, the main one first, and the area they cover.
func displays() (ids []uint32, areas []image.Rectangle, all image.Rectangle) {
	var found [16]uint32
	var count uint32
	mac.activeDisplays(uint32(len(found)), &found[0], &count)
	for _, id := range found[:min(count, uint32(len(found)))] {
		b := mac.displayBounds(id)
		x, y := int(math.Round(b.origin.x)), int(math.Round(b.origin.y))
		area := image.Rect(x, y, x+int(math.Round(b.size.width)), y+int(math.Round(b.size.height)))
		if x == 0 && y == 0 { // the main display starts at the origin
			ids, areas = append([]uint32{id}, ids...), append([]image.Rectangle{area}, areas...)
		} else {
			ids, areas = append(ids, id), append(areas, area)
		}
		all = all.Union(area)
	}
	return ids, areas, all
}

var listMonitors = func() []image.Rectangle {
	if loadMac() != nil {
		return nil
	}
	_, areas, all := displays()
	for i := range areas {
		areas[i] = areas[i].Sub(all.Min)
	}
	return areas
}

// grabScreen takes one picture of all the displays, with the mouse pointer. It is in
// points, not the finer pixels of a Retina display, which is what the mouse uses too.
var grabScreen = func() (*image.RGBA, error) {
	if err := loadMac(); err != nil {
		return nil, err
	}
	if !mac.canSee() { // without permission macOS would show only the wallpaper
		return nil, errors.New("that Mac has not allowed screen recording for its terminal app")
	}
	ids, areas, all := displays()
	if all.Empty() {
		return nil, errors.New("the screen cannot be seen right now")
	}
	img := image.NewRGBA(image.Rect(0, 0, all.Dx(), all.Dy()))
	space := mac.colorSpace()
	defer mac.releaseSpace(space)
	const alphaLast, medium = 1, 4
	ctx := mac.bitmapContext(&img.Pix[0], uintptr(all.Dx()), uintptr(all.Dy()), 8, uintptr(img.Stride), space, alphaLast)
	if ctx == 0 {
		return nil, errors.New("could not take a picture of the screen")
	}
	defer mac.contextRelease(ctx)
	mac.interpolation(ctx, medium)
	for i, id := range ids {
		picture := mac.displayImage(id)
		if picture == 0 {
			return nil, errors.New("the screen cannot be seen right now")
		}
		at := areas[i].Sub(all.Min)
		// Quartz counts upwards from the bottom.
		mac.drawImage(ctx, cgRect{cgPoint{float64(at.Min.X), float64(all.Dy() - at.Max.Y)},
			cgSize{float64(at.Dx()), float64(at.Dy())}}, picture)
		mac.imageRelease(picture)
	}
	if event := mac.newEvent(0); event != 0 {
		p := mac.eventLocation(event)
		mac.release(event)
		drawArrow(img, int(p.x)-all.Min.X, int(p.y)-all.Min.Y)
	}
	return img, nil
}

var arrow = []string{
	"X",
	"XX",
	"X.X",
	"X..X",
	"X...X",
	"X....X",
	"X.....X",
	"X......X",
	"X.......X",
	"X........X",
	"X.....XXXXX",
	"X..X..X",
	"X.X X..X",
	"XX  X..X",
	"X    X..X",
	"     X..X",
	"      XX",
}

// drawArrow draws the pointer, which macOS leaves out of its pictures.
func drawArrow(img *image.RGBA, x, y int) {
	for dy, row := range arrow {
		for dx, c := range row {
			if c == ' ' || !(image.Point{X: x + dx, Y: y + dy}).In(img.Bounds()) {
				continue
			}
			shade := byte(255)
			if c == 'X' {
				shade = 0
			}
			i := img.PixOffset(x+dx, y+dy)
			img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = shade, shade, shade, 255
		}
	}
}

// What is held down, and the last click, for double clicks. The session sends one event at a time.
var macHeld struct {
	keys    map[string]bool
	buttons [3]bool
	clicks  int64
	when    time.Time
	where   cgPoint
	button  int
}

func modifierFlags() (flags uint64) {
	for code := range macHeld.keys {
		flags |= macModifiers[code]
	}
	return flags
}

const allModifiers = 0x20000 | 0x40000 | 0x80000 | 0x100000

func post(event uintptr) error {
	if event == 0 {
		return errors.New("that Mac did not accept the input")
	}
	mac.setFlags(event, mac.eventFlags(event)&^allModifiers|modifierFlags())
	mac.post(0, event)
	mac.release(event)
	return nil
}

var inputEvent = func(e event) error {
	if err := loadMac(); err != nil {
		return err
	}
	if !mac.canControl() {
		return errors.New("that Mac has not allowed control (Accessibility) for its terminal app")
	}
	if macHeld.keys == nil {
		macHeld.keys = map[string]bool{}
	}
	_, _, all := displays()
	at := cgPoint{float64(all.Min.X + max(0, min(e.X, all.Dx()-1))), float64(all.Min.Y + max(0, min(e.Y, all.Dy()-1)))}

	// The protocol's buttons are left, middle, right; Quartz numbers them left, right, middle.
	button := func(b int) uint32 { return [3]uint32{0, 2, 1}[b] }
	switch e.Type {
	case "move":
		kind, b := uint32(5), 0 // moved
		for i, down := range macHeld.buttons {
			if down {
				kind, b = [3]uint32{6, 27, 7}[i], i // dragged
				break
			}
		}
		return post(mac.mouseEvent(0, kind, at, button(b)))
	case "down", "up":
		if e.Type == "down" {
			near := math.Abs(at.x-macHeld.where.x) < 5 && math.Abs(at.y-macHeld.where.y) < 5
			if near && e.Button == macHeld.button && time.Since(macHeld.when) < 500*time.Millisecond {
				macHeld.clicks++
			} else {
				macHeld.clicks = 1
			}
			macHeld.when, macHeld.where, macHeld.button = time.Now(), at, e.Button
		}
		macHeld.buttons[e.Button] = e.Type == "down"
		kind := [3]uint32{1, 25, 3}[e.Button]
		if e.Type == "up" {
			kind = [3]uint32{2, 26, 4}[e.Button]
		}
		event := mac.mouseEvent(0, kind, at, button(e.Button))
		if event != 0 {
			const clickState = 1
			mac.setField(event, clickState, macHeld.clicks)
		}
		return post(event)
	case "wheel":
		const pixels = 0
		// Quartz counts a turn to the left as positive.
		return post(mac.wheelEvent(0, pixels, 2, int32(e.DY), int32(-e.DX), 0))
	case "key":
		code, ok := macKeys[e.Code]
		if !ok {
			return nil // not a key a Mac has
		}
		if e.Down {
			macHeld.keys[e.Code] = true
		} else {
			delete(macHeld.keys, e.Code)
		}
		return post(mac.keyEvent(0, code, e.Down))
	case "text":
		units := utf16.Encode([]rune(e.Text))
		for len(units) > 0 {
			n := min(len(units), 20) // the most one event carries
			if n < len(units) && units[n-1]&0xFC00 == 0xD800 {
				n-- // do not split a surrogate pair
			}
			for _, down := range []bool{true, false} {
				event := mac.keyEvent(0, 0, down)
				if event != 0 {
					mac.eventText(event, uintptr(n), &units[0])
				}
				if err := post(event); err != nil {
					return err
				}
			}
			units = units[n:]
		}
	}
	return nil
}
