package main

import (
	"bytes"
	_ "embed"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"

	"github.com/go-audio/wav"
	mp3dec "github.com/hajimehoshi/go-mp3"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/ebitenutil"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
)

//go:embed shader.kage
var kageSource []byte

const (
	screenWidth  = 1280
	screenHeight = 720
	audioBufSize = 1024
	numBands     = 8
	targetRate   = 44100
)

var shaderProgram *ebiten.Shader
var audioContext *audio.Context

type Game struct {
	time       float64
	mouseX     float32
	mouseY     float32
	pointCount int
	mode       int
	modeName   string
	samples    []float32
	pos        int
	volume     float32
	bands      [numBands]float32
	bass       float32
	mids       float32
	treble     float32
	playing    bool
	loaded     bool
	loadError  string
	audioPlayer *audio.Player
}

var modeNames = []string{
	"1: Spiral",
	"2: Mandelbrot",
	"3: Julia Set",
	"4: Lissajous",
	"5: Torus Knot",
	"6: Reaction-Diffusion",
	"7: Waveform",
	"8: Particles",
}

func (g *Game) Update() error {
	g.time += 1.0 / 60.0

	x, y := ebiten.CursorPosition()
	g.mouseX = float32(x) / screenWidth
	g.mouseY = float32(y) / screenHeight

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		g.pointCount++
	}
	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonRight) {
		g.pointCount = 0
	}

	if inpututil.IsKeyJustPressed(ebiten.Key1) {
		g.mode = 0; g.modeName = modeNames[0]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key2) {
		g.mode = 1; g.modeName = modeNames[1]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key3) {
		g.mode = 2; g.modeName = modeNames[2]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key4) {
		g.mode = 3; g.modeName = modeNames[3]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key5) {
		g.mode = 4; g.modeName = modeNames[4]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key6) {
		g.mode = 5; g.modeName = modeNames[5]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key7) {
		g.mode = 6; g.modeName = modeNames[6]
	}
	if inpututil.IsKeyJustPressed(ebiten.Key8) {
		g.mode = 7; g.modeName = modeNames[7]
	}

	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		if g.loaded && g.playing {
			g.audioPlayer.Pause()
			g.playing = false
		} else if g.loaded {
			g.audioPlayer.Rewind()
			g.audioPlayer.Play()
			g.playing = true
		}
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		return ebiten.Termination
	}

	g.computeFrequencyData()
	return nil
}

func (g *Game) computeFrequencyData() {
	if !g.loaded || !g.playing || len(g.samples) == 0 {
		g.volume = 0
		for i := range g.bands {
			g.bands[i] = 0
		}
		g.bass = 0
		g.mids = 0
		g.treble = 0
		return
	}

	n := audioBufSize
	if g.pos+n > len(g.samples) {
		n = len(g.samples) - g.pos
		if n <= 0 {
			g.pos = 0
			n = audioBufSize
			if n > len(g.samples) {
				n = len(g.samples)
			}
		}
	}

	buf := make([]float32, n)
	copy(buf, g.samples[g.pos:g.pos+n])
	g.pos += n

	// RMS volume.
	sumSq := 0.0
	for i := 0; i < n; i++ {
		sumSq += float64(buf[i]) * float64(buf[i])
	}
	g.volume = float32(math.Sqrt(sumSq / float64(n))) * 3.0
	if g.volume > 1.0 {
		g.volume = 1.0
	}

	// DFT for 8 frequency bands.
	for k := 0; k < numBands; k++ {
		var re, im float64
		for i := 0; i < n; i++ {
			angle := 2.0 * math.Pi * float64(k) * float64(i) / float64(n)
			re += float64(buf[i]) * math.Cos(angle)
			im -= float64(buf[i]) * math.Sin(angle)
		}
		mag := math.Sqrt(re*re + im*im) / float64(n)
		g.bands[k] = float32(mag) * 5.0
		if g.bands[k] > 1.0 {
			g.bands[k] = 1.0
		}
	}

	g.bass = (g.bands[0] + g.bands[1]) * 0.5
	g.mids = (g.bands[2] + g.bands[3]) * 0.5
	g.treble = (g.bands[4] + g.bands[5] + g.bands[6] + g.bands[7]) * 0.25
}

