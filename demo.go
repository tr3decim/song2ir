package main

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"sync"
)

const (
	demoBPM      = 90.0
	demoBeats    = 8
	demoSlots    = 16
	demoFileName = "demo-riff.wav"
	customName   = "demo-custom.wav"
)

var demoMu sync.Mutex

func sawPair(freq float64, t float64, cents float64) float64 {
	up := freq * math.Pow(2, cents/1200)
	dn := freq * math.Pow(2, -cents/1200)
	pu := t*up - math.Floor(t*up)
	pd := t*dn - math.Floor(t*dn)
	return (2*pu - 1 + 2*pd - 1) * 0.5
}

func generateDemoRiff() []float64 {
	total := int(math.Round(demoBeats * 60 / demoBPM * sampleRate))
	slotSamples := total / demoSlots
	e1 := 41.2034
	e2 := 82.4069
	roots := [demoSlots]float64{e1, e1, e1, e1, e2, e1, e1, e1, e1, e1, e1, e1, e2, e1, e1, e1}
	raw := make([]float64, total)
	attack := int(0.003 * sampleRate)
	gap := int(0.010 * sampleRate)
	for slot := 0; slot < demoSlots; slot++ {
		accent := slot%4 == 0
		root := roots[slot]
		start := slot * slotSamples
		dur := slotSamples - gap
		if start+dur > total {
			dur = total - start
		}
		parts := []struct {
			f float64
			w float64
		}{
			{root, 1.0},
			{root * 1.498307, 0.62},
			{root * 2, 0.5},
		}
		if !accent {
			parts[1].w = 0.32
			parts[2].w = 0.22
		}
		tau := 0.070
		if accent {
			tau = 0.165
		}
		for i := 0; i < dur; i++ {
			t := float64(i) / sampleRate
			env := math.Exp(-t / tau)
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
	peakRaw := 0.0
	for _, v := range raw {
		if math.Abs(v) > peakRaw {
			peakRaw = math.Abs(v)
		}
	}
	if peakRaw <= 0 {
		return raw
	}
	drive := 7.0
	norm := math.Tanh(drive)
	for i, v := range raw {
		x := v / peakRaw * 0.9
		raw[i] = math.Tanh(drive*x) / norm
	}
	peak := 0.0
	for _, v := range raw {
		if math.Abs(v) > peak {
			peak = math.Abs(v)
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

func demoRiffPath(dataDir string) string {
	return filepath.Join(dataDir, demoFileName)
}

func demoCustomPath(dataDir string) string {
	return filepath.Join(dataDir, customName)
}

func ensureDemoRiff(dataDir string, force bool) (string, bool, error) {
	demoMu.Lock()
	defer demoMu.Unlock()
	if err := os.MkdirAll(dataDir, 0755); err != nil {
		return "", false, err
	}
	path := demoRiffPath(dataDir)
	if !force {
		if st, err := os.Stat(path); err == nil && st.Size() > 44 {
			return path, false, nil
		}
	}
	samples := generateDemoRiff()
	if len(samples) < sampleRate*4 || len(samples) > sampleRate*8 {
		return "", false, errors.New("demo riff length out of range")
	}
	if err := writeWAV24(samples, path); err != nil {
		return "", false, err
	}
	return path, true, nil
}

func demoDuration(samples int) float64 {
	return float64(samples) / float64(sampleRate)
}
