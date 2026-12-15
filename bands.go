package main

import (
	"math"
	"sort"
)

const (
	sampleRate          = 48000
	analysisFFT         = 8192
	analysisHop         = 4096
	synthFFT            = 32768
	bandCount           = 26
	bandLowHz           = 40.0
	bandHighHz          = 16000.0
	targetWindows       = 306
	maxPerSection       = 14
	sectionCount        = 24
	loudestPool         = 1200
	defaultLengthMs     = 500
	defaultFadeMs       = 50
	peakTargetDB        = -1.0
	tableReferenceIndex = 0
	bandSemanticsNote   = "per-bin transfer estimate: mean power per FFT bin within each of 26 log-spaced bands, not 1/3-octave band energy"
)

var tableFreqs = []float64{125, 250, 500, 1000, 2000, 2500, 4000, 6300, 8000, 10000, 12500}
var tableNames = []string{"125", "250", "500", "1k", "2k", "2.5k", "4k", "6.3k", "8k", "10k", "12.5k"}

func bandEdges() []float64 {
	edges := make([]float64, bandCount+1)
	ratio := math.Pow(bandHighHz/bandLowHz, 1.0/float64(bandCount))
	for i := 0; i <= bandCount; i++ {
		edges[i] = bandLowHz * math.Pow(ratio, float64(i))
	}
	edges[0] = bandLowHz
	edges[bandCount] = bandHighHz
	return edges
}

func bandCenters(edges []float64) []float64 {
	c := make([]float64, bandCount)
	for i := 0; i < bandCount; i++ {
		c[i] = math.Sqrt(edges[i] * edges[i+1])
	}
	return c
}

func interpCurveDB(bands []float64, centers []float64, f float64) float64 {
	n := len(bands)
	if n == 0 {
		return 0
	}
	if f <= centers[0] {
		return bands[0]
	}
	if f >= centers[n-1] {
		return bands[n-1]
	}
	i := sort.SearchFloat64s(centers, f)
	if i <= 0 {
		return bands[0]
	}
	if i >= n {
		return bands[n-1]
	}
	lo := centers[i-1]
	hi := centers[i]
	t := (math.Log2(f) - math.Log2(lo)) / (math.Log2(hi) - math.Log2(lo))
	return bands[i-1] + t*(bands[i]-bands[i-1])
}

func interpCurveLog(bands []float64, centers []float64, f float64) float64 {
	return dbToLn(interpCurveDB(bands, centers, f))
}

func smoothBands(bands []float64) []float64 {
	cur := append([]float64(nil), bands...)
	n := len(cur)
	for pass := 0; pass < 2; pass++ {
		next := make([]float64, n)
		for i := 0; i < n; i++ {
			a := cur[i]
			b := cur[i]
			c := cur[i]
			if i > 0 {
				a = cur[i-1]
			}
			if i < n-1 {
				c = cur[i+1]
			}
			next[i] = 0.25*a + 0.5*b + 0.25*c
		}
		cur = next
	}
	return cur
}

func dbToLn(db float64) float64 {
	return db * math.Ln10 / 20
}

func lnToDB(v float64) float64 {
	return v * 20 / math.Ln10
}

func powerToDB(p float64) float64 {
	if p <= 1e-300 {
		return -300
	}
	return 10 * math.Log10(p)
}

func bandPowersFromMag(mag []float64, n int, edges []float64, rate int) []float64 {
	p := make([]float64, bandCount)
	counts := make([]int, bandCount)
	binHz := float64(rate) / float64(n)
	for k := 1; k < len(mag); k++ {
		f := float64(k) * binHz
		if f < bandLowHz || f >= bandHighHz {
			continue
		}
		for b := 0; b < bandCount; b++ {
			if f >= edges[b] && f < edges[b+1] {
				p[b] += mag[k] * mag[k]
				counts[b]++
				break
			}
		}
	}
	for b := 0; b < bandCount; b++ {
		if counts[b] > 0 {
			p[b] /= float64(counts[b])
		}
	}
	return p
}

func bandTableRel(bands []float64, centers []float64) []float64 {
	out := make([]float64, len(tableFreqs))
	ref := interpCurveDB(bands, centers, tableFreqs[tableReferenceIndex])
	for i, f := range tableFreqs {
		out[i] = interpCurveDB(bands, centers, f) - ref
	}
	return out
}

func nextPow2(n int) int {
	p := 1
	for p < n {
		p <<= 1
	}
	return p
}

func measureBands(samples []float64, rate int) ([]float64, []float64, float64, float64) {
	if rate <= 0 {
		rate = sampleRate
	}
	n := synthFFT
	if len(samples) > n {
		n = nextPow2(len(samples))
	}
	plan := newFFT(n)
	mag := realFFTMag(plan, samples)
	edges := bandEdges()
	centers := bandCenters(edges)
	p := bandPowersFromMag(mag, n, edges, rate)
	db := make([]float64, bandCount)
	for i := range p {
		db[i] = powerToDB(p[i])
	}
	peak := 0.0
	sumSq := 0.0
	for _, s := range samples {
		if math.Abs(s) > peak {
			peak = math.Abs(s)
		}
		sumSq += s * s
	}
	peakDB := -300.0
	if peak > 1e-12 {
		peakDB = 20 * math.Log10(peak)
	}
	rmsDB := -300.0
	if len(samples) > 0 {
		rms := math.Sqrt(sumSq / float64(len(samples)))
		if rms > 1e-12 {
			rmsDB = 20 * math.Log10(rms)
		}
	}
	return db, centers, peakDB, rmsDB
}
