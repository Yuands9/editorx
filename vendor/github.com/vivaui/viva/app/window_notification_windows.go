package app

import "github.com/vivaui/viva/internal/platform"

// WindowNotification is frameless and topmost, with pointer input and no activation.
// Config.Origin uses physical screen pixels so an anchor on any monitor can place it.
const WindowNotification WindowMode = WindowMode(platform.WindowNotification)
