# AudioVisualizer

Audio-reactive visual synthesizer built in Go. Load any MP3 or WAV file, watch it drive a live GPU shader visualization, and export a YouTube-ready 1920×1080 60fps MP4 with audio — all from a simple desktop app.

## Features

- **8 shader modes** — Spiral, Mandelbrot, Julia Set, Lissajous, Torus Knot, Reaction-Diffusion, Waveform, Particles
- **Audio-reactive** — per-frame DFT drives Bass, Mids, Treble, and 8 frequency bands as shader uniforms
- **Live visualizer** — real-time playback with mouse interaction and mode switching
- **Offline video export** — renders at 1920×1080 60fps, pipes raw frames to FFmpeg, outputs H.264/AAC MP4 ready for YouTube
- **Native file dialogs** — macOS Open/Save sheets for audio selection and video output path
- **No CLI args needed** — everything is controlled from inside the running window

## Requirements

- **Go 1.24+**
- **macOS** (Apple Silicon or Intel)
- **FFmpeg** — required for video export only

```bash
brew install ffmpeg
```

## Installation

```bash
git clone https://github.com/dmcsvoices/AudioVisualizer.git
cd AudioVisualizer
go build -o swirling .
```

## Usage

```bash
# Run from source
go run .

# Or run the compiled binary
./swirling
```

The app opens immediately — no command-line arguments required.

1. Click **[Open Audio]** to open a file picker and load an MP3 or WAV file
2. The visualizer starts playing automatically in Live mode
3. Switch modes with keys **1–8** and interact with the mouse
4. To export a video, click **[Render to Video]** (visible once a file is loaded)

## Controls

| Input | Action |
|-------|--------|
| `[Open Audio]` button | Open a native file picker to load MP3 or WAV |
| `[Render to Video]` button | Choose an output path and begin offline render |
| Keys **1–8** | Switch shader mode |
| **Space** | Toggle play / pause (or return to live mode from render-done screen) |
| **Mouse** | Interactive distortion on most modes |
| **ESC** | Quit |

## Video Export

Clicking **[Render to Video]** opens a Save dialog, then:

- Disables vsync so the render runs as fast as the GPU allows
- Renders each frame at **1920×1080** to an offscreen image (separate from the display window)
- Pipes raw RGBA bytes directly to FFmpeg's stdin — no temp files written to disk
- FFmpeg encodes with `libx264 -crf 18 -preset slow` + `aac -b:a 192k` + `-movflags +faststart`
- Output is YouTube-compatible (1080p60, `yuv420p`, fast-start for streaming)

A progress bar is shown during render. When complete, the output path appears in the HUD and the app returns to Live mode when you press Space.

## How It Works

- **Ebitengine v2** provides the game loop, GPU rendering, and audio playback
- **Kage shader** (`shader.kage`, embedded at compile time) is the fragment shader powering all 8 visual modes; it receives audio analysis data as uniforms each frame
- **Frequency analysis** — a naive 8-bin DFT runs on a 1024-sample window each frame, producing `Volume`, `Bass`, `Mids`, `Treble`, and `Bands[8]`
- **MP3 support** — decoded with `hajimehoshi/go-mp3`, resampled to 44100 Hz, stereo downmixed to mono for analysis
- **FFmpeg pipe** — `render.go` starts FFmpeg as a subprocess and streams raw RGBA frames to its stdin, with a goroutine draining a buffered channel to avoid blocking `Draw()`
