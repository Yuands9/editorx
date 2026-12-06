//go:build windows

package windows

import "github.com/vivaui/viva/internal/platform"

// Post runs fn on the event-loop thread; it is safe from any goroutine.
func (application *windowsApplication) Post(fn func()) {
	if fn == nil {
		return
	}
	application.postMu.Lock()
	defer application.postMu.Unlock()
	if application.postWindow == 0 {
		return
	}
	application.posts = append(application.posts, fn)
	if !application.postWake {
		posted, _, _ := postMessage.Call(application.postWindow, wmPost, 0, 0)
		application.postWake = posted != 0
	}
}

// drainPosts runs the functions accepted since the last drain, in order. A
// function that posts another is picked up by this same drain.
func (application *windowsApplication) drainPosts() {
	for {
		application.postMu.Lock()
		if len(application.posts) == 0 {
			application.postWake = false
			application.postMu.Unlock()
			return
		}
		fn := application.posts[0]
		application.posts[0] = nil
		application.posts = application.posts[1:]
		application.postMu.Unlock()
		runPostedCallback(fn)
	}
}

func runPostedCallback(fn func()) {
	// A failed callback must not strand the other work behind the same wake.
	defer func() {
		if recovered := recover(); recovered != nil {
			platform.ReportFault("posted callback", recovered)
		}
	}()
	fn()
}
