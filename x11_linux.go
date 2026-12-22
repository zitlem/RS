// Screen view and control on Linux, for the X11 window system.
package main

import (
	"errors"
	"image"
	"io"
	"log"
	"os"
	"sync"
	"time"

	"github.com/jezek/xgb"
	"github.com/jezek/xgb/xfixes"
	"github.com/jezek/xgb/xinerama"
	"github.com/jezek/xgb/xproto"
	"github.com/jezek/xgb/xtest"
)

// On Wayland an X11 program sees a black screen and cannot type into other
// programs, so there is nothing to offer there yet.
func waylandSession() bool {
	return os.Getenv("WAYLAND_DISPLAY") != "" || os.Getenv("XDG_SESSION_TYPE") == "wayland"
}

var haveX11 = os.Getenv("DISPLAY") != "" && !waylandSession()

// prepare says why screen view is missing, if it is.
func prepare() string {
	if waylandSession() {
		return "Seeing and controlling the screen does not work on Wayland yet. Commands do."
	}
	return ""
}

type x11 struct {
	conn                    *xgb.Conn
	root                    xproto.Window
	xinerama, cursor, xtest bool

	// The session sends one input event at a time, which guards these.
	symbols []xproto.Keysym
	width   int // symbols for each key
	first   xproto.Keycode
	spare   []xproto.Keycode // unused keys, borrowed for characters the keyboard lacks
	lent    map[uint32]xproto.Keycode
	next    int
	shifted map[string]bool // Shift keys the helper is holding
	wheelX  int
	wheelY  int
}

var openX11 = sync.OnceValues(func() (*x11, error) {
	xgb.Logger = log.New(io.Discard, "", 0)
	conn, err := xgb.NewConn()
	if err != nil {
		return nil, errors.New("could not reach the X11 display")
	}
	setup := xproto.Setup(conn)
	x := &x11{conn: conn, root: setup.DefaultScreen(conn).Root, first: setup.MinKeycode,
		lent: map[uint32]xproto.Keycode{}, shifted: map[string]bool{}}
	x.xinerama = xinerama.Init(conn) == nil
	if xfixes.Init(conn) == nil {
		_, err := xfixes.QueryVersion(conn, 4, 0).Reply()
		x.cursor = err == nil
	}
	x.xtest = xtest.Init(conn) == nil
	mapping, err := xproto.GetKeyboardMapping(conn, setup.MinKeycode, byte(setup.MaxKeycode-setup.MinKeycode+1)).Reply()
	if err != nil {
		return nil, err
	}
	x.symbols, x.width = mapping.Keysyms, int(mapping.KeysymsPerKeycode)
	for i := 0; i+x.width <= len(x.symbols); i += x.width {
		unused := true
		for _, symbol := range x.symbols[i : i+x.width] {
			unused = unused && symbol == 0
		}
		if unused {
			x.spare = append(x.spare, x.first+xproto.Keycode(i/x.width))
		}
	}
	return x, nil
})

func (x *x11) size() (int, int, error) {
	g, err := xproto.GetGeometry(x.conn, xproto.Drawable(x.root)).Reply()
	if err != nil {
		return 0, 0, errors.New("lost the X11 display")
	}
	return int(g.Width), int(g.Height), nil
}

