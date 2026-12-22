//go:build !windows && !darwin

package main

import "image"

// Screen view is not written for this system yet.
var grabScreen func() (*image.RGBA, error)

var listMonitors func() []image.Rectangle

// Nor is control of the mouse and keyboard.
var inputEvent func(event) error

// prepare asks for whatever permissions screen view needs, and says what is missing.
func prepare() string { return "" }
