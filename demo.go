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
	demoVersion     = 4
	demoVersionFile = "demo-riff.ver"
	customName      = "demo-custom.wav"
)

const (
	demoDistStage1Drive = 8.0
	demoDistStage2Drive = 4.0
	demoDistHPFHz       = 75.0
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

func sawPair(freq float64, t float64, cents float64) float64 {
	up := freq * math.Pow(2, cents/1200)
	dn := freq * math.Pow(2, -cents/1200)
	pu := t*up - math.Floor(t*up)
	pd := t*dn - math.Floor(t*dn)
	return (2*pu - 1 + 2*pd - 1) * 0.5
}

type demoSlot struct {
	open   bool
	accent bool
	root   float64
	tau    float64
}

func demoTimeline() [demoSlots]demoSlot {
	e1 := 41.2034
	e2 := 82.4069
	a2 := 110.0
	d3 := 146.8324
	g3 := 195.9977
	b3 := 246.9417
	chug := func(accent bool, tau float64) demoSlot {
		return demoSlot{root: e1, accent: accent, tau: tau}
	}
	open := func(root, tau float64) demoSlot {
		return demoSlot{open: true, root: root, tau: tau}
	}
	return [demoSlots]demoSlot{
		open(e2, 0.60),
		chug(false, 0.070),
		chug(false, 0.070),
		chug(false, 0.070),
		open(a2, 0.55),
		chug(false, 0.070),
		chug(false, 0.070),
		chug(true, 0.165),
		open(g3, 0.50),
		chug(false, 0.070),
		chug(false, 0.070),
		open(d3, 0.55),
		chug(true, 0.165),
		chug(false, 0.070),
		open(b3, 0.45),
		chug(true, 0.165),
	}
}

func buildDemoRaw() []float64 {
	total := int(math.Round(demoBeats * 60 / demoBPM * sampleRate))
	slotSamples := total / demoSlots
	raw := make([]float64, total)
	attack := int(0.003 * sampleRate)
	gap := int(0.010 * sampleRate)
	release := int(0.050 * sampleRate)
	timeline := demoTimeline()
	for slot := 0; slot < demoSlots; slot++ {
		ev := timeline[slot]
		start := slot * slotSamples
		if start >= total {
			break
		}
		parts := []struct {
			f float64
			w float64
		}{
			{ev.root, 1.0},
			{ev.root * 1.498307, 0.55},
			{ev.root * 2, 0.32},
		}
		if ev.open {
			dur := total - start
			for i := 0; i < dur; i++ {
				t := float64(i) / sampleRate
				env := math.Exp(-t / ev.tau)
				if i < attack {
					env *= float64(i) / float64(attack)
				}
				if dur-i < release {
					env *= float64(dur-i) / float64(release)
				}
				v := 0.0
				for _, p := range parts {
					v += p.w * sawPair(p.f, t, 9)
				}
				raw[start+i] += v * env * 0.9
			}
			continue
		}
		dur := slotSamples - gap
		if start+dur > total {
			dur = total - start
		}
		if ev.accent {
			parts[1].w = 0.62
			parts[2].w = 0.5
		} else {
			parts[1].w = 0.32
			parts[2].w = 0.22
		}
		for i := 0; i < dur; i++ {
			t := float64(i) / sampleRate
			env := math.Exp(-t / ev.tau)
			if i < attack {
				env *= float64(i) / float64(attack)
			}
			if dur-i < 240 {
				env *= float64(dur-i) / 240
			}
			v := 0.0
			for _, p := range parts {
				v += p.w * sawPair(p.f, t, 6)
			}
			raw[start+i] += v * env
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
