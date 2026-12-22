package main

import "strings"

// x11Named gives the X11 symbol for keys that are not letters or digits.
var x11Named = map[string]uint32{
	"Backspace": 0xff08, "Tab": 0xff09, "Enter": 0xff0d, "Pause": 0xff13, "ScrollLock": 0xff14, "Escape": 0xff1b,
	"Home": 0xff50, "ArrowLeft": 0xff51, "ArrowUp": 0xff52, "ArrowRight": 0xff53, "ArrowDown": 0xff54,
	"PageUp": 0xff55, "PageDown": 0xff56, "End": 0xff57, "PrintScreen": 0xff61, "Insert": 0xff63,
	"ContextMenu": 0xff67, "NumpadEnter": 0xff8d, "NumpadMultiply": 0xffaa, "NumpadAdd": 0xffab,
	"NumpadSubtract": 0xffad, "NumpadDecimal": 0xffae, "NumpadDivide": 0xffaf, "ShiftLeft": 0xffe1,
	"ShiftRight": 0xffe2, "ControlLeft": 0xffe3, "ControlRight": 0xffe4, "CapsLock": 0xffe5, "AltLeft": 0xffe9,
	"AltRight": 0xffea, "MetaLeft": 0xffeb, "MetaRight": 0xffec, "Delete": 0xffff,
	"Space": ' ', "Semicolon": ';', "Equal": '=', "Comma": ',', "Minus": '-', "Period": '.', "Slash": '/',
	"Backquote": '`', "BracketLeft": '[', "Backslash": '\\', "BracketRight": ']', "Quote": '\'',
}

// x11Symbol turns one of the browser's key names into an X11 symbol.
func x11Symbol(code string) (uint32, bool) {
	if symbol, ok := x11Named[code]; ok {
		return symbol, true
	}
	k, ok := keyCode(code)
	switch {
	case !ok:
		return 0, false
	case strings.HasPrefix(code, "Key"):
		return uint32(k.virtual) + 'a' - 'A', true
	case strings.HasPrefix(code, "Digit"):
		return uint32(k.virtual), true
	case strings.HasPrefix(code, "Numpad"):
		return 0xffb0 + uint32(k.virtual-0x60), true
	case strings.HasPrefix(code, "F"):
		return 0xffbe + uint32(k.virtual-0x70), true
	}
	return 0, false
}

// x11Character is the symbol for a typed character.
func x11Character(r rune) uint32 {
	switch {
	case r == '\n':
		return 0xff0d
	case r == '\t':
		return 0xff09
	case r >= 0x20 && r <= 0x7e, r >= 0xa0 && r <= 0xff:
		return uint32(r)
	}
	return 0x01000000 | uint32(r)
}
