# song2ir

**song2ir** turns a song recording into a guitar-cabinet impulse response (IR) you can load into any amp simulator.

Pick a track you like the tone of, and the app extracts the spectral voicing of its guitar bus — the cabinet character — and writes it out as a standard 24-bit/48 kHz WAV IR. A browser UI gives you a live tone-shaping panel (tilt, bells, shelves, band limits), an audible preview through the shaped IR, and one-click export.

Zero external Go dependencies: Go standard library plus `ffmpeg` called via `os/exec`.

---

## How it works

```
song.mp3 (full mix, any format ffmpeg reads)
   │  decode + resample to 48 kHz stereo (ffmpeg, soxr)
   ▼
GUITAR EXTRACTION — side channel (L−R)/2
   │  rhythm guitars are hard-panned L/R in most productions;
   │  bass, kick, snare and vocals are centered and cancel out
   ▼
WINDOW SELECTION — 8192-sample Hann slices (hop 4096)
   │  reject the most cymbal-heavy 10 %, take the loudest 1200,
   │  spread 306 of them evenly across 24 song sections
   ▼
SPECTRUM — 26 log-spaced bands (40 Hz – 16 kHz), smoothed
   ▼
TONE STACK — HPF/LPF, shelves, parametric bells, tilt (all adjustable)
   ▼
MINIMUM-PHASE SYNTHESIS — real cepstrum (log|H| → fold → exp → IFFT)
   │  impulse peaks within the first samples, no pre-ringing
   ▼
cab.wav — 0.5 s, 24-bit/48 kHz mono, peak −1 dBFS
```

The result is a linear spectral clone of the song's guitar voicing — load it after a high-gain amp sim and the sim takes on the recording's cab character. (It is a tone match, not a physical measurement of a real cabinet.)

## Features

- **Web UI** at `http://127.0.0.1:8080` — no frameworks, vanilla JS + canvas
- **Live shaped curve** — the IR spectrum redraws as you move any slider
- **Tone stack** — HPF/LPF with slopes, low/high shelf, 4 parametric bells, tilt (dB/oct + start), IR length/fade/peak
- **Built-in presets** — `Flat`, `Smooth`, `Scooped`, `Forward`, `Dark`; save your own
- **Live preview** — play a built-in demo riff (or your own audio file, or your guitar via audio interface) through the current IR in real time; the IR hot-swaps while you turn knobs
- **Verification** — band table and waveform for every generated IR, multi-IR comparison
- **Format support** — anything ffmpeg decodes: mp3, wav, flac, ogg/opus, m4a/aac, aiff, wma, ape, wv …
- **Cross-platform** — Linux and Windows (single binary, cross-compiles with `GOOS=windows`)

## Requirements

- **Go 1.21+** (to build)
- **ffmpeg** in `PATH` (or pass `--ffmpeg /path/to/ffmpeg`) — used for all audio decode/encode
- A browser (Firefox / Chrome / Chromium / Yandex / Edge are auto-detected and opened)

## Build

```bash
git clone https://github.com/tr3decim/song2ir.git
cd song2ir
go vet ./...
go build -o song2ir .
```

Windows cross-compile from Linux/macOS:

```bash
GOOS=windows GOARCH=amd64 go build -o song2ir.exe .
```

## Run

```bash
./song2ir
```

The server binds to `127.0.0.1:8080` (localhost only) and opens your default browser automatically. Firefox is tried first, then Chrome/Chromium, then Yandex Browser, then the system default.

```bash
./song2ir --port 8080 --data ~/song2ir-data --no-browser --open <project> --ffmpeg /path/to/ffmpeg
./song2ir selftest                        # offline validation suite
./song2ir compare a.wav b.wav ...         # band-comparison table for IR files
```

| Flag | Default | Meaning |
|---|---|---|
| `--port` | `8080` | HTTP port (localhost only) |
| `--data` | `~/song2ir-data` | Data directory (projects, presets, IR history) |
| `--no-browser` | off | Don't auto-open a browser |
| `--open` | — | Open an existing project by id/prefix/substring |
| `--ffmpeg` | `ffmpeg` | Path to the ffmpeg binary |

