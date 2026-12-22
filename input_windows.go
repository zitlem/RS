package main

import (
	"errors"
	"unicode/utf16"
	"unsafe"
)

var (
	sendInput     = user32.NewProc("SendInput")
	mapVirtualKey = user32.NewProc("MapVirtualKeyW")
)

// Windows' INPUT holds either of these two; both must be its full 40 bytes.
type mouseInput struct {
	kind   uint32
	_      uint32
	dx, dy int32
	data   uint32
	flags  uint32
	time   uint32
	_      uint32
	extra  uintptr
}

type keyInput struct {
	kind          uint32
	_             uint32
	virtual, scan uint16
	flags         uint32
	time          uint32
	_             uint32
	extra         uintptr
	_             [8]byte
}

var (
	_ = [1]struct{}{}[unsafe.Sizeof(mouseInput{})-40]
	_ = [1]struct{}{}[unsafe.Sizeof(keyInput{})-40]
)

var errBlocked = errors.New("Windows did not allow that (a window running as administrator, a permission prompt or the lock screen)")

func send(input unsafe.Pointer) error {
	if n, _, _ := sendInput.Call(1, uintptr(input), 40); n != 1 {
		return errBlocked
	}
	return nil
}

func mouse(x, y int, flags, data uint32) error {
	const move, virtualDesk, absolute = 0x0001, 0x4000, 0x8000
	width, height := int(metric(78)), int(metric(79))
	if width < 2 || height < 2 {
		return errBlocked
	}
	x, y = max(0, min(x, width-1)), max(0, min(y, height-1))
	in := mouseInput{dx: int32((x*65535 + (width-1)/2) / (width - 1)), dy: int32((y*65535 + (height-1)/2) / (height - 1)),
		data: data, flags: flags | move | virtualDesk | absolute}
	return send(unsafe.Pointer(&in))
}

func keyboard(virtual, scan uint16, flags uint32) error {
	in := keyInput{kind: 1, virtual: virtual, scan: scan, flags: flags}
	return send(unsafe.Pointer(&in))
}

var inputEvent = func(e event) error {
	const extended, keyUp, unicode = 0x0001, 0x0002, 0x0004
	switch e.Type {
	case "move":
		return mouse(e.X, e.Y, 0, 0)
	case "down", "up":
		flags := [3]uint32{0x0002, 0x0020, 0x0008}[e.Button] // left, middle, right down
		if e.Type == "up" {
			flags <<= 1
		}
		return mouse(e.X, e.Y, flags, 0)
	case "wheel":
		if e.DY != 0 {
			if err := mouse(e.X, e.Y, 0x0800, uint32(int32(e.DY))); err != nil {
				return err
			}
		}
		if e.DX != 0 {
			return mouse(e.X, e.Y, 0x1000, uint32(int32(e.DX)))
		}
	case "key":
		k, _ := keyCode(e.Code)
		scan, _, _ := mapVirtualKey.Call(uintptr(k.virtual), 0)
		var flags uint32
		if k.extended {
			flags |= extended
		}
		if !e.Down {
			flags |= keyUp
		}
		return keyboard(k.virtual, uint16(scan), flags)
	case "text": // typed as characters, so the two keyboard layouts need not match
		for _, unit := range utf16.Encode([]rune(e.Text)) {
			if err := keyboard(0, unit, unicode); err != nil {
				return err
			}
			if err := keyboard(0, unit, unicode|keyUp); err != nil {
				return err
			}
		}
	}
	return nil
}
