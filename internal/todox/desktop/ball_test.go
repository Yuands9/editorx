package desktop

import (
	"bytes"
	"testing"
	"time"
)

func TestBallPixels(t *testing.T) {
	for _, size := range []int{48, 60, 72, 96} {
		for _, light := range []bool{false, true} {
			for _, appearance := range testBallAppearances() {
				for pose := eyesRelaxed; pose <= eyesHappy; pose++ {
					art := newBallArtwork(light, true, appearance, ballFace{pose: pose, lookY: .2})
					if art.pixel(0, 0, size) != 0 || art.pixel(size-1, size-1, size) != 0 {
						t.Fatalf("%d px ball has opaque corners", size)
					}
					if alpha := art.pixel(size/2, size/2, size) >> 24; alpha < 220 || (appearance.Material == BallClassic && alpha != 255) {
						t.Fatalf("%d px ball has an invalid center alpha: %d", size, alpha)
					}
				}
			}
		}
	}
}

func testBallAppearances() []BallAppearance {
	var appearances []BallAppearance
	for material := BallClassic; material <= BallIceMist; material++ {
		for eyes := BallEyesBean; eyes <= BallEyesPixel; eyes++ {
			appearances = append(appearances, BallAppearance{Material: material, Eyes: eyes})
		}
	}
	return appearances
}

func TestBallAppearanceArtwork(t *testing.T) {
	var previews [][]byte
	for _, appearance := range testBallAppearances() {
		preview := BallPreview(48, false, appearance)
		for _, existing := range previews {
			if bytes.Equal(existing, preview) {
				t.Fatalf("appearance %v reused another combination's artwork", appearance)
			}
		}
		previews = append(previews, preview)
	}
	celebrating := newBallArtwork(false, false, BallAppearance{Material: BallPearl, Eyes: BallEyesArc}, ballFace{pose: eyesHappy, sparkle: 1})
	if len(celebrating.marks) < 3 {
		t.Fatal("manga celebration is missing its star")
	}
}

func TestBallAppearanceMotionPreview(t *testing.T) {
	if ParseBallAppearance("", "") != (BallAppearance{}) || ParseBallAppearance("pearl", "b") != (BallAppearance{Material: BallPearl, Eyes: BallEyesArc}) {
		t.Fatal("default or pearl with arc eyes is incorrect")
	}
	for _, appearance := range testBallAppearances() {
		left := BallMotionPreview(64, false, appearance, -1, 0, 200*time.Millisecond, 1)
		right := BallMotionPreview(64, false, appearance, 1, 0, 200*time.Millisecond, 1)
		celebrating := BallMotionPreview(64, false, appearance, 1, 0, BallPreviewFollowTime+300*time.Millisecond, 1)
		settled := BallMotionPreview(64, false, appearance, 1, 0, BallPreviewDuration, 1)
		resting := BallMotionPreview(64, false, appearance, 1, 0, 200*time.Millisecond, 0)
		if bytes.Equal(left, right) || bytes.Equal(right, celebrating) || !bytes.Equal(settled, right) ||
			!bytes.Equal(resting, BallPreview(64, false, appearance)) {
			t.Fatalf("appearance %v did not follow, celebrate once and return to rest", appearance)
		}
	}
}

func TestBallHoverGrowsAboveItsShadow(t *testing.T) {
	const size = 64
	for material := BallClassic; material <= BallPearl; material++ {
		appearance := BallAppearance{Material: material}
		idle := newBallArtwork(false, false, appearance, ballFace{})
		hover := newBallArtwork(false, false, appearance, ballFace{growth: ballHoverGrowth})
		edge := func(art *ballArtwork) int {
			for y := range size {
				if art.pixel(size/2, y, size)>>24 > 170 {
					return y
				}
			}
			return size
		}
		if edge(&hover) >= edge(&idle) {
			t.Errorf("material %v did not grow upward on hover", material)
		}
		if alpha := idle.pixel(size/2, 59, size) >> 24; alpha == 0 || alpha > 44 {
			t.Errorf("material %v has no translucent contact shadow: %d", material, alpha)
		}
	}
}

func TestBallScaleReversesWithoutJumping(t *testing.T) {
	start := time.Now()
	var motion BallScaleMotion
	motion.Set(start, ballHoverGrowth)
	leave := start.Add(90 * time.Millisecond)
	grown := motion.Value(leave)
	if grown <= 0 || grown >= ballHoverGrowth {
		t.Fatalf("ball skipped its hover transition: %f", grown)
	}
	motion.Set(leave, 0)
	if motion.Value(leave) != grown || motion.Value(leave.Add(BallScaleDuration)) != 0 {
		t.Fatal("leaving interrupted the current scale or failed to restore it")
	}
	reenter := leave.Add(100 * time.Millisecond)
	shrunk := motion.Value(reenter)
	motion.Set(reenter, ballHoverGrowth)
	if shrunk >= grown || motion.Value(reenter) != shrunk || motion.Value(reenter.Add(BallScaleDuration)) != ballHoverGrowth {
		t.Fatal("re-entering did not continue from the current scale")
	}
}

func TestBallGazeAcrossDisplays(t *testing.T) {
	position := Point{-1030, 60}
	leftX, leftY := ballGaze(position, 48, Point{-1400, 180})
	rightX, rightY := ballGaze(position, 48, Point{-710, 180})
	if leftX >= -.1 || rightX <= .1 || leftY <= 0 || rightY <= 0 {
		t.Fatalf("expected gaze toward the preview on either side, got (%v, %v) and (%v, %v)", leftX, leftY, rightX, rightY)
	}
	if eased := easeGaze(leftX, rightX); eased <= leftX || eased >= rightX {
		t.Fatalf("gaze did not interpolate toward the pointer: %v", eased)
	}
}

func TestTaskReactionFrames(t *testing.T) {
	const size = 48
	for _, appearance := range testBallAppearances() {
		for _, light := range []bool{true, false} {
			render := func(r BallReaction, phase float64) []byte {
				var face ballFace
				face.applyReaction(r, phase)
				return renderBall(size, light, appearance, face)
			}
			idle := render(0, 0)
			poses := [][]byte{idle}
			for _, r := range []BallReaction{BallStarted, BallStepCompleted, BallCompleted, BallPaused} {
				middle := render(r, .5)
				for _, previous := range poses {
					if bytes.Equal(previous, middle) {
						t.Fatalf("%+v light=%v: indistinguishable reaction %d", appearance, light, r)
					}
				}
				poses = append(poses, middle)
				if bytes.Equal(render(r, .18), middle) || !bytes.Equal(render(r, 1), idle) || r.Duration() <= 0 || r.Duration() > time.Second {
					t.Fatalf("%+v: reaction %d did not animate and settle", appearance, r)
				}
			}
		}
	}
}
