# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
# Run (no CLI args — file picker opens inside the app)
go run .

# Build binary
go build -o swirling .

# Dependencies (one-time system requirement)
brew install ffmpeg
```

There are no tests. Tidy dependencies with `go mod tidy`.

## Architecture

Single-package Go app (`module swirling-graphics`) using **Ebitengine v2** as the game loop and rendering engine.

**Source files:**
- `main.go` — game loop, app state machine, audio loading, frequency analysis
- `ui.go` — `Button` struct, HUD drawing (`DrawHUD`, `DrawRenderProgress`)
- `render.go` — `Renderer` struct, FFmpeg stdin-pipe encoding for offline video export
- `shader.kage` — Kage (Ebitengine's GLSL-like shading language), embedded via `//go:embed`

**App states:** `StateIdle → StateLive → StateRendering → StateRenderDone`

**Data flow:**
1. `main()` compiles `shader.kage` into a `*ebiten.Shader` at startup via `ebiten.NewShader`.
2. Audio file (WAV or MP3) is selected via a native macOS file dialog (`github.com/ncruces/zenity`) in a goroutine; the path is delivered back to the game loop via `audioFileChan`.
3. Audio is loaded into `Game.samples` as `[]float32` mono PCM at 44100 Hz. MP3 is decoded to raw PCM then re-encoded to WAV for Ebitengine's `audio.Player`.
4. **Live mode**: each `Update()` call advances `Game.pos`, runs a naive 8-bin DFT, and computes `Volume`, `Bass`, `Mids`, `Treble`, `Bands[8]`. Each `Draw()` passes those as shader uniforms to `DrawRectShader`.
5. **Render mode**: `Draw()` renders each frame to a 1920×1080 offscreen `*ebiten.Image`, reads raw RGBA pixels, and sends them to a buffered channel. A goroutine (`Renderer.writerLoop`) pipes bytes directly to FFmpeg's stdin, producing a YouTube-spec H.264/AAC MP4. Vsync is disabled during render for maximum throughput.

**Shader modes (keys 1–8):**
Each mode is a separate `func modeXxx(uv, center, t)` in `shader.kage`. The `Fragment` entry point dispatches based on the `Mode` uniform (integer cast from float). All modes receive the same audio uniforms and animate reactively.

| Key | Mode |
|-----|------|
| 1 | Spiral |
| 2 | Mandelbrot |
| 3 | Julia Set |
| 4 | Lissajous |
| 5 | Torus Knot |
| 6 | Reaction-Diffusion |
| 7 | Waveform |
| 8 | Particles |

**Runtime controls:** `[Open Audio]` button = file picker, `[Render to Video]` button = choose save path and start offline render, Space = play/pause (or resume from render-done screen), mouse = interactive distortion, ESC = quit.

## FFmpeg render spec

YouTube-target output: `libx264 -preset slow -crf 18 -profile:v high -level 4.2`, `aac -b:a 192k`, `yuv420p`, `+faststart`, 1920×1080 @ 60fps. Frames are piped as raw RGBA to ffmpeg stdin — no temp files. `-shortest` aligns video length to audio.

## Key constraints

- Kage is not standard GLSL: no `#version`, no `uniform` keyword, no texture samplers in this shader. Variables are declared as package-level `var` with types like `float`, `vec2`, `vec3`, `[8]float`. Loop bounds must be **compile-time constants** in Kage — dynamic loop limits require the `break`-on-index pattern used in `modeParticles`.
- The DFT in `computeFrequencyData` is O(n²) by design — `audioBufSize` (1024) × `numBands` (8) runs per frame. Switching to FFT would require a different band-mapping strategy.
- Audio resampling uses linear interpolation (`resample` func). Stereo is downmixed to mono by averaging channels before storing in `Game.samples`.