func (g *Game) Draw(screen *ebiten.Image) {
	uniforms := map[string]interface{}{
		"Time":        g.time,
		"Mouse":       []float32{g.mouseX, g.mouseY},
		"Resolution":  []float32{float32(screenWidth), float32(screenHeight)},
		"MouseActive": float32(1.0),
		"Mode":        float32(g.mode),
		"Volume":      g.volume,
		"Bass":        g.bass,
		"Mids":        g.mids,
		"Treble":      g.treble,
		"Bands":       []float32{g.bands[0], g.bands[1], g.bands[2], g.bands[3], g.bands[4], g.bands[5], g.bands[6], g.bands[7]},
	}

	screen.DrawRectShader(screenWidth, screenHeight, shaderProgram, &ebiten.DrawRectShaderOptions{
		Uniforms: uniforms,
	})

	hudY := screenHeight - 50
	ebitenutil.DebugPrintAt(screen, g.modeName, 10, hudY-20)
	if g.loaded {
		status := "PAUSED"
		if g.playing {
			status = "PLAYING"
		}
		ebitenutil.DebugPrintAt(screen, fmt.Sprintf("Audio: %s %.0f%% | Space: toggle | Click (%d) | ESC quit", status, g.volume*100, g.pointCount), 10, hudY)
	} else if g.loadError != "" {
		ebitenutil.DebugPrintAt(screen, "Usage: go run . -audio file.wav", 10, hudY-20)
		ebitenutil.DebugPrintAt(screen, g.loadError, 10, hudY)
	} else {
		ebitenutil.DebugPrintAt(screen, "Usage: go run . -audio file.wav", 10, hudY-20)
		ebitenutil.DebugPrintAt(screen, "Press any mode key to start", 10, hudY)
	}
}

func (g *Game) Layout(outsideWidth, outsideHeight int) (int, int) {
	return screenWidth, screenHeight
}

func main() {
	audioFile := flag.String("audio", "", "Path to WAV audio file")
	flag.Parse()

	var err error
	shaderProgram, err = ebiten.NewShader(kageSource)
	if err != nil {
		log.Fatalf("failed to compile shader: %v", err)
	}
	defer shaderProgram.Dispose()

	audioContext = audio.NewContext(targetRate)

	game := &Game{
		time:     0,
		mode:     0,
		modeName: modeNames[0],
	}

	if *audioFile != "" {
		if err := game.loadAudio(*audioFile); err != nil {
			game.loadError = fmt.Sprintf("Failed to load audio: %v", err)
			game.loaded = false
		} else {
			game.loaded = true
			game.playing = true
			game.audioPlayer.Play()
		}
	}

	ebiten.SetWindowSize(screenWidth, screenHeight)
	ebiten.SetWindowTitle("Swirling Complex Functions — Audio Reactive")
	ebiten.SetWindowResizable(true)

	if err := ebiten.RunGame(game); err != nil {
		log.Fatal(err)
	}
}

func (g *Game) loadAudio(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()

	data, err := io.ReadAll(f)
	if err != nil {
		return err
	}

	// Try MP3 first (check magic bytes: ID3 or FFF/FF2/FF8..).
	isMP3 := len(data) >= 3 && (data[0] == 0xFF && (data[1]&0xE0) == 0xE0 ||
		(data[2] == 0x49 && data[3] == 0x44 && data[4] == 0x33))

	if isMP3 {
		return g.loadMP3(bytes.NewReader(data), data)
	}

	// Fall back to WAV.
	return g.loadWAV(data)
}

func (g *Game) loadWAV(data []byte) error {
	r := bytes.NewReader(data)
	w := wav.NewDecoder(r)

	audioFmt := w.Format()
	srcRate := audioFmt.SampleRate
	srcChans := audioFmt.NumChannels

	pcmBuf, err := w.FullPCMBuffer()
	if err != nil {
		return fmt.Errorf("failed to read PCM data: %w", err)
	}

	floatBuf := pcmBuf.AsFloat32Buffer()
	rawSamples := floatBuf.Data

	if srcRate != targetRate {
		rawSamples = resample(rawSamples, int(srcRate), targetRate)
	}

	if srcChans > 1 {
		g.samples = make([]float32, len(rawSamples)/int(srcChans))
		for i := 0; i < len(g.samples); i++ {
			sum := 0.0
			for c := 0; c < int(srcChans); c++ {
				sum += float64(rawSamples[i*int(srcChans)+c])
			}
			g.samples[i] = float32(sum / float64(srcChans))
		}
	} else {
		g.samples = make([]float32, len(rawSamples))
		copy(g.samples, rawSamples)
	}

	player, err := audioContext.NewPlayer(bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create audio player: %w", err)
	}
	g.audioPlayer = player

	return nil
}

