//go:build !windows

package main

import "image"

// Screen view is not written for this system yet.
var grabScreen func() (*image.RGBA, error)
