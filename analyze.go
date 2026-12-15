package main

import (
	"errors"
	"math"
	"sort"
	"strings"
	"time"
)

type Spectrum struct {
	Bands            []float64 `json:"bands"`
	Centers          []float64 `json:"centers"`
	Source           string    `json:"source"`
	Channel          string    `json:"channel"`
	RequestedChannel string    `json:"requestedChannel,omitempty"`
	Note             string    `json:"note,omitempty"`
	Windows          int       `json:"windows"`
	Date             string    `json:"date"`
	SampleRate       int       `json:"sampleRate"`
	FFT              int       `json:"fft"`
	Hop              int       `json:"hop"`
	TotalWindows     int       `json:"totalWindows"`
}

type windowInfo struct {
	index  int
	energy float64
	ratio  float64
	bands  []float64
}

func extractChannel(left, right []float64, channel string) ([]float64, error) {
	n := len(left)
	if len(right) < n {
		n = len(right)
	}
	out := make([]float64, n)
	switch strings.ToLower(channel) {
	case "", "side":
		channel = "side"
		for i := 0; i < n; i++ {
			out[i] = (left[i] - right[i]) / 2
		}
	case "mid":
		for i := 0; i < n; i++ {
			out[i] = (left[i] + right[i]) / 2
		}
	case "left":
		copy(out, left[:n])
	case "right":
		copy(out, right[:n])
	default:
		return nil, errors.New("unknown channel: " + channel)
	}
	energy := 0.0
	for _, s := range out {
		energy += s * s
	}
	if energy <= 1e-20 {
		return nil, errors.New("selected channel is silent")
	}
	return out, nil
}