## Web UI

1. **Source** — type a local file path or drag & drop a file, then **Analyze**. Progress shows windows processed; the measured spectrum is drawn.
2. **Tone panel** — sliders and numeric fields for the full stack; the shaped curve overlays the original live. Presets load whole stacks; save your own.
3. **Synthesize** — generates the IR WAV (saved to project history, downloadable).
4. **Preview** — hear the IR:
   - **Demo riff (built-in)** — an embedded recording of a real guitar (the clean take), loopable, in three tone variants all derived from it: clean (copied verbatim), overdrive (clean take through an overdrive-pedal chain: 150 Hz HPF, 20x pre-gain into tanh, 800 Hz +3.5 dB mid hump, 6.5 kHz LPF), distorted (clean take through a pedal chain: 90 Hz HPF, 900 Hz +5 dB mid boost, 25x pre-gain into a hard clamp at 0.35, 3.2 kHz +3.5 dB presence shelf, 1.5 tanh corner rounding, 7.5 kHz 2-pole LPF); no synthesized strings, and the distortion take is no longer used as a source
   - **Custom file** — loop any audio file through the IR
   - **Live input** — plug your guitar into an audio interface and play through the IR (Web Audio, ~10–30 ms latency); live input requests the raw microphone with browser DSP disabled (echo cancellation, noise suppression, auto gain) and creates the AudioContext with latencyHint 'interactive'
   - The IR **hot-swaps** on every parameter change — audible immediately.
   - **Feedback guard**: live monitor is OFF until you explicitly enable it; output device is selectable; `Esc` kills the monitor.

### Built-in presets

| Preset | Character |
|---|---|
| `Flat` | Measured voicing, no shaping |
| `Smooth` | Slightly dark, softened top |
| `Scooped` | Modern metal: dipped low-mids, forward presence |
| `Forward` | Mid push, in-your-face rhythm |
| `Dark` | Rolled-off top, vintage vibe |

## Tone stack parameters

| Stage | Parameters | Defaults |
|---|---|---|
| HPF | frequency, slope (12/24 dB/oct) | 70 Hz, 12 |
| Low shelf | frequency, gain | 160 Hz, 0 dB |
| Parametric bells ×4 | frequency, gain, Q | 630/2500/4000/8000 Hz, 0 dB, Q 1.0 |
| Tilt | dB/octave, start frequency | 0, 500 Hz |
| High shelf | frequency, gain | 8000 Hz, 0 dB |
| LPF | frequency, slope (12/24 dB/oct) | 10500 Hz, 24 |
| Guard | threshold, low/high edge, knee | −30 dB, 300–4500 Hz, 3 dB |
| Output | IR length, fade, peak level | 500 ms, 50 ms, −1.0 dBFS |

## Supported input formats

Everything ffmpeg decodes: `.mp3` `.wav` (any bit depth) `.flac` `.ogg` `.opus` `.m4a/.aac` `.aiff` `.wma` `.ape` `.wv` …

Notes:
- Mono or near-mono sources automatically fall back from the `side` channel to `mid` (the analyze response includes a note).
- Sources longer than 30 minutes are rejected; uploads are capped at 512 MB.
- Multichannel files use the first two channels.

## Data directory

```text
~/song2ir-data/
  demo-clean.wav           embedded clean guitar take (written to data dir on first run, rewritten when outdated)
  demo-overdrive.wav       clean take through an overdrive-pedal chain (150 Hz HPF, 20x pre-gain tanh, 800 Hz mid hump, 6.5 kHz LPF, derived at runtime)
  demo-dist.wav            clean take through the pedal chain (hard clip ±0.35 at 25x pre-gain, mid/presence EQ, derived at runtime)
  demo-riff.ver            built-in riff version marker
  demo-custom.wav          user-provided preview source
  presets.json             user presets
  presets.builtin.json     built-in presets (regenerated if missing/invalid)
  projects/<id>/spectrum.json
  projects/<id>/*.wav      IR history
```

