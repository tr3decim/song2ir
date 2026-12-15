# song2ir

Converts a song recording into a guitar-cabinet impulse response (IR), with a browser UI, live tone shaping, live guitar preview, and a built-in demo riff.

Zero external Go dependencies: Go stdlib plus `ffmpeg` via `os/exec`.

## Build

```bash
go vet ./...
go build -o song2ir .
GOOS=windows GOARCH=amd64 go build -o song2ir.exe .
```

## Run

```bash
./song2ir
./song2ir --port 8080 --data ~/song2ir-data --no-browser --open <project> --ffmpeg ffmpeg
./song2ir selftest
./song2ir compare [--ffmpeg path] a.wav b.wav ...
```

## Data directory

```text
~/song2ir-data/
  demo-riff.wav
  demo-custom.wav
  presets.json
  presets.builtin.json
  projects/<id>/spectrum.json
  projects/<id>/*.wav
```

Corrupt `presets.json` is renamed to `presets.json.corrupt` and replaced by an empty user list. Missing, invalid, or empty `presets.builtin.json` is regenerated from built-in defaults.

## API

All POST endpoints reject non-localhost `Origin` headers with `403`.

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
GET  /api/demo-riff       regenerate if missing
POST /api/demo-riff       force regenerate
POST /api/demo-file       multipart custom preview source, max 512 MB, decoded via ffmpeg to 48 kHz mono
GET  /api/audio/:file     demo-riff.wav or demo-custom.wav
```

## Band semantics

The 26 analysis bands are log-spaced from 40 Hz to 16 kHz. Band values are a **per-bin transfer estimate**: mean power per FFT bin within each log band. They are not 1/3-octave band energy integrals. API responses include `bandSemantics` describing this. The UI labels the verification table accordingly.

## DSP notes

- Audio is decoded/resampled to 48 kHz stereo via ffmpeg `aresample=48000:resampler=soxr:precision=28`.
- Mono or near-mono sources automatically fall back from `side` to `mid`; the analyze response includes `note`, and `spectrum.channel` is the effective channel.
- Audio longer than 30 minutes is rejected.
- `fadeMs: 0` is honored explicitly (no fade). Omitted `lengthMs`/`fadeMs` default to 500/50. Synth responses report effective `lengthMs`, `fadeMs`, `lengthSamples`, and `fadeSamples`.
- `peakSample` is the peak index within the truncated/faded output IR.
- The soft floor guard has intentional hard frequency edges at `guardLow` and `guardHigh`; the guard applies only inside that range. This is documented in the UI.
- The preview uses `ConvolverNode.normalize = false` with a compensation gain of `1 / RMS(IR)` so the exported IR's actual relative response is used. Output volume is adjustable.
- A 44.1 kHz or other non-48 kHz WAV passed to `compare` or `/api/compare` is resampled through ffmpeg/soxr; the CLI `compare --ffmpeg` and server `--ffmpeg` paths are honored.
