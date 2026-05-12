package main

import (
	"fmt"
	"io"
	"os/exec"

	"github.com/hajimehoshi/ebiten/v2"
)

const (
	renderWidth           = 1920
	renderHeight          = 1080
	samplesPerRenderFrame = targetRate / 60 // 735 samples at 44100 Hz
)

type Renderer struct {
	cmd        *exec.Cmd
	frameChan  chan []byte
	done       chan error
	offscreen  *ebiten.Image
	outputPath string

	totalFrames int
	framesDone  int
	Progress    float32
	finishing   bool
}

func NewRenderer(audioFile, outputPath string, audioDuration float64) (*Renderer, error) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, fmt.Errorf("ffmpeg not found — install with: brew install ffmpeg")
	}

	totalFrames := int(audioDuration*60) + 1

	cmd := exec.Command("ffmpeg", "-y",
		"-f", "rawvideo",
		"-pixel_format", "rgba",
		"-video_size", fmt.Sprintf("%dx%d", renderWidth, renderHeight),
		"-framerate", "60",
		"-i", "pipe:0",
		"-i", audioFile,
		"-c:v", "libx264",
		"-preset", "slow",
		"-crf", "18",
		"-profile:v", "high",
		"-level", "4.2",
		"-c:a", "aac",
		"-b:a", "192k",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		"-shortest",
		outputPath,
	)

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("ffmpeg stdin pipe: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("ffmpeg start: %w", err)
	}

	r := &Renderer{
		cmd:         cmd,
		frameChan:   make(chan []byte, 4),
		done:        make(chan error, 1),
		offscreen:   ebiten.NewImage(renderWidth, renderHeight),
		outputPath:  outputPath,
		totalFrames: totalFrames,
	}
	go r.writerLoop(stdin)
	return r, nil
}

func (r *Renderer) writerLoop(stdin io.WriteCloser) {
	var firstErr error
	for pixels := range r.frameChan {
		if firstErr == nil {
			if _, err := stdin.Write(pixels); err != nil {
				firstErr = err
			}
		}
	}
	stdin.Close()
	if firstErr != nil {
		r.cmd.Wait()
		r.done <- firstErr
		return
	}
	r.done <- r.cmd.Wait()
}
