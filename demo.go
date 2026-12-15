package main

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

const (
	demoBPM         = 90.0
	demoBeats       = 8
	demoSlots       = 16
	demoVersion     = 5
	demoVersionFile = "demo-riff.ver"
	customName      = "demo-custom.wav"
)

const (
	demoDistStage1Drive = 8.0
	demoDistStage2Drive = 4.0
	demoDistHPFHz       = 75.0
)

const (
	ksOpenDamping   = 0.9975
	ksChugDamping   = 0.915
	ksAccentDamping = 0.940
	ksOpenBurstLP   = 0.55
	ksChugBurstLP   = 0.22
	ksAccentBurstLP = 0.28
	ksDetuneCents   = 3.0
)

type demoVariant struct {
	name  string
	file  string
	mode  string
	drive float64
}

var demoVariants = []demoVariant{
	{name: "clean", file: "demo-clean.wav", mode: "none"},
	{name: "overdrive", file: "demo-overdrive.wav", mode: "single", drive: 3.0},
	{name: "dist", file: "demo-dist.wav", mode: "cascade", drive: demoDistStage1Drive},
}

var demoMu sync.Mutex

type demoSlot struct {
	open   bool
	accent bool
	root   float64
}

func demoTimeline() [demoSlots]demoSlot {
	e1 := 41.2034
	e2 := 82.4069
	a2 := 110.0
	d3 := 146.8324
	g3 := 195.9977
	b3 := 246.9417
	chug := func(accent bool) demoSlot {
		return demoSlot{root: e1, accent: accent}
	}
	open := func(root float64) demoSlot {
		return demoSlot{open: true, root: root}
	}
	return [demoSlots]demoSlot{
		open(e2),
		chug(false),
		chug(false),
		chug(false),
		open(a2),
		chug(false),
		chug(false),
		chug(true),
		open(g3),
		chug(false),
		chug(false),
		open(d3),
		chug(true),
		chug(false),
		open(b3),
		chug(true),
	}
}

type ksNoise struct {
	s uint64
}

func newKSNoise(seed uint64) *ksNoise {
	if seed == 0 {
		seed = 0x9e3779b97f4a7c15
	}
	return &ksNoise{s: seed}
}

func (n *ksNoise) next() float64 {
	x := n.s
	x ^= x << 13
	x ^= x >> 7
	x ^= x << 17
	n.s = x
	return float64(x>>11)/float64(uint64(1)<<53)*2 - 1
}

func ksAdd(dst []float64, start, dur int, freq, damping, burstLP, amp float64, seed uint64, release int) {
	period := float64(sampleRate)/freq - 0.5
	if period < 2 {
		period = 2
	}
	ni := int(math.Floor(period))
	frac := period - float64(ni)
	size := ni + 2
	ring := make([]float64, size)
	burst := int(0.004 * float64(sampleRate))
	if burst > ni {
		burst = ni
	}
	if burst < 1 {
		burst = 1
	}
	nz := newKSNoise(seed)
	lp := 0.0
	decayScale := 0.35 * float64(burst)
	for i := 0; i < burst; i++ {
		env := math.Exp(-float64(i) / decayScale)
		lp += burstLP * (nz.next() - lp)
		ring[i%size] = lp * env
	}
	prevX := 0.0
	for n := 0; n < dur; n++ {
		var y float64
		if n < ni {
			y = ring[n%size]
		} else {
			i0 := n - ni
			v0 := ring[i0%size]
			v1 := ring[(i0-1+size)%size]
			x := (1-frac)*v0 + frac*v1
			y = damping * 0.5 * (x + prevX)
			prevX = x
			ring[n%size] = y
		}
		if math.IsNaN(y) || math.IsInf(y, 0) || y > 4 || y < -4 {
			y = 0
		}
		v := y * amp
		if release > 0 && dur-n < release {
			v *= float64(dur-n) / float64(release)
		}
		dst[start+n] += v
	}
}

func buildDemoRaw() []float64 {
	total := int(math.Round(demoBeats * 60 / demoBPM * sampleRate))
	slotSamples := total / demoSlots
	raw := make([]float64, total)
	gap := int(0.010 * sampleRate)
	release := int(0.050 * sampleRate)
	timeline := demoTimeline()
	for slot := 0; slot < demoSlots; slot++ {
		ev := timeline[slot]
		start := slot * slotSamples
		if start >= total {
			break
		}
		fifth := ev.root * 1.498307
		octave := ev.root * 2
		if ev.open {
			dur := total - start
			parts := []struct {
				f float64
				w float64
			}{
				{ev.root, 1.0},
				{fifth, 0.6},
				{octave, 0.4},
			}
			for pi, p := range parts {
				for di, cents := range []float64{ksDetuneCents, -ksDetuneCents} {
					f := p.f * math.Pow(2, cents/1200)
					seed := uint64(slot+1)*1000003 + uint64(pi)*7919 + uint64(di)*104729 + 0x9e3779b97f4a7c15
					ksAdd(raw, start, dur, f, ksOpenDamping, ksOpenBurstLP, p.w*0.5, seed, release)
				}
			}
			continue
		}
		dur := slotSamples - gap
		if start+dur > total {
			dur = total - start
		}
		wf := 0.32
		wo := 0.22
		damping := ksChugDamping
		burstLP := ksChugBurstLP
		if ev.accent {
			wf = 0.62
			wo = 0.5
			damping = ksAccentDamping
			burstLP = ksAccentBurstLP
		}
		parts := []struct {
			f float64
			w float64
		}{
			{ev.root, 1.0},
			{fifth, wf},
			{octave, wo},
		}
		for pi, p := range parts {
			seed := uint64(slot+1)*1000003 + uint64(pi)*7919 + 0x9e3779b97f4a7c15
			ksAdd(raw, start, dur, p.f, damping, burstLP, p.w, seed, 240)
		}
	}
	return raw
}

