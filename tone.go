package main

import (
	"errors"
	"math"
	"strconv"
)

type Bell struct {
	Freq float64 `json:"freq"`
	Gain float64 `json:"gain"`
	Q    float64 `json:"q"`
}

type ToneParams struct {
	HPFHz          float64 `json:"hpfHz"`
	HPFSlope       float64 `json:"hpfSlope"`
	LPFHz          float64 `json:"lpfHz"`
	LPFSlope       float64 `json:"lpfSlope"`
	LowShelfFreq   float64 `json:"lowShelfFreq"`
	LowShelfGain   float64 `json:"lowShelfGain"`
	Bells          []Bell  `json:"bells"`
	TiltDBPerOct   float64 `json:"tiltDbPerOct"`
	TiltStart      float64 `json:"tiltStart"`
	HighShelfFreq  float64 `json:"highShelfFreq"`
	HighShelfGain  float64 `json:"highShelfGain"`
	GuardThreshold float64 `json:"guardThreshold"`
	GuardLow       float64 `json:"guardLow"`
	GuardHigh      float64 `json:"guardHigh"`
	GuardKnee      float64 `json:"guardKnee"`
	MicPosition    float64 `json:"micPosition"`
	MicDistance    float64 `json:"micDistance"`
}

type Preset struct {
	Name   string     `json:"name"`
	Params ToneParams `json:"params"`
}

func defaultBells() []Bell {
	return []Bell{
		{Freq: 630, Gain: 0, Q: 1.0},
		{Freq: 2500, Gain: 0, Q: 1.0},
		{Freq: 4000, Gain: 0, Q: 1.0},
		{Freq: 8000, Gain: 0, Q: 1.0},
	}
}

