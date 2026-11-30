package desktop

import (
	"math"
	"time"
)

const (
	ballFaceTimer      = 2
	faceFrameTime      = 24 * time.Millisecond
	blinkDuration      = 190 * time.Millisecond
	blinkPause         = 4700 * time.Millisecond
	glancePause        = 7300 * time.Millisecond
	ballCompletionTime = 850 * time.Millisecond
	ballHoverGrowth    = .082
)

const BallScaleDuration = 230 * time.Millisecond

// BallScaleMotion changes targets without interrupting the current scale.
type BallScaleMotion struct {
	from, to float64
	started  time.Time
}

func (motion *BallScaleMotion) Set(now time.Time, target float64) {
	if motion.to != target {
		motion.from, motion.to, motion.started = motion.Value(now), target, now
	}
}

func (motion *BallScaleMotion) Value(now time.Time) float64 {
	if motion.from == motion.to {
		return motion.to
	}
	duration := BallScaleDuration
	if motion.to < 0 {
		duration = 110 * time.Millisecond
	}
	elapsed := now.Sub(motion.started)
	if elapsed >= duration {
		return motion.to
	}
	return motion.from + (motion.to-motion.from)*smoothstep(float64(elapsed)/float64(duration))
}

type BallReaction uint8

const (
	BallProgress BallReaction = iota + 1
	BallCompleted
	BallReminder
	ballLanded
)

type ballPose uint8

const (
	eyesRelaxed ballPose = iota
	eyesAlert
	eyesFocused
	eyesPressed
	eyesDragging
	eyesSurprised
	eyesHappy
)

type ballFace struct {
	pose                         ballPose
	lookX, lookY                 float64
	blink, up, openness, sparkle float64
	growth                       float64
}

type ballAnimation struct {
	frame                 ballFace
	lookX, lookY          float64
	openness              float64
	scale                 BallScaleMotion
	blinkAt, nextBlink    time.Time
	nextGlance, glanceEnd time.Time
	glanceRight           bool
	reaction              BallReaction
	reactionAt            time.Time
	timerMilliseconds     uintptr
}

func (ball *Ball) react(reaction BallReaction) {
	if ball.visible && !ball.dock.DisableAnimation {
		now := time.Now()
		ball.animation.reaction, ball.animation.reactionAt = reaction, now
		ball.animate(now)
	}
}

func (ball *Ball) animate(now time.Time) {
	animation := &ball.animation
	if !ball.visible || ball.retracted || ball.dock.DisableAnimation {
		ball.setFaceTimer(0)
		*animation = ballAnimation{}
		return
	}
	if animation.nextBlink.IsZero() {
		animation.nextBlink = now.Add(blinkPause)
		animation.nextGlance = now.Add(glancePause)
	}
	watching := ball.hover || ball.previewTracking || ball.pressing
	var targetX, targetY float64
	if watching {
		targetX, targetY = ballGaze(ball.position, ball.diameter, cursorPosition())
		animation.nextGlance, animation.glanceEnd = now.Add(glancePause), time.Time{}
	} else if animation.reaction == 0 {
		if !now.Before(animation.nextGlance) {
			animation.glanceRight = !animation.glanceRight
			animation.glanceEnd, animation.nextGlance = now.Add(560*time.Millisecond), now.Add(glancePause)
		}
		if now.Before(animation.glanceEnd) {
			targetX, targetY = -.26, -.10
			if animation.glanceRight {
				targetX = .26
			}
		}
	}
	animation.lookX = easeGaze(animation.lookX, targetX)
	animation.lookY = easeGaze(animation.lookY, targetY)
	face := ballFace{lookX: quantizeFace(animation.lookX), lookY: quantizeFace(animation.lookY)}
	if watching {
		face.pose = eyesAlert
	}
	if ball.focused {
		face.pose = eyesFocused
	}
	if animation.reaction != 0 {
		duration := 400 * time.Millisecond
		switch animation.reaction {
		case BallCompleted:
			duration = ballCompletionTime
		case BallReminder:
			duration = 650 * time.Millisecond
		case ballLanded:
			duration = 300 * time.Millisecond
		}
		phase := float64(now.Sub(animation.reactionAt)) / float64(duration)
		if phase >= 1 {
			animation.reaction = 0
		} else {
			wave := math.Sin(phase * math.Pi)
			switch animation.reaction {
			case BallCompleted:
				face.celebrate(phase)
			case ballLanded:
				face.pose, face.up = eyesPressed, -.09*math.Sin(phase*2*math.Pi)
			default:
				face.pose, face.up = eyesSurprised, .07*wave
			}
		}
	}
	switch {
	case ball.dragging:
		face.pose = eyesDragging
	case ball.pressing:
		face.pose = eyesPressed
	}
	if !animation.blinkAt.IsZero() && now.Sub(animation.blinkAt) >= blinkDuration {
		animation.blinkAt = time.Time{}
	}
	if !ball.pressing && animation.reaction == 0 {
		if !now.Before(animation.nextBlink) {
			animation.blinkAt, animation.nextBlink = now, now.Add(blinkPause)
		}
		if !animation.blinkAt.IsZero() {
			phase := float64(now.Sub(animation.blinkAt)) / float64(blinkDuration)
			face.blink = quantizeFace(min(1, phase/.27, (1-phase)/.55))
		}
	}
	openness := 0.0
	switch face.pose {
	case eyesAlert:
		openness = .17
	case eyesFocused:
		openness = -.35
	case eyesDragging:
		openness = -.10
	case eyesSurprised:
		openness = .31
	}
	animation.openness = easeExpression(animation.openness, openness, .31)
	var growth float64
	if ball.hover {
		growth = ballHoverGrowth
	}
	if ball.pressing {
		growth = -.065
	}
	animation.scale.Set(now, growth)
	face.growth = animation.scale.Value(now)
	face.openness = quantizeFace(animation.openness)
	face.up = quantizeFace(face.up)
	if animation.frame != face {
		animation.frame = face
		_ = ball.paint()
	}
	if face.growth != growth {
		ball.setFaceTimer(16 * time.Millisecond)
	} else if watching || animation.reaction != 0 || !animation.blinkAt.IsZero() || now.Before(animation.glanceEnd) ||
		animation.lookX != targetX || animation.lookY != targetY || animation.openness != openness {
		ball.setFaceTimer(faceFrameTime)
	} else {
		ball.setFaceTimer(max(16*time.Millisecond, min(animation.nextBlink.Sub(now), animation.nextGlance.Sub(now))))
	}
}

func (face *ballFace) celebrate(phase float64) {
	face.pose, face.up = eyesHappy, .12*math.Sin(math.Pi*phase)
	face.sparkle = quantizeFace(math.Sin(math.Pi * math.Pow(phase, .72)))
}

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

// Work in physical desktop pixels, including on displays with different DPI.
func ballGaze(position Point, size int32, cursor Point) (float64, float64) {
	center := float64(size) / 2
	dx := float64(cursor.X-position.X) - center
	dy := float64(cursor.Y-position.Y) - center
	// The menu can sit below several task rows. Give vertical motion more travel
	// so the eyes still respond after the pointer has moved far below the ball.
	return .43 * math.Tanh(dx/(2.7*float64(size))), .56 * math.Tanh(dy/(7.2*float64(size)))
}

func easeGaze(current, target float64) float64 {
	return easeExpression(current, target, .37)
}

func easeExpression(current, target, speed float64) float64 {
	if math.Abs(target-current) < .012 {
		return target
	}
	return current + speed*(target-current)
}

func quantizeFace(value float64) float64 {
	return math.Round(value*64) / 64
}