func demoPreDriveHPF(src []float64, fc float64) []float64 {
	out := make([]float64, len(src))
	if len(src) == 0 {
		return out
	}
	dt := 1.0 / float64(sampleRate)
	rc := 1.0 / (2 * math.Pi * fc)
	alpha := rc / (rc + dt)
	prevX := src[0]
	prevY := 0.0
	for i, x := range src {
		y := alpha * (prevY + x - prevX)
		out[i] = y
		prevX = x
		prevY = y
	}
	return out
}

func driveDemoRiff(src []float64, v demoVariant) []float64 {
	total := len(src)
	raw := append([]float64(nil), src...)
	if v.mode == "cascade" {
		raw = demoPreDriveHPF(raw, demoDistHPFHz)
	}
	peakRaw := 0.0
	for _, x := range raw {
		if math.Abs(x) > peakRaw {
			peakRaw = math.Abs(x)
		}
	}
	if peakRaw <= 0 {
		return raw
	}
	switch v.mode {
	case "single":
		norm := math.Tanh(v.drive)
		for i, x := range raw {
			raw[i] = math.Tanh(v.drive*x/peakRaw*0.9) / norm
		}
	case "cascade":
		norm1 := math.Tanh(v.drive)
		norm2 := math.Tanh(demoDistStage2Drive)
		for i, x := range raw {
			y := math.Tanh(v.drive*x/peakRaw*0.9) / norm1
			raw[i] = math.Tanh(demoDistStage2Drive*y) / norm2
		}
	}
	peak := 0.0
	for _, x := range raw {
		if math.Abs(x) > peak {
			peak = math.Abs(x)
		}
	}
	if peak > 0 {
		g := 0.7 / peak
		for i := range raw {
			raw[i] *= g
		}
	}
	for i := 0; i < 32 && i < total; i++ {
		w := float64(i) / 32
		raw[i] *= w
		raw[total-1-i] *= w
	}
	if total > 0 {
		raw[0] = 0
		raw[total-1] = 0
	}
	return raw
}

func generateDemoRiff(v demoVariant) []float64 {
	return driveDemoRiff(buildDemoRaw(), v)
}

func demoVariantByName(name string) (demoVariant, bool) {
	for _, v := range demoVariants {
		if v.name == name {
			return v, true
		}
	}
	return demoVariant{}, false
}

func demoVariantByFile(file string) (demoVariant, bool) {
	for _, v := range demoVariants {
		if v.file == file {
			return v, true
		}
	}
	return demoVariant{}, false
}

func demoVariantFile(name string) string {
	if v, ok := demoVariantByName(name); ok {
		return v.file
	}
	return demoVariants[len(demoVariants)-1].file
}

func demoVersionPath(dataDir string) string {
	return filepath.Join(dataDir, demoVersionFile)
}

func demoCustomPath(dataDir string) string {
	return filepath.Join(dataDir, customName)
}

func demoVersionCurrent(dataDir string) bool {
	b, err := os.ReadFile(demoVersionPath(dataDir))
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(b)) == strconv.Itoa(demoVersion)
}

func ensureDemoRiffs(dataDir string, force bool) ([]string, bool, error) {
	demoMu.Lock()
	defer demoMu.Unlock()
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return nil, false, err
	}
	paths := make([]string, len(demoVariants))
	for i, v := range demoVariants {
		paths[i] = filepath.Join(dataDir, v.file)
	}
	need := force
	if !need {
		if !demoVersionCurrent(dataDir) {
			need = true
		} else {
			for _, p := range paths {
				if st, err := os.Stat(p); err != nil || st.Size() <= 44 {
					need = true
					break
				}
			}
		}
	}
	if !need {
		return paths, false, nil
	}
	for i, v := range demoVariants {
		samples := generateDemoRiff(v)
		if len(samples) < sampleRate*4 || len(samples) > sampleRate*8 {
			return nil, false, errors.New("demo riff length out of range")
		}
		if err := writeWAV24(samples, paths[i]); err != nil {
			return nil, false, err
		}
	}
	if err := os.WriteFile(demoVersionPath(dataDir), []byte(strconv.Itoa(demoVersion)+"\n"), 0644); err != nil {
		return nil, false, err
	}
	return paths, true, nil
}

func demoDuration(samples int) float64 {
	return float64(samples) / float64(sampleRate)
}
