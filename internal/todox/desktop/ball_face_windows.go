package desktop

import "time"

func (ball *Ball) setFaceTimer(period time.Duration) {
	milliseconds := uintptr(period / time.Millisecond)
	if ball.animation.timerMilliseconds == milliseconds {
		return
	}
	if milliseconds == 0 {
		killTimer.Call(ball.window, ballFaceTimer)
	} else {
		setTimer.Call(ball.window, ballFaceTimer, milliseconds, 0)
	}
	ball.animation.timerMilliseconds = milliseconds
}
