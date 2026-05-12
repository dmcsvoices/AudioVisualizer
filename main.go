package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"io"
	"log"
	"math"
	"os"

	"github.com/go-audio/wav"
	mp3dec "github.com/hajimehoshi/go-mp3"
	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/ncruces/zenity"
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

type AppState int

const (
	StateIdle      AppState = iota
	StateLive
	StateRendering
	StateRenderDone
)

var shaderProgram *ebiten.Shader
var audioContext *audio.Context

type Game struct {
	state         AppState
	audioFile     string
	audioDuration float64

	time     float64
	mouseX   float32
	mouseY   float32
	mode     int
	modeName string

	samples     []float32
	pos         int
	volume      float32
	bands       [numBands]float32
	bass        float32
	mids        float32
	treble      float32

	smoothVolume float32
	smoothBands  [numBands]float32
	smoothBass   float32
	smoothMids   float32
	smoothTreble float32

	energyHistory [43]float32
	energyHead    int
	beatFlash     float32

	feedbackA       *ebiten.Image
	feedbackB       *ebiten.Image
	feedbackPing    bool
	feedbackEnabled bool
	feedbackDecay   float32

	playing     bool
	loaded      bool
	loadError   string
	audioPlayer *audio.Player

	audioFileChan  chan string
	renderSaveChan chan string
	pickerActive   bool
	saverActive    bool

	renderer    *Renderer
	renderError string
	renderPath  string
}

var modeNames = []string{
	"1: Spiral", "2: Mandelbrot", "3: Julia Set", "4: Lissajous",
	"5: Torus Knot", "6: Reaction-Diffusion", "7: Waveform", "8: Particles",
	"9: Newton Fractal", "0: Domain Coloring", "-: Clifford Attractor",
	"=: Raymarching SDF", "\\: Voronoi",
}