func analyzeFile(path, channel, ffmpegPath string, progress func(int, int)) (*Spectrum, error) {
	if strings.TrimSpace(path) == "" {
		return nil, errors.New("source path is required")
	}
	if channel == "" {
		channel = "side"
	}
	left, right, err := decodeStereo48(path, ffmpegPath)
	if err != nil {
		return nil, err
	}
	if len(left) > 30*60*sampleRate || len(right) > 30*60*sampleRate {
		return nil, errors.New("audio is longer than 30 minutes")
	}
	requestedChannel := strings.ToLower(channel)
	note := ""
	if requestedChannel == "side" {
		sideEnergy := 0.0
		midEnergy := 0.0
		for i := 0; i < len(left) && i < len(right); i++ {
			s := (left[i] - right[i]) / 2
			m := (left[i] + right[i]) / 2
			sideEnergy += s * s
			midEnergy += m * m
		}
		if midEnergy > 1e-20 && (sideEnergy <= 1e-20 || sideEnergy <= midEnergy*1e-12) {
			channel = "mid"
			note = "mono or near-mono source: side channel has near-zero energy, using mid"
		}
	}
	samples, err := extractChannel(left, right, channel)
	if err != nil {
		return nil, err
	}
	n := analysisFFT
	if len(samples) < n {
		return nil, errors.New("audio is shorter than one 8192-sample analysis window")
	}
	plan := newFFT(n)
	hann := make([]float64, n)
	for i := 0; i < n; i++ {
		hann[i] = 0.5 * (1 - math.Cos(2*math.Pi*float64(i)/float64(n-1)))
	}
	edges := bandEdges()
	centers := bandCenters(edges)
	binHz := float64(sampleRate) / float64(n)
	totalWindows := 0
	for pos := 0; pos+n <= len(samples); pos += analysisHop {
		totalWindows++
	}
	windows := make([]windowInfo, 0, totalWindows)
	buf := make([]complex128, n)
	idx := 0
	for pos := 0; pos+n <= len(samples); pos += analysisHop {
		tEnergy := 0.0
		for i := 0; i < n; i++ {
			v := samples[pos+i] * hann[i]
			buf[i] = complex(v, 0)
			tEnergy += v * v
		}
		plan.forward(buf)
		low := 0.0
		high := 0.0
		bp := make([]float64, bandCount)
		bpCount := make([]int, bandCount)
		for k := 1; k <= n/2; k++ {
			re := real(buf[k])
			im := imag(buf[k])
			m2 := re*re + im*im
			f := float64(k) * binHz
			if f >= 180 && f <= 2600 {
				low += m2
			}
			if f >= 3800 && f <= 12000 {
				high += m2
			}
			if f >= bandLowHz && f < bandHighHz {
				for b := 0; b < bandCount; b++ {
					if f >= edges[b] && f < edges[b+1] {
						bp[b] += m2
						bpCount[b]++
						break
					}
				}
			}
		}
		for b := 0; b < bandCount; b++ {
			if bpCount[b] > 0 {
				bp[b] /= float64(bpCount[b])
			}
		}
		windows = append(windows, windowInfo{
			index:  idx,
			energy: tEnergy,
			ratio:  low / (high + 1e-30),
			bands:  bp,
		})
		idx++
		if progress != nil {
			progress(idx, totalWindows)
		}
	}
	if len(windows) == 0 {
		return nil, errors.New("no analysis windows")
	}
	rejectCount := int(float64(len(windows)) * 0.10)
	order := make([]int, len(windows))
	for i := range order {
		order[i] = i
	}
	sort.Slice(order, func(i, j int) bool {
		a := windows[order[i]]
		b := windows[order[j]]
		if a.ratio == b.ratio {
			return a.index < b.index
		}
		return a.ratio < b.ratio
	})
	rejected := make([]bool, len(windows))
	for i := 0; i < rejectCount && i < len(order); i++ {
		rejected[order[i]] = true
	}
	remaining := make([]windowInfo, 0, len(windows)-rejectCount)
	for i, w := range windows {
		if !rejected[i] {
			remaining = append(remaining, w)
		}
	}
	sort.SliceStable(remaining, func(i, j int) bool {
		if remaining[i].energy == remaining[j].energy {
			return remaining[i].index < remaining[j].index
		}
		return remaining[i].energy > remaining[j].energy
	})
	if len(remaining) > loudestPool {
		remaining = remaining[:loudestPool]
	}
	groups := make([][]windowInfo, sectionCount)
	for _, w := range remaining {
		s := w.index * sectionCount / totalWindows
		if s < 0 {
			s = 0
		}
		if s >= sectionCount {
			s = sectionCount - 1
		}
		groups[s] = append(groups[s], w)
	}
	counts := make([]int, sectionCount)
	selected := make([]windowInfo, 0, targetWindows)
	for round := 0; round < maxPerSection && len(selected) < targetWindows; round++ {
		progressed := false
		for s := 0; s < sectionCount && len(selected) < targetWindows; s++ {
			if counts[s] < len(groups[s]) {
				selected = append(selected, groups[s][counts[s]])
				counts[s]++
				progressed = true
			}
		}
		if !progressed {
			break
		}
	}
	if len(selected) == 0 {
		return nil, errors.New("no windows selected")
	}
	avg := make([]float64, bandCount)
	for _, w := range selected {
		for b := 0; b < bandCount; b++ {
			avg[b] += w.bands[b]
		}
	}
	db := make([]float64, bandCount)
	for b := 0; b < bandCount; b++ {
		db[b] = powerToDB(avg[b] / float64(len(selected)))
	}
	db = smoothBands(db)
	maxDB := db[0]
	for _, v := range db[1:] {
		if v > maxDB {
			maxDB = v
		}
	}
	if math.IsNaN(maxDB) || math.IsInf(maxDB, 0) {
		return nil, errors.New("invalid spectrum")
	}
	for i := range db {
		db[i] -= maxDB
	}
	return &Spectrum{
		Bands:            db,
		Centers:          centers,
		Source:           path,
		Channel:          strings.ToLower(channel),
		RequestedChannel: requestedChannel,
		Note:             note,
		Windows:          len(selected),
		Date:             time.Now().Format(time.RFC3339),
		SampleRate:       sampleRate,
		FFT:              analysisFFT,
		Hop:              analysisHop,
		TotalWindows:     totalWindows,
	}, nil
}
