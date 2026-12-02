package app

import "github.com/vivaui/viva/internal/platform"

// WindowNotification accepts pointer input without taking keyboard focus.
// Config.Origin is in logical screen points, as for other AppKit windows.
const WindowNotification WindowMode = WindowMode(platform.WindowNotification)
