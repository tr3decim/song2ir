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
	demoVersion     = 12
	demoVersionFile = "demo-riff.ver"
	customName      = "demo-custom.wav"
	demoCleanAsset  = "assets/demo-clean.wav"
)

var (
	odPreGain   = 4.5
	distPreGain = 6.0
	distStage2  = 3.0
	distHPFHz   = 80.0
)

type demoVariant struct {
	name string
	file string
}

var demoVariants = []demoVariant{
	{name: "clean", file: "demo-clean.wav"},
	{name: "overdrive", file: "demo-overdrive.wav"},
	{name: "dist", file: "demo-dist.wav"},
}

var demoMu sync.Mutex

var (
	demoAssetSamples  int
	demoAssetDuration float64
)

func init() {
	data, err := demoAssetFS.ReadFile(demoCleanAsset)
	if err != nil {
		return
	}
	samples, _, err := parseWAVMono(data)
	if err != nil {
		return
	}
	demoAssetSamples = len(samples)
	demoAssetDuration = demoDuration(len(samples))
}

func applyEdgeFades(raw []float64) {
	total := len(raw)
	if total == 0 {
		return
	}
	fade := int(0.008 * float64(sampleRate))
	if fade > total/2 {
		fade = total / 2
	}
	for i := 0; i < fade; i++ {
		w := float64(i) / float64(fade)
		raw[i] *= w
		raw[total-1-i] *= w
	}
	raw[0] = 0
	raw[total-1] = 0
}

func normalizePeak(raw []float64, target float64) {
	peak := 0.0
	for _, v := range raw {
		if math.Abs(v) > peak {
			peak = math.Abs(v)
		}
	}
	if peak <= 0 {
		return
	}
	g := target / peak
	for i := range raw {
		raw[i] *= g
	}
}

func highpassOnePole(src []float64, fc float64) []float64 {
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

func deriveOverdrive(src []float64) []float64 {
	out := make([]float64, len(src))
	for i, x := range src {
		out[i] = math.Tanh(odPreGain * x)
	}
	applyEdgeFades(out)
	normalizePeak(out, 0.7)
	return out
}

func deriveDistortion(src []float64) []float64 {
	hp := highpassOnePole(src, distHPFHz)
	out := make([]float64, len(hp))
	norm2 := math.Tanh(distStage2)
	for i, x := range hp {
		y := math.Tanh(distPreGain * x)
		out[i] = math.Tanh(distStage2*y) / norm2
	}
	applyEdgeFades(out)
	normalizePeak(out, 0.7)
	return out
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
	cleanData, err := demoAssetFS.ReadFile(demoCleanAsset)
	if err != nil {
		return nil, false, err
	}
	if len(cleanData) <= 44 {
		return nil, false, errors.New("demo asset invalid")
	}
	cleanSamples, rate, err := parseWAVMono(cleanData)
	if err != nil {
		return nil, false, err
	}
	if rate != sampleRate || len(cleanSamples) == 0 {
		return nil, false, errors.New("demo asset invalid")
	}
	odSamples := deriveOverdrive(cleanSamples)
	distSamples := deriveDistortion(cleanSamples)
	for i, v := range demoVariants {
		switch v.name {
		case "clean":
			if err := os.WriteFile(paths[i], cleanData, 0644); err != nil {
				return nil, false, err
			}
		case "overdrive":
			if err := writeWAV24(odSamples, paths[i]); err != nil {
				return nil, false, err
			}
		case "dist":
			if err := writeWAV24(distSamples, paths[i]); err != nil {
				return nil, false, err
			}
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
