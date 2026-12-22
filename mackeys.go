package main

// macKeys gives the Mac key number for each of the browser's key names. Keys a Mac
// does not have are left out and do nothing.
var macKeys = map[string]uint16{
	"KeyA": 0, "KeyS": 1, "KeyD": 2, "KeyF": 3, "KeyH": 4, "KeyG": 5, "KeyZ": 6, "KeyX": 7, "KeyC": 8, "KeyV": 9,
	"KeyB": 11, "KeyQ": 12, "KeyW": 13, "KeyE": 14, "KeyR": 15, "KeyY": 16, "KeyT": 17, "KeyO": 31, "KeyU": 32,
	"KeyI": 34, "KeyP": 35, "KeyL": 37, "KeyJ": 38, "KeyK": 40, "KeyN": 45, "KeyM": 46,
	"Digit1": 18, "Digit2": 19, "Digit3": 20, "Digit4": 21, "Digit6": 22, "Digit5": 23, "Digit9": 25, "Digit7": 26,
	"Digit8": 28, "Digit0": 29,
	"Equal": 24, "Minus": 27, "BracketRight": 30, "BracketLeft": 33, "Quote": 39, "Semicolon": 41, "Backslash": 42,
	"Comma": 43, "Slash": 44, "Period": 47, "Backquote": 50,
	"Enter": 36, "Tab": 48, "Space": 49, "Backspace": 51, "Escape": 53, "CapsLock": 57,
	"MetaRight": 54, "MetaLeft": 55, "ShiftLeft": 56, "AltLeft": 58, "ControlLeft": 59, "ShiftRight": 60,
	"AltRight": 61, "ControlRight": 62,
	"F1": 122, "F2": 120, "F3": 99, "F4": 118, "F5": 96, "F6": 97, "F7": 98, "F8": 100, "F9": 101, "F10": 109,
	"F11": 103, "F12": 111,
	"Insert": 114, "Home": 115, "PageUp": 116, "Delete": 117, "End": 119, "PageDown": 121,
	"ArrowLeft": 123, "ArrowRight": 124, "ArrowDown": 125, "ArrowUp": 126,
	"Numpad0": 82, "Numpad1": 83, "Numpad2": 84, "Numpad3": 85, "Numpad4": 86, "Numpad5": 87, "Numpad6": 88,
	"Numpad7": 89, "Numpad8": 91, "Numpad9": 92, "NumpadDecimal": 65, "NumpadMultiply": 67, "NumpadAdd": 69,
	"NumpadDivide": 75, "NumpadEnter": 76, "NumpadSubtract": 78,
}

// The bits macOS uses to say which modifier keys are down.
var macModifiers = map[string]uint64{
	"ShiftLeft": 0x20000, "ShiftRight": 0x20000, "ControlLeft": 0x40000, "ControlRight": 0x40000,
	"AltLeft": 0x80000, "AltRight": 0x80000, "MetaLeft": 0x100000, "MetaRight": 0x100000,
}
