package desktop

import (
	"math"
	"time"
)

// BallReaction values are also used by the AppKit bridge.
type BallReaction uint8

const (
	BallProgress BallReaction = iota + 1
	BallCompleted
	BallReminder
	ballLanded
	BallStarted
	BallStepCompleted
	BallPaused
)

func (reaction BallReaction) Duration() time.Duration {
	switch reaction {
	case BallProgress:
		return 400 * time.Millisecond
	case BallCompleted:
		return ballCompletionTime
	case BallReminder:
		return 650 * time.Millisecond
	case ballLanded:
		return 300 * time.Millisecond
	case BallStarted:
		return 750 * time.Millisecond
	case BallStepCompleted:
		return 620 * time.Millisecond
	case BallPaused:
		return 900 * time.Millisecond
	}
	return 0
}

func (face *ballFace) applyReaction(reaction BallReaction, phase float64) {
	if reaction == 0 || phase <= 0 || phase >= 1 {
		return
	}
	wave := math.Sin(math.Pi * phase)
	switch reaction {
	case BallStarted:
		face.pose = eyesLaunching
		face.up = .16 * wave
		face.lookX += .19 * wave
		face.gesture = quantizeFace(min(1, 2*wave))
	case BallStepCompleted:
		face.pose = eyesNodding
		face.up = -.20 * math.Sin(2*math.Pi*phase) * wave
		face.blink = max(face.blink, .65*wave)
		face.gesture = quantizeFace(min(1, 1.8*wave))
	case BallCompleted:
		face.celebrate(phase)
	case BallPaused:
		face.pose = eyesResting
		face.up = -.16 * wave
		face.blink = max(face.blink, wave)
		face.gesture = quantizeFace(min(1, 1.6*wave))
	case BallProgress, BallReminder:
		face.pose, face.up = eyesSurprised, .07*wave
	case ballLanded:
		face.pose, face.up = eyesPressed, -.09*math.Sin(2*math.Pi*phase)
	}
}