func (x *x11) grab() (*image.RGBA, error) {
	width, height, err := x.size()
	if err != nil {
		return nil, err
	}
	reply, err := xproto.GetImage(x.conn, xproto.ImageFormatZPixmap, xproto.Drawable(x.root),
		0, 0, uint16(width), uint16(height), 0xffffffff).Reply()
	if err != nil || len(reply.Data) != width*height*4 {
		return nil, errors.New("this screen cannot be seen (only 24-bit colour is handled)")
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(img.Pix); i += 4 { // blue comes first
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = reply.Data[i+2], reply.Data[i+1], reply.Data[i], 255
	}
	x.drawPointer(img)
	return img, nil
}

func (x *x11) drawPointer(img *image.RGBA) {
	if !x.cursor {
		return
	}
	c, err := xfixes.GetCursorImage(x.conn).Reply()
	if err != nil {
		return
	}
	left, top := int(c.X)-int(c.Xhot), int(c.Y)-int(c.Yhot)
	for dy := range int(c.Height) {
		for dx := range int(c.Width) {
			argb := c.CursorImage[dy*int(c.Width)+dx]
			alpha := argb >> 24
			if alpha == 0 || !(image.Point{X: left + dx, Y: top + dy}).In(img.Bounds()) {
				continue
			}
			i := img.PixOffset(left+dx, top+dy)
			for n, shift := range [3]int{16, 8, 0} { // the colours are already scaled by alpha
				img.Pix[i+n] = uint8(min(255, argb>>shift&0xff+uint32(img.Pix[i+n])*(255-alpha)/255))
			}
		}
	}
}

func (x *x11) monitors() []image.Rectangle {
	if !x.xinerama {
		return nil
	}
	reply, err := xinerama.QueryScreens(x.conn).Reply()
	if err != nil {
		return nil
	}
	var areas []image.Rectangle
	for _, s := range reply.ScreenInfo {
		left, top := int(s.XOrg), int(s.YOrg)
		areas = append(areas, image.Rect(left, top, left+int(s.Width), top+int(s.Height)))
	}
	return areas
}

const (
	keyPress, keyRelease       = 2, 3
	buttonPress, buttonRelease = 4, 5
	motion                     = 6
)

func (x *x11) fake(kind, detail byte, px, py int) error {
	err := xtest.FakeInputChecked(x.conn, kind, detail, 0, x.root, int16(px), int16(py), 0).Check()
	if err != nil {
		return errors.New("the X11 display did not accept the input")
	}
	return nil
}

func (x *x11) press(code xproto.Keycode, down bool) error {
	kind := byte(keyRelease)
	if down {
		kind = keyPress
	}
	return x.fake(kind, byte(code), 0, 0)
}

// find gives the key that carries a symbol, and whether it needs Shift.
func (x *x11) find(symbol uint32) (xproto.Keycode, bool, bool) {
	for column := range min(2, x.width) {
		for i := column; i < len(x.symbols); i += x.width {
			if uint32(x.symbols[i]) == symbol {
				return x.first + xproto.Keycode(i/x.width), column == 1, true
			}
		}
	}
	return 0, false, false
}

// borrow puts a symbol on an unused key, so that any character can be typed.
func (x *x11) borrow(symbol uint32) (xproto.Keycode, error) {
	if code, ok := x.lent[symbol]; ok {
		return code, nil
	}
	if len(x.spare) == 0 {
		return 0, errors.New("this keyboard has no room for that character")
	}
	code := x.spare[x.next%len(x.spare)]
	x.next++
	for old, held := range x.lent {
		if held == code {
			delete(x.lent, old)
		}
	}
	if err := xproto.ChangeKeyboardMappingChecked(x.conn, 1, code, 2, []xproto.Keysym{xproto.Keysym(symbol), xproto.Keysym(symbol)}).Check(); err != nil {
		return 0, errors.New("could not type that character")
	}
	x.lent[symbol] = code
	time.Sleep(30 * time.Millisecond) // programs need a moment to learn the new key
	return code, nil
}

func (x *x11) character(r rune) error {
	symbol := x11Character(r)
	code, shift, found := x.find(symbol)
	if !found {
		var err error
		if code, err = x.borrow(symbol); err != nil {
			return err
		}
	}
	// Put Shift the way this character needs it, then back the way the helper has it.
	holding := len(x.shifted) > 0
	shiftKey, _, ok := x.find(x11Named["ShiftLeft"])
	change := ok && shift != holding
	if change {
		if err := x.press(shiftKey, shift); err != nil {
			return err
		}
	}
	err := errors.Join(x.press(code, true), x.press(code, false))
	if change {
		err = errors.Join(err, x.press(shiftKey, holding))
	}
	return err
}

// notches turns wheel movement into whole clicks, keeping what is left over.
func notches(left *int, turn int) int {
	*left += turn
	whole := *left / 120
	if whole == 0 && abs(turn) >= 40 { // a short flick still moves
		whole = turn / abs(turn)
		*left = 0
		return whole
	}
	*left -= whole * 120
	return whole
}

func (x *x11) input(e event) error {
	if !x.xtest {
		return errors.New("this X11 display does not allow control (no XTEST)")
	}
	width, height, err := x.size()
	if err != nil {
		return err
	}
	px, py := max(0, min(e.X, width-1)), max(0, min(e.Y, height-1))
	move := func() error { return x.fake(motion, 0, px, py) }
	switch e.Type {
	case "move":
		return move()
	case "down", "up":
		kind := byte(buttonPress)
		if e.Type == "up" {
			kind = buttonRelease
		}
		return errors.Join(move(), x.fake(kind, byte(e.Button+1), 0, 0)) // X counts left, middle, right from 1
	case "wheel":
		if err := move(); err != nil {
			return err
		}
		// Buttons 4 to 7 are up, down, left and right.
		for _, turn := range []struct {
			clicks             int
			positive, negative byte
		}{{notches(&x.wheelY, e.DY), 4, 5}, {notches(&x.wheelX, e.DX), 7, 6}} {
			button := turn.positive
			if turn.clicks < 0 {
				button = turn.negative
			}
			for range abs(turn.clicks) {
				if err := errors.Join(x.fake(buttonPress, button, 0, 0), x.fake(buttonRelease, button, 0, 0)); err != nil {
					return err
				}
			}
		}
	case "key":
		symbol, ok := x11Symbol(e.Code)
		if !ok {
			return nil
		}
		code, _, found := x.find(symbol)
		if !found {
			return nil // not a key this keyboard has
		}
		if e.Code == "ShiftLeft" || e.Code == "ShiftRight" {
			if e.Down {
				x.shifted[e.Code] = true
			} else {
				delete(x.shifted, e.Code)
			}
		}
		return x.press(code, e.Down)
	case "text":
		for _, r := range e.Text {
			if err := x.character(r); err != nil {
				return err
			}
		}
	}
	return nil
}

var grabScreen = func() func() (*image.RGBA, error) {
	if !haveX11 {
		return nil
	}
	return func() (*image.RGBA, error) {
		x, err := openX11()
		if err != nil {
			return nil, err
		}
		return x.grab()
	}
}()

var inputEvent = func() func(event) error {
	if !haveX11 {
		return nil
	}
	return func(e event) error {
		x, err := openX11()
		if err != nil {
			return err
		}
		return x.input(e)
	}
}()

var listMonitors = func() []image.Rectangle {
	x, err := openX11()
	if err != nil {
		return nil
	}
	return x.monitors()
}