func (g *Game) loadMP3(r io.Reader, rawData []byte) error {
	d, err := mp3dec.NewDecoder(r)
	if err != nil {
		return fmt.Errorf("failed to create MP3 decoder: %w", err)
	}

	srcRate := d.SampleRate()

	// Read all raw PCM data from the MP3 decoder.
	buf := make([]byte, 4096)
	var rawPCM []byte
	for {
		n, err := d.Read(buf)
		if n > 0 {
			rawPCM = append(rawPCM, buf[:n]...)
		}
		if err != nil {
			break
		}
	}

	// Convert 16-bit LE PCM to float32 [-1, 1].
	totalSamples := len(rawPCM) / 2
	g.samples = make([]float32, totalSamples)
	for i := 0; i < totalSamples; i++ {
		sample := int16(rawPCM[i*2]) | int16(rawPCM[i*2+1])<<8
		g.samples[i] = float32(sample) / 32768.0
	}

	if srcRate != targetRate {
		g.samples = resample(g.samples, srcRate, targetRate)
	}

	// Encode back to WAV for Ebitengine playback.
	wavData, err := encodePCMToWAV(g.samples, targetRate)
	if err != nil {
		return fmt.Errorf("failed to encode WAV: %w", err)
	}

	player, err := audioContext.NewPlayer(bytes.NewReader(wavData))
	if err != nil {
		return fmt.Errorf("failed to create audio player: %w", err)
	}
	g.audioPlayer = player

	return nil
}

// encodePCMToWAV encodes float32 samples into a minimal WAV file.
func encodePCMToWAV(samples []float32, sampleRate int) ([]byte, error) {
	numChannels := int16(1)
	bitsPerSample := int16(16)
	byteRate := int32(sampleRate) * int32(numChannels) * int32(bitsPerSample) / 8
	blockAlign := int16(int(numChannels) * int(bitsPerSample) / 8)
	dataSize := int32(len(samples)) * int32(bitsPerSample) / 8

	buf := &bytes.Buffer{}

	buf.WriteString("RIFF")
	buf.WriteString(int32LE(36 + int32(dataSize)))
	buf.WriteString("WAVE")

	buf.WriteString("fmt ")
	buf.WriteString(int32LE(16))
	buf.WriteString(int16LE(1))
	buf.WriteString(int16LE(numChannels))
	buf.WriteString(int32LE(int32(sampleRate)))
	buf.WriteString(int32LE(byteRate))
	buf.WriteString(int16LE(blockAlign))
	buf.WriteString(int16LE(bitsPerSample))

	buf.WriteString("data")
	buf.WriteString(int32LE(dataSize))
	for _, s := range samples {
		val := int16(s * 32767)
		if val > 32767 {
			val = 32767
		} else if val < -32768 {
			val = -32768
		}
		buf.WriteByte(byte(val & 0xFF))
		buf.WriteByte(byte((val >> 8) & 0xFF))
	}

	return buf.Bytes(), nil
}

func int32LE(i int32) string {
	return string([]byte{byte(i), byte(i >> 8), byte(i >> 16), byte(i >> 24)})
}

func int16LE(i int16) string {
	return string([]byte{byte(i), byte(i >> 8)})
}

// resample resamples audio data from srcRate to dstRate using linear interpolation.
func resample(src []float32, srcRate, dstRate int) []float32 {
	if srcRate == dstRate {
		return src
	}
	dstLen := int(float64(len(src)) * float64(dstRate) / float64(srcRate))
	dst := make([]float32, dstLen)
	for i := 0; i < dstLen; i++ {
		frac := float64(i) * float64(srcRate) / float64(dstRate)
		idx := int(frac)
		t := frac - float64(idx)
		if idx+1 < len(src) {
			dst[i] = float32(float64(src[idx])*(1-t) + float64(src[idx+1])*t)
		} else if idx < len(src) {
			dst[i] = src[idx]
		}
	}
	return dst
}