func (g *Game) Update() error {
	// Poll for audio file selection result
	select {
	case path := <-g.audioFileChan:
		g.pickerActive = false
		if path != "" {
			if g.audioPlayer != nil {
				g.audioPlayer.Close()
				g.audioPlayer = nil
			}
			if err := g.loadAudio(path); err != nil {
				g.loadError = err.Error()
				g.loaded = false
			} else {
				g.audioFile = path
				g.audioDuration = float64(len(g.samples)) / float64(targetRate)
				g.loaded = true
				g.loadError = ""
				g.time = 0
				g.pos = 0
				g.state = StateLive
				g.playing = true
				g.audioPlayer.Play()
			}
		}
	default:
	}

	// Poll for render save-path selection result
	select {
	case path := <-g.renderSaveChan:
		g.saverActive = false
		if path != "" {
			g.startRender(path)
		}
	default:
	}

	// Poll for render completion
	if g.state == StateRendering && g.renderer != nil {
		select {
		case err := <-g.renderer.done:
			outPath := g.renderer.outputPath
			g.renderer = nil
			ebiten.SetVsyncEnabled(true)
			g.time = 0
			g.pos = 0
			g.renderError = ""
			if err != nil {
				g.renderError = err.Error()
			} else {
				g.renderPath = outPath
			}
			g.state = StateRenderDone
		default:
		}
	}

	// Render loop is driven by Draw(); Update() only does bookkeeping above.
	if g.state == StateRendering {
		return nil
	}

	g.time += 1.0 / 60.0

	x, y := ebiten.CursorPosition()
	g.mouseX = float32(x) / screenWidth
	g.mouseY = float32(y) / screenHeight

	if inpututil.IsMouseButtonJustPressed(ebiten.MouseButtonLeft) {
		mx, my := ebiten.CursorPosition()
		g.handleButtonClick(mx, my)
	}

	// Mode keys 1-8
	for i := 0; i < 8; i++ {
		if inpututil.IsKeyJustPressed(ebiten.Key1 + ebiten.Key(i)) {
			g.mode = i
			g.modeName = modeNames[i]
		}
	}
	// Mode keys 9, 0, -, =, \ for modes 8-12
	extraKeys := []struct {
		key  ebiten.Key
		mode int
	}{
		{ebiten.Key9, 8},
		{ebiten.Key0, 9},
		{ebiten.KeyMinus, 10},
		{ebiten.KeyEqual, 11},
		{ebiten.KeyBackslash, 12},
	}
	for _, ek := range extraKeys {
		if inpututil.IsKeyJustPressed(ek.key) {
			g.mode = ek.mode
			g.modeName = modeNames[ek.mode]
		}
	}
	// Feedback controls
	if inpututil.IsKeyJustPressed(ebiten.KeyT) {
		g.feedbackEnabled = !g.feedbackEnabled
		if g.feedbackDecay == 0 {
			g.feedbackDecay = 0.85
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyBracketLeft) {
		g.feedbackDecay -= 0.05
		if g.feedbackDecay < 0 {
			g.feedbackDecay = 0
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyBracketRight) {
		g.feedbackDecay += 0.05
		if g.feedbackDecay > 0.97 {
			g.feedbackDecay = 0.97
		}
	}

	if inpututil.IsKeyJustPressed(ebiten.KeySpace) {
		switch g.state {
		case StateLive:
			if g.loaded {
				if g.playing {
					g.audioPlayer.Pause()
					g.playing = false
				} else {
					g.audioPlayer.Rewind()
					g.audioPlayer.Play()
					g.playing = true
				}
			}
		case StateRenderDone:
			g.state = StateLive
			if g.loaded {
				g.audioPlayer.Rewind()
				g.audioPlayer.Play()
				g.playing = true
			}
		}
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		return ebiten.Termination
	}

	g.computeFrequencyData(audioBufSize)
	return nil
}

func (g *Game) handleButtonClick(mx, my int) {
	if openAudioButton().Contains(mx, my) && !g.pickerActive {
		g.pickerActive = true
		go func() {
			f, err := zenity.SelectFile(
				zenity.Title("Select Audio File"),
				zenity.FileFilters{{Name: "Audio Files", Patterns: []string{"*.mp3", "*.wav"}}},
			)
			if err == nil {
				g.audioFileChan <- f
			} else {
				g.audioFileChan <- "" // cancelled or error — signals pickerActive reset
			}
		}()
		return
	}

	if startRenderButton().Contains(mx, my) && g.loaded && g.state == StateLive && !g.saverActive {
		g.saverActive = true
		go func() {
			path, err := zenity.SelectFileSave(
				zenity.Title("Save Video As"),
				zenity.FileFilters{{Name: "MP4 Video", Patterns: []string{"*.mp4"}}},
				zenity.Filename("visualizer.mp4"),
			)
			if err == nil {
				g.renderSaveChan <- path
			} else {
				g.renderSaveChan <- "" // cancelled
			}
		}()
	}
}

func (g *Game) startRender(outputPath string) {
	g.renderError = ""
	if g.playing {
		g.audioPlayer.Pause()
		g.playing = false
	}
	r, err := NewRenderer(g.audioFile, outputPath, g.audioDuration)
	if err != nil {
		g.renderError = err.Error()
		g.state = StateRenderDone
		return
	}
	g.renderer = r
	g.time = 0
	g.pos = 0
	g.state = StateRendering
	ebiten.SetVsyncEnabled(false)
}

func (g *Game) ensureFeedbackImages(w, h int) {
	if g.feedbackA == nil || g.feedbackA.Bounds().Dx() != w {
		g.feedbackA = ebiten.NewImage(w, h)
		g.feedbackB = ebiten.NewImage(w, h)
	}
}

func (g *Game) Draw(screen *ebiten.Image) {
	if g.state == StateRendering && g.renderer != nil {
		g.drawRenderFrame(screen)
		return
	}

	uniforms := g.buildUniforms(float32(screenWidth), float32(screenHeight))

	var images [4]*ebiten.Image
	if g.feedbackEnabled {
		g.ensureFeedbackImages(screenWidth, screenHeight)
		if g.feedbackPing {
			images[0] = g.feedbackB
		} else {
			images[0] = g.feedbackA
		}
	}

	dst := screen
	if g.feedbackEnabled {
		if g.feedbackPing {
			dst = g.feedbackA
		} else {
			dst = g.feedbackB
		}
	}

	dst.DrawRectShader(screenWidth, screenHeight, shaderProgram, &ebiten.DrawRectShaderOptions{
		Uniforms: uniforms,
		Images:   images,
	})

	if g.feedbackEnabled {
		screen.DrawImage(dst, nil)
		g.feedbackPing = !g.feedbackPing
	}

	DrawHUD(screen, g)
}

func (g *Game) drawRenderFrame(screen *ebiten.Image) {
	r := g.renderer

	if r.finishing {
		// Show the last rendered frame while FFmpeg finalizes
		op := &ebiten.DrawImageOptions{}
		op.GeoM.Scale(float64(screenWidth)/float64(renderWidth), float64(screenHeight)/float64(renderHeight))
		screen.DrawImage(r.offscreen, op)
		DrawRenderProgress(screen, r.Progress, r.outputPath, true)
		return
	}

	// Render shader at 1920x1080 to offscreen image
	uniforms := g.buildUniforms(float32(renderWidth), float32(renderHeight))
	r.offscreen.DrawRectShader(renderWidth, renderHeight, shaderProgram, &ebiten.DrawRectShaderOptions{
		Uniforms: uniforms,
	})

	// Read pixels and push to FFmpeg pipe (blocks naturally if encoder is behind)
	pixels := make([]byte, renderWidth*renderHeight*4)
	r.offscreen.ReadPixels(pixels)
	r.frameChan <- pixels

	// Advance render state
	r.framesDone++
	r.Progress = float32(r.framesDone) / float32(r.totalFrames)
	g.time += 1.0 / 60.0
	g.computeFrequencyData(samplesPerRenderFrame)

	// Draw scaled preview to window
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(float64(screenWidth)/float64(renderWidth), float64(screenHeight)/float64(renderHeight))
	screen.DrawImage(r.offscreen, op)
	DrawRenderProgress(screen, r.Progress, r.outputPath, false)

	// Check completion
	if r.framesDone >= r.totalFrames {
		r.finishing = true
		close(r.frameChan)
	}
}

func (g *Game) buildUniforms(w, h float32) map[string]interface{} {
	mouseX, mouseY := g.mouseX, g.mouseY
	mouseActive := float32(1.0)
	if g.state == StateRendering {
		mouseX, mouseY = 0.5, 0.5
		mouseActive = 0.0
	}
	feedbackDecay := float32(0.0)
	if g.feedbackEnabled && g.state != StateRendering {
		feedbackDecay = g.feedbackDecay
	}
	return map[string]interface{}{
		"Time":          float32(g.time),
		"Mouse":         []float32{mouseX, mouseY},
		"Resolution":    []float32{w, h},
		"MouseActive":   mouseActive,
		"Mode":          float32(g.mode),
		"Volume":        g.smoothVolume,
		"Bass":          g.smoothBass,
		"Mids":          g.smoothMids,
		"Treble":        g.smoothTreble,
		"Beat":          g.beatFlash,
		"FeedbackDecay": feedbackDecay,
		"Bands": []float32{g.smoothBands[0], g.smoothBands[1], g.smoothBands[2], g.smoothBands[3], g.smoothBands[4], g.smoothBands[5], g.smoothBands[6], g.smoothBands[7]},
	}
}

func (g *Game) Layout(outsideWidth, outsideHeight int) (int, int) {
	return screenWidth, screenHeight
}

func main() {
	var err error
	shaderProgram, err = ebiten.NewShader(kageSource)
	if err != nil {
		log.Fatalf("failed to compile shader: %v", err)
	}
	defer shaderProgram.Dispose()

	audioContext = audio.NewContext(targetRate)

	game := &Game{
		state:          StateIdle,
		mode:           0,
		modeName:       modeNames[0],
		audioFileChan:  make(chan string, 1),
		renderSaveChan: make(chan string, 1),
	}

	ebiten.SetWindowSize(screenWidth, screenHeight)
	ebiten.SetWindowTitle("Swirling Complex Functions — Audio Reactive")
	ebiten.SetWindowResizable(true)

	if err := ebiten.RunGame(game); err != nil {
		log.Fatal(err)
	}
}

func (g *Game) computeFrequencyData(windowSize int) {
	isActive := g.playing || g.state == StateRendering
	if !g.loaded || !isActive || len(g.samples) == 0 {
		g.volume = 0
		for i := range g.bands {
			g.bands[i] = 0
		}
		g.bass = 0
		g.mids = 0
		g.treble = 0
		return
	}

	n := windowSize
	if g.pos+n > len(g.samples) {
		n = len(g.samples) - g.pos
		if n <= 0 {
			g.pos = 0
			n = windowSize
			if n > len(g.samples) {
				n = len(g.samples)
			}
		}
	}

	buf := make([]float32, n)
	copy(buf, g.samples[g.pos:g.pos+n])
	g.pos += n

	sumSq := 0.0
	for i := 0; i < n; i++ {
		sumSq += float64(buf[i]) * float64(buf[i])
	}
	g.volume = float32(math.Sqrt(sumSq/float64(n))) * 3.0
	if g.volume > 1.0 {
		g.volume = 1.0
	}

	for k := 0; k < numBands; k++ {
		var re, im float64
		for i := 0; i < n; i++ {
			angle := 2.0 * math.Pi * float64(k) * float64(i) / float64(n)
			re += float64(buf[i]) * math.Cos(angle)
			im -= float64(buf[i]) * math.Sin(angle)
		}
		mag := math.Sqrt(re*re+im*im) / float64(n)
		g.bands[k] = float32(mag) * 5.0
		if g.bands[k] > 1.0 {
			g.bands[k] = 1.0
		}
	}

	g.bass = (g.bands[0] + g.bands[1]) * 0.5
	g.mids = (g.bands[2] + g.bands[3]) * 0.5
	g.treble = (g.bands[4] + g.bands[5] + g.bands[6] + g.bands[7]) * 0.25

	const alpha = float32(0.25)
	g.smoothVolume = alpha*g.volume + (1-alpha)*g.smoothVolume
	for i := range g.bands {
		g.smoothBands[i] = alpha*g.bands[i] + (1-alpha)*g.smoothBands[i]
	}
	g.smoothBass = (g.smoothBands[0] + g.smoothBands[1]) * 0.5
	g.smoothMids = (g.smoothBands[2] + g.smoothBands[3]) * 0.5
	g.smoothTreble = (g.smoothBands[4] + g.smoothBands[5] + g.smoothBands[6] + g.smoothBands[7]) * 0.25

	instantEnergy := g.smoothBass
	var avgEnergy float32
	for _, e := range g.energyHistory {
		avgEnergy += e
	}
	avgEnergy /= float32(len(g.energyHistory))
	if instantEnergy > 1.5*avgEnergy && instantEnergy > 0.1 {
		g.beatFlash = 1.0
	}
	g.beatFlash *= 0.85
	g.energyHistory[g.energyHead%43] = instantEnergy
	g.energyHead++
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

	isMP3 := len(data) >= 3 && (data[0] == 0xFF && (data[1]&0xE0) == 0xE0 ||
		(len(data) >= 5 && data[0] == 0x49 && data[1] == 0x44 && data[2] == 0x33))

	if isMP3 {
		return g.loadMP3(bytes.NewReader(data), data)
	}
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

	totalSamples := len(rawPCM) / 2
	pcm16 := make([]float32, totalSamples)
	for i := 0; i < totalSamples; i++ {
		sample := int16(rawPCM[i*2]) | int16(rawPCM[i*2+1])<<8
		pcm16[i] = float32(sample) / 32768.0
	}

	if srcRate != targetRate {
		pcm16 = resample(pcm16, srcRate, targetRate)
	}

	// go-mp3 always decodes stereo interleaved. Downmix to mono for analysis
	// using len(pcm16) *after* resampling — totalSamples reflects the pre-resample size.
	n := len(pcm16)
	g.samples = make([]float32, n/2)
	for i := range g.samples {
		g.samples[i] = (pcm16[i*2] + pcm16[i*2+1]) * 0.5
	}

	wavData, err := encodePCMToWAV(pcm16, targetRate)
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