A corrupt `presets.json` is renamed to `presets.json.corrupt` and replaced with an empty user list — the app never bricks on bad state.

## API

All POST endpoints reject non-localhost `Origin` headers with `403`. The server binds to `127.0.0.1` only — do not expose it to a network; there is no authentication.

```text
POST /api/upload          multipart file, max 512 MB -> {project, path, name, size}
POST /api/analyze         {path, channel, project, force, async}
GET  /api/analyze/status  ?job=<id>
GET  /api/spectrum        ?project=<id>
POST /api/shape           {project, params} -> {freqs, db}
POST /api/synth           {project, params, name, live, lengthMs, fadeMs}
GET  /api/wav/:file       ?project=<id>&download=1
GET  /api/history         ?project=<id>
GET  /api/presets         -> {builtin, user}
POST /api/presets         {name, params}
GET  /api/compare         ?project=<id>&files=a.wav,b.wav
GET  /api/state           active project, spectrum, history, presets, demo info
GET  /api/demo-riff       rewrite all tone variants from embedded assets if missing or outdated
POST /api/demo-riff       force rewrite all tone variants from embedded assets
POST /api/demo-file       multipart custom preview source, max 512 MB
GET  /api/audio/:file     demo-clean.wav, demo-overdrive.wav, demo-dist.wav or demo-custom.wav
```

## Band semantics

The 26 analysis bands are log-spaced from 40 Hz to 16 kHz. Band values are a **per-bin transfer estimate**: mean power per FFT bin within each log band. They are not 1/3-octave band-energy integrals. API responses include `bandSemantics` describing this; the UI labels the verification table accordingly.

## DSP notes

- Audio is decoded/resampled to 48 kHz stereo via ffmpeg `aresample=48000:resampler=soxr:precision=28`.
- `fadeMs: 0` is honored explicitly (no fade). Omitted `lengthMs`/`fadeMs` default to 500/50. Synth responses report effective `lengthMs`, `fadeMs`, `lengthSamples`, `fadeSamples`.
- `peakSample` is the peak index within the truncated/faded output IR.
- The soft floor guard has intentional hard frequency edges at `guardLow` and `guardHigh`; the guard applies only inside that range.
- The preview uses `ConvolverNode.normalize = false` with a single scalar gain of `targetRms / (srcRms * irRms)` (`targetRms = 0.224`, approx. -13 dBFS reference output RMS; live input uses nominal `srcRms = 0.1`), recomputed on IR swap and preview source change, so the exported IR's actual relative response is what you hear. Output volume is adjustable and a safety limiter sits before the output.
- A 44.1 kHz (or other non-48 kHz) WAV passed to `compare` or `/api/compare` is resampled through ffmpeg/soxr; the CLI `compare --ffmpeg` and server `--ffmpeg` paths are honored.

## Project layout

```text
main.go            CLI, flags, selftest, compare
fft.go             radix-2 FFT/IFFT (precomputed twiddles)
bands.go           log-frequency band helpers
analyze.go         decode, channel extraction, window selection, spectrum
tone.go            tone stack and presets
synth.go           real-cepstrum minimum-phase IR synthesis
wav.go             ffmpeg decode/encode, WAV parser, pure-Go 24-bit writer
demo.go            built-in demo riff asset copy + versioning
assets.go          embedded clean guitar take asset
project.go         project storage, presets, history
server.go          app state, jobs, routing
handlers.go        REST handlers
browser_unix.go    Linux/Unix browser launch
browser_windows.go Windows browser launch
browser_other.go   other platforms fallback
ui/                embedded web UI (index.html, app.js, style.css)
```

## Security notes

- The server binds to `127.0.0.1` only and has **no authentication** — do not port-forward or proxy it to a network.
- POST endpoints additionally reject cross-origin requests.
- Uploads are capped at 512 MB and 30 minutes of decoded audio.

## License

MIT — see [LICENSE](LICENSE).
