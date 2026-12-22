package main

import (
	"errors"
	"image"
	"syscall"
	"unsafe"
)

var (
	user32 = syscall.NewLazyDLL("user32.dll")
	gdi32  = syscall.NewLazyDLL("gdi32.dll")

	setProcessDPIAware = user32.NewProc("SetProcessDPIAware")
	getSystemMetrics   = user32.NewProc("GetSystemMetrics")
	getDC              = user32.NewProc("GetDC")
	releaseDC          = user32.NewProc("ReleaseDC")
	getCursorInfo      = user32.NewProc("GetCursorInfo")
	getIconInfo        = user32.NewProc("GetIconInfo")
	drawIconEx         = user32.NewProc("DrawIconEx")

	createCompatibleDC = gdi32.NewProc("CreateCompatibleDC")
	createDIBSection   = gdi32.NewProc("CreateDIBSection")
	selectObject       = gdi32.NewProc("SelectObject")
	bitBlt             = gdi32.NewProc("BitBlt")
	gdiFlush           = gdi32.NewProc("GdiFlush")
	deleteObject       = gdi32.NewProc("DeleteObject")
	deleteDC           = gdi32.NewProc("DeleteDC")
)

type bitmapInfo struct {
	size                   uint32
	width, height          int32
	planes, bitCount       uint16
	compression, sizeImage uint32
	xPerMeter, yPerMeter   int32
	clrUsed, clrImportant  uint32
	colors                 [1]uint32
}

type cursorInfo struct {
	size, flags uint32
	cursor      uintptr
	x, y        int32
}

type iconInfo struct {
	isIcon             int32
	xHotspot, yHotspot uint32
	mask, color        uintptr
}

func metric(index uintptr) int32 {
	v, _, _ := getSystemMetrics.Call(index)
	return int32(v)
}

// Without this, Windows hands a scaled display's programs a smaller, blurry screen.
var _, _, _ = setProcessDPIAware.Call()

var errNoScreen = errors.New("the screen cannot be seen right now (locked, or Windows is asking for permission)")

// grabScreen takes one picture of all the monitors, with the mouse pointer.
var grabScreen = func() (*image.RGBA, error) {
	left, top := metric(76), metric(77)     // SM_XVIRTUALSCREEN, SM_YVIRTUALSCREEN
	width, height := metric(78), metric(79) // SM_CXVIRTUALSCREEN, SM_CYVIRTUALSCREEN
	if width <= 0 || height <= 0 {
		return nil, errNoScreen
	}
	screen, _, _ := getDC.Call(0)
	if screen == 0 {
		return nil, errNoScreen
	}
	defer releaseDC.Call(0, screen)
	memory, _, _ := createCompatibleDC.Call(screen)
	if memory == 0 {
		return nil, errNoScreen
	}
	defer deleteDC.Call(memory)

	// A negative height puts the top row first.
	info := bitmapInfo{size: 40, width: width, height: -height, planes: 1, bitCount: 32}
	var bits unsafe.Pointer
	bitmap, _, _ := createDIBSection.Call(screen, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if bitmap == 0 {
		return nil, errNoScreen
	}
	defer deleteObject.Call(bitmap)
	previous, _, _ := selectObject.Call(memory, bitmap)
	defer selectObject.Call(memory, previous)

	const copySource, layered = 0x00CC0020, 0x40000000
	ok, _, _ := bitBlt.Call(memory, 0, 0, uintptr(width), uintptr(height), screen, uintptr(left), uintptr(top), copySource|layered)
	if ok == 0 {
		return nil, errNoScreen
	}
	drawPointer(memory, left, top)
	gdiFlush.Call()

	img := image.NewRGBA(image.Rect(0, 0, int(width), int(height)))
	source := unsafe.Slice((*byte)(bits), len(img.Pix))
	for i := 0; i+3 < len(img.Pix); i += 4 { // Windows stores blue first
		img.Pix[i], img.Pix[i+1], img.Pix[i+2], img.Pix[i+3] = source[i+2], source[i+1], source[i], 255
	}
	return img, nil
}

func drawPointer(dc uintptr, left, top int32) {
	info := cursorInfo{}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := getCursorInfo.Call(uintptr(unsafe.Pointer(&info))); ok == 0 || info.flags&1 == 0 {
		return
	}
	var icon iconInfo
	if ok, _, _ := getIconInfo.Call(info.cursor, uintptr(unsafe.Pointer(&icon))); ok == 0 {
		return
	}
	for _, bitmap := range []uintptr{icon.mask, icon.color} {
		if bitmap != 0 {
			deleteObject.Call(bitmap)
		}
	}
	x, y := info.x-left-int32(icon.xHotspot), info.y-top-int32(icon.yHotspot)
	drawIconEx.Call(dc, uintptr(x), uintptr(y), info.cursor, 0, 0, 0, 0, 3) // DI_NORMAL
}
