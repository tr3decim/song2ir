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
	demoVersion       = 18
	demoVersionFile   = "demo-riff.ver"
	customName        = "demo-custom.wav"
	demoCleanAsset    = "assets/demo-clean.wav"
	demoDistTakeAsset = "assets/demo-dist-take.wav"
)

var (
	odExtraPreGain    = 1.5
	distHPFHz         = 90.0
	distExciterLowHz  = 150.0
	distExciterHighHz = 500.0
	distExciterLPHz   = 1200.0
	distExciterMix    = 0.5
	distExciterDrive  = 4.0
	distPreGain       = 25.0
	distClipCeil      = 0.35
	distMidGainDB     = 5.0
	distMidHz         = 900.0
	distMidQ          = 1.0
	distRoundStage    = 1.5
	distPresenceDB    = 3.5
	distPresenceHz    = 3200.0
	distLPFHz         = 7500.0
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
	data, err := demoAssetFS.ReadFile(demoDistTakeAsset)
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

func deriveDrive(src []float64, preGain float64) []float64 {
	out := make([]float64, len(src))
	for i, x := range src {
		out[i] = math.Tanh(preGain * x)
	}
	applyEdgeFades(out)
	normalizePeak(out, 0.7)
	return out
}

type biquad struct {
	b0, b1, b2 float64
	a1, a2     float64
	z1, z2     float64
}

func newBiquad(b0, b1, b2, a0, a1, a2 float64) *biquad {
	return &biquad{b0: b0 / a0, b1: b1 / a0, b2: b2 / a0, a1: a1 / a0, a2: a2 / a0}
}

func (f *biquad) process(x float64) float64 {
	y := f.b0*x + f.z1
	f.z1 = f.b1*x - f.a1*y + f.z2
	f.z2 = f.b2*x - f.a2*y
	return y
}

func runBiquad(buf []float64, f *biquad) {
	for i, x := range buf {
		buf[i] = f.process(x)
	}
}

func newHighpassBiquad(f0, q float64) *biquad {
	w0 := 2 * math.Pi * f0 / float64(sampleRate)
	cosw := math.Cos(w0)
	sinw := math.Sin(w0)
	alpha := sinw / (2 * q)
	b0 := (1 + cosw) / 2
	b1 := -(1 + cosw)
	b2 := (1 + cosw) / 2
	a0 := 1 + alpha
	a1 := -2 * cosw
	a2 := 1 - alpha
	return newBiquad(b0, b1, b2, a0, a1, a2)
}

func newPeakingBiquad(f0, q, gainDB float64) *biquad {
	w0 := 2 * math.Pi * f0 / float64(sampleRate)
	cosw := math.Cos(w0)
	sinw := math.Sin(w0)
	alpha := sinw / (2 * q)
	A := math.Pow(10, gainDB/40)
	b0 := 1 + alpha*A
	b1 := -2 * cosw
	b2 := 1 - alpha*A
	a0 := 1 + alpha/A
	a1 := -2 * cosw
	a2 := 1 - alpha/A
	return newBiquad(b0, b1, b2, a0, a1, a2)
}

func newHighShelfBiquad(f0, gainDB float64) *biquad {
	w0 := 2 * math.Pi * f0 / float64(sampleRate)
	cosw := math.Cos(w0)
	sinw := math.Sin(w0)
	A := math.Pow(10, gainDB/40)
	alpha := sinw / 2 * math.Sqrt2
	sqA := math.Sqrt(A)
	b0 := A * ((A + 1) + (A-1)*cosw + 2*sqA*alpha)
	b1 := -2 * A * ((A - 1) + (A+1)*cosw)
	b2 := A * ((A + 1) + (A-1)*cosw - 2*sqA*alpha)
	a0 := (A + 1) - (A-1)*cosw + 2*sqA*alpha
	a1 := 2 * ((A - 1) - (A+1)*cosw)
	a2 := (A + 1) - (A-1)*cosw - 2*sqA*alpha
	return newBiquad(b0, b1, b2, a0, a1, a2)
}

func newLowpassBiquad(f0, q float64) *biquad {
	w0 := 2 * math.Pi * f0 / float64(sampleRate)
	cosw := math.Cos(w0)
	sinw := math.Sin(w0)
	alpha := sinw / (2 * q)
	b0 := (1 - cosw) / 2
	b1 := 1 - cosw
	b2 := (1 - cosw) / 2
	a0 := 1 + alpha
	a1 := -2 * cosw
	a2 := 1 - alpha
	return newBiquad(b0, b1, b2, a0, a1, a2)
}

func buildDistExciter(src []float64) []float64 {
	band := append([]float64(nil), src...)
	runBiquad(band, newHighpassBiquad(distExciterLowHz, 0.7071067811865476))
	runBiquad(band, newLowpassBiquad(distExciterHighHz, 0.7071067811865476))
	for i := range band {
		band[i] = math.Abs(band[i])
	}
	runBiquad(band, newLowpassBiquad(distExciterLPHz, 0.7071067811865476))
	mean := 0.0
	for _, v := range band {
		mean += v
	}
	if len(band) > 0 {
		mean /= float64(len(band))
	}
	for i := range band {
		band[i] -= mean
	}
	return band
}

func rmsSlice(x []float64) float64 {
	if len(x) == 0 {
		return 0
	}
	s := 0.0
	for _, v := range x {
		s += v * v
	}
	return math.Sqrt(s / float64(len(x)))
}

func deriveDistortion(src []float64) []float64 {
	x := append([]float64(nil), src...)
	runBiquad(x, newHighpassBiquad(distHPFHz, 0.7071067811865476))
	exc := buildDistExciter(x)
	if xr, er := rmsSlice(x), rmsSlice(exc); er > 0 {
		sc := xr / er * distExciterDrive
		for i := range exc {
			exc[i] *= sc
		}
	}
	for i := range x {
		x[i] += distExciterMix * exc[i]
	}
	runBiquad(x, newPeakingBiquad(distMidHz, distMidQ, distMidGainDB))
	for i := range x {
		v := x[i] * distPreGain
		if v > distClipCeil {
			v = distClipCeil
		}
		if v < -distClipCeil {
			v = -distClipCeil
		}
		x[i] = v
	}
	peak := 0.0
	for _, v := range x {
		if math.Abs(v) > peak {
			peak = math.Abs(v)
		}
	}
	if peak > 0 {
		g := 1.0 / peak
		for i := range x {
			x[i] *= g
		}
	}
	runBiquad(x, newHighShelfBiquad(distPresenceHz, distPresenceDB))
	for i := range x {
		x[i] = math.Tanh(distRoundStage * x[i])
	}
	runBiquad(x, newLowpassBiquad(distLPFHz, 0.7071067811865476))
	applyEdgeFades(x)
	normalizePeak(x, 0.7)
	return x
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
	distTakeData, err := demoAssetFS.ReadFile(demoDistTakeAsset)
	if err != nil {
		return nil, false, err
	}
	if len(cleanData) <= 44 || len(distTakeData) <= 44 {
		return nil, false, errors.New("demo asset invalid")
	}
	distSamples, rate, err := parseWAVMono(distTakeData)
	if err != nil {
		return nil, false, err
	}
	if rate != sampleRate || len(distSamples) == 0 {
		return nil, false, errors.New("demo asset invalid")
	}
	odSamples := deriveDrive(distSamples, odExtraPreGain)
	distSamples = deriveDistortion(distSamples)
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
