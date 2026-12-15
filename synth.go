package main

import (
	"errors"
	"math"
)

type SynthVerification struct {
	PeakSample      int     `json:"peakSample"`
	EnergyAfter50ms float64 `json:"energyAfter50ms"`
	LengthSamples   int     `json:"lengthSamples"`
	FadeSamples     int     `json:"fadeSamples"`
	PeakDB          float64 `json:"peakDb"`
}

func minPhaseImpulse(logmag []float64, n int) []float64 {
	plan := newFFT(n)
	half := n / 2
	spec := make([]complex128, n)
	spec[0] = complex(logmag[0], 0)
	for k := 1; k < half; k++ {
		v := complex(logmag[k], 0)
		spec[k] = v
		spec[n-k] = v
	}
	spec[half] = complex(logmag[half], 0)
	plan.inverse(spec)
	cmin := make([]complex128, n)
	cmin[0] = complex(real(spec[0]), 0)
	for k := 1; k < half; k++ {
		cmin[k] = complex(2*real(spec[k]), 0)
	}
	cmin[half] = complex(real(spec[half]), 0)
	plan.forward(cmin)
	for k := 0; k < n; k++ {
		re := math.Exp(real(cmin[k]))
		im := imag(cmin[k])
		cmin[k] = complex(re*math.Cos(im), re*math.Sin(im))
	}
	plan.inverse(cmin)
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		out[i] = real(cmin[i])
	}
	return out
}

func synthesizeFullImpulse(spectrum []float64, centers []float64, p ToneParams) ([]float64, error) {
	if len(spectrum) != bandCount {
		return nil, errors.New("spectrum band count mismatch")
	}
	n := synthFFT
	logmag := shapeLogMag(spectrum, centers, p, n)
	return minPhaseImpulse(logmag, n), nil
}

func synthesizeIR(spectrum []float64, centers []float64, p ToneParams, lengthMs, fadeMs float64) ([]float64, SynthVerification, error) {
	if len(spectrum) != bandCount {
		return nil, SynthVerification{}, errors.New("spectrum band count mismatch")
	}
	if lengthMs <= 0 {
		lengthMs = defaultLengthMs
	}
	if fadeMs < 0 {
		fadeMs = defaultFadeMs
	}
	n := synthFFT
	full, err := synthesizeFullImpulse(spectrum, centers, p)
	if err != nil {
		return nil, SynthVerification{}, err
	}
	total := 0.0
	for _, s := range full {
		total += s * s
	}
	after := 0.0
	cut50 := sampleRate / 20
	for i := cut50; i < n; i++ {
		after += full[i] * full[i]
	}
	ratio := 0.0
	if total > 0 {
		ratio = after / total
	}
	lengthSamples := int(math.Round(lengthMs / 1000 * sampleRate))
	if lengthSamples < 1 {
		lengthSamples = 1
	}
	if lengthSamples > n {
		lengthSamples = n
	}
	out := make([]float64, lengthSamples)
	copy(out, full[:lengthSamples])
	fadeSamples := int(math.Round(fadeMs / 1000 * sampleRate))
	if fadeSamples < 0 {
		fadeSamples = 0
	}
	if fadeSamples > lengthSamples {
		fadeSamples = lengthSamples
	}
	if fadeSamples > 0 {
		for i := 0; i < fadeSamples; i++ {
			idx := lengthSamples - fadeSamples + i
			w := 0.0
			if fadeSamples == 1 {
				w = 0
			} else {
				w = 0.5 * (1 + math.Cos(math.Pi*float64(i)/float64(fadeSamples-1)))
			}
			out[idx] *= w
		}
	}
	peak := 0.0
	peakIdx := 0
	for i, s := range out {
		a := math.Abs(s)
		if a > peak {
			peak = a
			peakIdx = i
		}
	}
	if peak <= 0 || math.IsNaN(peak) || math.IsInf(peak, 0) {
		return nil, SynthVerification{}, errors.New("synth produced invalid impulse")
	}
	target := math.Pow(10, peakTargetDB/20)
	gain := target / peak
	for i := range out {
		out[i] *= gain
	}
	ver := SynthVerification{
		PeakSample:      peakIdx,
		EnergyAfter50ms: ratio,
		LengthSamples:   lengthSamples,
		FadeSamples:     fadeSamples,
		PeakDB:          peakTargetDB,
	}
	return out, ver, nil
}
