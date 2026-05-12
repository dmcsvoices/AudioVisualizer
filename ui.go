package main

import (
	"fmt"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

type Button struct {
	X, Y, W, H int
	Label       string
}

func (b Button) Contains(x, y int) bool {
	return x >= b.X && x < b.X+b.W && y >= b.Y && y < b.Y+b.H
}

func drawButton(screen *ebiten.Image, b Button, highlighted bool) {
	bg := color.RGBA{20, 20, 50, 200}
	if highlighted {
		bg = color.RGBA{60, 60, 130, 230}
	}
	vector.DrawFilledRect(screen, float32(b.X), float32(b.Y), float32(b.W), float32(b.H), bg, false)
	border := color.RGBA{120, 120, 200, 255}
	vector.DrawFilledRect(screen, float32(b.X), float32(b.Y), float32(b.W), 1, border, false)
	vector.DrawFilledRect(screen, float32(b.X), float32(b.Y+b.H-1), float32(b.W), 1, border, false)
	vector.DrawFilledRect(screen, float32(b.X), float32(b.Y), 1, float32(b.H), border, false)
	vector.DrawFilledRect(screen, float32(b.X+b.W-1), float32(b.Y), 1, float32(b.H), border, false)
	ebitenutil.DebugPrintAt(screen, b.Label, b.X+6, b.Y+5)
}

func openAudioButton() Button {
	return Button{X: 10, Y: 8, W: 110, H: 22, Label: "Open Audio"}
}

func startRenderButton() Button {
	return Button{X: 130, Y: 8, W: 135, H: 22, Label: "Render to Video"}
}

func DrawHUD(screen *ebiten.Image, g *Game) {
	drawButton(screen, openAudioButton(), g.pickerActive)
	if g.loaded && g.state == StateLive {
		drawButton(screen, startRenderButton(), g.saverActive)
	}

	hudY := screenHeight - 50
	ebitenutil.DebugPrintAt(screen, g.modeName, 10, hudY-20)

	switch g.state {
	case StateIdle:
		msg := "Click [Open Audio] to load a file  |  Keys 1-8: switch modes  |  ESC: quit"
		if g.loadError != "" {
			msg = "Error: " + g.loadError
		}
		ebitenutil.DebugPrintAt(screen, msg, 10, hudY)
	case StateLive:
		status := "PAUSED"
		if g.playing {
			status = "PLAYING"
		}
		feedbackStr := ""
		if g.feedbackEnabled {
			feedbackStr = fmt.Sprintf("  |  Trail: %.0f%%  [/]", g.feedbackDecay*100)
		}
		ebitenutil.DebugPrintAt(screen,
			fmt.Sprintf("Audio: %s  Vol: %.0f%%  |  T: trails%s  |  1-8/9/0/-/=: mode  |  ESC: quit",
				status, g.volume*100, feedbackStr),
			10, hudY)
	case StateRenderDone:
		if g.renderError != "" {
			ebitenutil.DebugPrintAt(screen, "Render failed: "+g.renderError, 10, hudY)
		} else {
			path := g.renderPath
			if len(path) > 70 {
				path = "..." + path[len(path)-67:]
			}
			ebitenutil.DebugPrintAt(screen, "Done!  Saved: "+path, 10, hudY)
		}
		ebitenutil.DebugPrintAt(screen, "Press Space to resume live view", 10, hudY+14)
	}
}

func DrawRenderProgress(screen *ebiten.Image, progress float32, outputPath string, finalizing bool) {
	barX := 20
	barY := screenHeight/2 - 10
	barW := screenWidth - 40
	barH := 20

	vector.DrawFilledRect(screen,
		float32(barX), float32(barY), float32(barW), float32(barH),
		color.RGBA{20, 20, 50, 210}, false)

	if fill := int(float32(barW) * progress); fill > 0 {
		vector.DrawFilledRect(screen,
			float32(barX), float32(barY), float32(fill), float32(barH),
			color.RGBA{70, 110, 220, 255}, false)
	}

	label := fmt.Sprintf("Rendering... %.1f%%", progress*100)
	if finalizing {
		label = fmt.Sprintf("Encoding audio + finalizing...  %.1f%%", progress*100)
	}
	ebitenutil.DebugPrintAt(screen, label, barX+barW/2-70, barY+4)

	path := outputPath
	if len(path) > 80 {
		path = "..." + path[len(path)-77:]
	}
	ebitenutil.DebugPrintAt(screen, "→ "+path, barX, barY+barH+6)
}
