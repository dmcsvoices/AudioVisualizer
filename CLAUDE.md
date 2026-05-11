# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Commands

```bash
# Run directly (recommended during development)
go run . -audio path/to/file.wav
go run . -audio path/to/file.mp3

# Build binary
go build -o swirling .

# Run compiled binary
./swirling -audio path/to/file.wav
```

There are no tests. Tidy dependencies with `go mod tidy`.

## Architecture

Single-package Go app (`module swirling-graphics`) using **Ebitengine v2** as the game loop and rendering engine.

**Two source files:**
- `main.go` — all Go logic: game loop, audio loading, frequency analysis
- `shader.kage` — Kage (Ebitengine's GLSL-like shading language), embedded via `//go:embed`

**Data flow:**
1. `main()` compiles `shader.kage` into a `*ebiten.Shader` at startup via `ebiten.NewShader`.
2. Audio file (WAV or MP3) is loaded into `Game.samples` as `[]float32` mono PCM at 44100 Hz. MP3 is decoded to raw PCM then re-encoded to WAV in memory — Ebitengine's audio player requires an `io.Reader` over WAV data.
3. Each `Update()` call advances `Game.pos` through the sample buffer, runs a naive 8-bin DFT, and computes `Volume`, `Bass`, `Mids`, `Treble`, and `Bands[8]`.
4. Each `Draw()` call passes those values as **shader uniforms** to `DrawRectShader`, which runs `shader.kage` over the full 1280×720 framebuffer.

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

**Runtime controls:** Space = play/pause, mouse = interactive distortion, ESC = quit.

## Key constraints

- Kage is not standard GLSL: no `#version`, no `uniform` keyword, no texture samplers in this shader. Variables are declared as package-level `var` with types like `float`, `vec2`, `vec3`, `[8]float`. Loop bounds must be **compile-time constants** in Kage — dynamic loop limits require the `break`-on-index pattern used in `modeParticles`.
- The DFT in `computeFrequencyData` is O(n²) by design — `audioBufSize` (1024) × `numBands` (8) runs per frame. Switching to FFT would require a different band-mapping strategy.
- Audio resampling uses linear interpolation (`resample` func). Stereo is downmixed to mono by averaging channels before storing in `Game.samples`.