func DefaultTone() ToneParams {
	return ToneParams{
		HPFHz:          70,
		HPFSlope:       12,
		LPFHz:          10500,
		LPFSlope:       24,
		LowShelfFreq:   160,
		LowShelfGain:   0,
		Bells:          defaultBells(),
		TiltDBPerOct:   0,
		TiltStart:      500,
		HighShelfFreq:  8000,
		HighShelfGain:  0,
		GuardThreshold: -30,
		GuardLow:       300,
		GuardHigh:      4500,
		GuardKnee:      3,
	}
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func toneFieldOK(name string, v, lo, hi float64) error {
	if !isFinite(v) {
		return errors.New(name + " must be finite")
	}
	if v < lo || v > hi {
		return errors.New(name + " out of range")
	}
	return nil
}

func validateTone(p ToneParams) error {
	checks := []struct {
		name      string
		v, lo, hi float64
	}{
		{"hpfHz", p.HPFHz, 0, 2000},
		{"hpfSlope", p.HPFSlope, 0, 48},
		{"lpfHz", p.LPFHz, 0, 24000},
		{"lpfSlope", p.LPFSlope, 0, 48},
		{"lowShelfFreq", p.LowShelfFreq, 0, 4000},
		{"lowShelfGain", p.LowShelfGain, -36, 36},
		{"tiltDbPerOct", p.TiltDBPerOct, -12, 12},
		{"tiltStart", p.TiltStart, 20, 8000},
		{"highShelfFreq", p.HighShelfFreq, 0, 24000},
		{"highShelfGain", p.HighShelfGain, -36, 36},
		{"guardThreshold", p.GuardThreshold, -120, 0},
		{"guardLow", p.GuardLow, 20, 8000},
		{"guardHigh", p.GuardHigh, 100, 20000},
		{"guardKnee", p.GuardKnee, 0, 24},
	}
	for _, c := range checks {
		if err := toneFieldOK(c.name, c.v, c.lo, c.hi); err != nil {
			return err
		}
	}
	if len(p.Bells) > 4 {
		return errors.New("bells must contain at most 4 entries")
	}
	for i, b := range p.Bells {
		if err := toneFieldOK("bells["+strconv.Itoa(i)+"].freq", b.Freq, 0, 24000); err != nil {
			return err
		}
		if err := toneFieldOK("bells["+strconv.Itoa(i)+"].gain", b.Gain, -36, 36); err != nil {
			return err
		}
		if err := toneFieldOK("bells["+strconv.Itoa(i)+"].q", b.Q, 0.05, 20); err != nil {
			return err
		}
	}
	return nil
}

func clampTone(v, lo, hi, def float64) float64 {
	if !isFinite(v) {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func normalizeTone(p ToneParams) ToneParams {
	d := DefaultTone()
	p.HPFHz = clampTone(p.HPFHz, 0, 2000, d.HPFHz)
	p.HPFSlope = clampTone(p.HPFSlope, 0, 48, d.HPFSlope)
	p.LPFHz = clampTone(p.LPFHz, 0, 24000, d.LPFHz)
	p.LPFSlope = clampTone(p.LPFSlope, 0, 48, d.LPFSlope)
	p.LowShelfFreq = clampTone(p.LowShelfFreq, 0, 4000, d.LowShelfFreq)
	p.LowShelfGain = clampTone(p.LowShelfGain, -36, 36, 0)
	p.TiltDBPerOct = clampTone(p.TiltDBPerOct, -12, 12, 0)
	p.TiltStart = clampTone(p.TiltStart, 20, 8000, d.TiltStart)
	p.HighShelfFreq = clampTone(p.HighShelfFreq, 0, 24000, d.HighShelfFreq)
	p.HighShelfGain = clampTone(p.HighShelfGain, -36, 36, 0)
	p.GuardThreshold = clampTone(p.GuardThreshold, -120, 0, d.GuardThreshold)
	p.GuardLow = clampTone(p.GuardLow, 20, 8000, d.GuardLow)
	p.GuardHigh = clampTone(p.GuardHigh, 100, 20000, d.GuardHigh)
	p.GuardKnee = clampTone(p.GuardKnee, 0, 24, d.GuardKnee)
	p.MicPosition = micUnit(p.MicPosition)
	p.MicDistance = micUnit(p.MicDistance)
	if len(p.Bells) < 4 {
		bells := make([]Bell, 4)
		for i := 0; i < 4; i++ {
			if i < len(p.Bells) {
				bells[i] = p.Bells[i]
			} else {
				bells[i] = d.Bells[i]
			}
			bells[i].Freq = clampTone(bells[i].Freq, 0, 24000, d.Bells[i].Freq)
			bells[i].Gain = clampTone(bells[i].Gain, -36, 36, 0)
			bells[i].Q = clampTone(bells[i].Q, 0.05, 20, 1)
			if bells[i].Q <= 0 {
				bells[i].Q = 1
			}
		}
		p.Bells = bells
	} else {
		p.Bells = append([]Bell(nil), p.Bells[:4]...)
		for i := range p.Bells {
			p.Bells[i].Freq = clampTone(p.Bells[i].Freq, 0, 24000, d.Bells[i].Freq)
			p.Bells[i].Gain = clampTone(p.Bells[i].Gain, -36, 36, 0)
			p.Bells[i].Q = clampTone(p.Bells[i].Q, 0.05, 20, 1)
			if p.Bells[i].Q <= 0 {
				p.Bells[i].Q = 1
			}
		}
	}
	if p.TiltStart <= 0 {
		p.TiltStart = 500
	}
	if p.HPFSlope <= 0 {
		p.HPFSlope = 12
	}
	if p.LPFSlope <= 0 {
		p.LPFSlope = 24
	}
	if p.GuardLow <= 0 {
		p.GuardLow = 300
	}
	if p.GuardHigh <= 0 {
		p.GuardHigh = 4500
	}
	return p
}

func micUnit(v float64) float64 {
	if !isFinite(v) || v < 0 || v > 1 {
		return 0
	}
	return v
}

func builtinPresets() []Preset {
	flat := DefaultTone()
	smooth := DefaultTone()
	smooth.TiltDBPerOct = -1.5
	smooth.HighShelfFreq = 8000
	smooth.HighShelfGain = -3
	scooped := DefaultTone()
	scooped.LowShelfFreq = 200
	scooped.LowShelfGain = -2
	scooped.Bells[0] = Bell{Freq: 800, Gain: -3, Q: 1.0}
	scooped.TiltDBPerOct = 1.5
	forward := DefaultTone()
	forward.Bells[0] = Bell{Freq: 630, Gain: 4, Q: 0.8}
	dark := DefaultTone()
	dark.LPFHz = 7000
	dark.HighShelfFreq = 6000
	dark.HighShelfGain = -4
	return []Preset{
		{Name: "Flat", Params: flat},
		{Name: "Smooth", Params: smooth},
		{Name: "Scooped", Params: scooped},
		{Name: "Forward", Params: forward},
		{Name: "Dark", Params: dark},
	}
}

func hpfDB(f, fc, slope float64) float64 {
	if fc <= 0 || slope <= 0 || f <= 0 {
		return 0
	}
	n := slope / 6.0
	x := math.Pow(fc/f, 2*n)
	return -10 * math.Log10(1+x)
}

func lpfDB(f, fc, slope float64) float64 {
	if fc <= 0 || slope <= 0 || f <= 0 {
		return 0
	}
	n := slope / 6.0
	x := math.Pow(f/fc, 2*n)
	return -10 * math.Log10(1+x)
}

func lowShelfDB(f, fc, gain float64) float64 {
	if fc <= 0 || gain == 0 || f <= 0 {
		return 0
	}
	return gain * 0.5 * (1 - math.Tanh(2*math.Log2(f/fc)))
}

func highShelfDB(f, fc, gain float64) float64 {
	if fc <= 0 || gain == 0 || f <= 0 {
		return 0
	}
	return gain * 0.5 * (1 + math.Tanh(2*math.Log2(f/fc)))
}

func bellDB(f float64, b Bell) float64 {
	if b.Freq <= 0 || b.Gain == 0 || f <= 0 {
		return 0
	}
	q := b.Q
	if q <= 0.01 {
		q = 0.01
	}
	a := math.Pow(10, b.Gain/40)
	x := f / b.Freq
	x2 := x * x
	d := 1 - x2
	num := d*d + (x*a/q)*(x*a/q)
	den := d*d + (x/(a*q))*(x/(a*q))
	if den <= 0 {
		return 0
	}
	return 10 * math.Log10(num/den)
}

func tiltDB(f float64, p ToneParams) float64 {
	if p.TiltDBPerOct == 0 || f <= 0 || p.TiltStart <= 0 {
		return 0
	}
	return p.TiltDBPerOct * math.Log2(f/p.TiltStart)
}

func softFloorDB(x, floor, low, high, knee, f float64) float64 {
	if f < low || f > high {
		return x
	}
	if knee <= 0 {
		if x < floor {
			return floor
		}
		return x
	}
	if x <= floor-knee {
		return floor
	}
	if x >= floor+knee {
		return x
	}
	t := (x - (floor - knee)) / (2 * knee)
	return floor + knee*t*t
}

func toneDB(f float64, p ToneParams) float64 {
	db := 0.0
	db += hpfDB(f, p.HPFHz, p.HPFSlope)
	db += lpfDB(f, p.LPFHz, p.LPFSlope)
	db += lowShelfDB(f, p.LowShelfFreq, p.LowShelfGain)
	for _, b := range p.Bells {
		db += bellDB(f, b)
	}
	db += tiltDB(f, p)
	db += highShelfDB(f, p.HighShelfFreq, p.HighShelfGain)
	db = softFloorDB(db, p.GuardThreshold, p.GuardLow, p.GuardHigh, p.GuardKnee, f)
	return db
}

func micPositionDB(f, p float64) float64 {
	if p <= 0 || f <= 0 {
		return 0
	}
	fc := 9000 - 6500*p
	lp := newLowpassBiquad(fc, 0.7071067811865476)
	hs := newHighShelfBiquadQ(6000, 0.7, -3.0*p)
	return biquadMagDB(lp, f) + biquadMagDB(hs, f)
}

func shapeLogMag(spectrum []float64, centers []float64, p ToneParams, n int) []float64 {
	p = normalizeTone(p)
	half := n / 2
	logmag := make([]float64, half+1)
	binHz := float64(sampleRate) / float64(n)
	for k := 0; k <= half; k++ {
		f := float64(k) * binHz
		db := interpCurveDB(spectrum, centers, f) + toneDB(f, p) + micPositionDB(f, p.MicPosition)
		logmag[k] = dbToLn(db)
	}
	if half >= 1 {
		logmag[0] = logmag[1] - dbToLn(6)
	}
	return logmag
}

func shapedCurvePoints(spectrum []float64, centers []float64, p ToneParams, count int) ([]float64, []float64) {
	lm := shapeLogMag(spectrum, centers, p, synthFFT)
	half := synthFFT / 2
	binHz := float64(sampleRate) / float64(synthFFT)
	freqs := make([]float64, count)
	db := make([]float64, count)
	lo := math.Log(20.0)
	hi := math.Log(20000.0)
	for i := 0; i < count; i++ {
		f := math.Exp(lo + (hi-lo)*float64(i)/float64(count-1))
		freqs[i] = f
		k := int(math.Round(f / binHz))
		if k < 1 {
			k = 1
		}
		if k > half {
			k = half
		}
		db[i] = lnToDB(lm[k])
	}
	return freqs, db
}
