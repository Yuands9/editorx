package main

import "runtime"

// AppKit must run on the process's initial thread, including before opening the first window.
func init() { runtime.LockOSThread() }
