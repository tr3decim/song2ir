package core

import (
	"math"
	"math/cmplx"
)

type fftPlan struct {
	n     int
	rev   []int
	roots []complex128
}

func NewFFT(n int) *fftPlan {
	p := &fftPlan{n: n, rev: make([]int, n), roots: make([]complex128, n/2)}
	bits := 0
	for (1 << bits) < n {
		bits++
	}
	for i := 0; i < n; i++ {
		r := 0
		x := i
		for b := 0; b < bits; b++ {
			r = (r << 1) | (x & 1)
			x >>= 1
		}
		p.rev[i] = r
	}
	for k := 0; k < n/2; k++ {
		a := -2 * math.Pi * float64(k) / float64(n)
		p.roots[k] = complex(math.Cos(a), math.Sin(a))
	}
	return p
}

func (p *fftPlan) transform(a []complex128, inverse bool) {
	n := p.n
	for i := 0; i < n; i++ {
		j := p.rev[i]
		if j > i {
			a[i], a[j] = a[j], a[i]
		}
	}
	for length := 2; length <= n; length <<= 1 {
		half := length >> 1
		step := n / length
		for i := 0; i < n; i += length {
			for j := 0; j < half; j++ {
				w := p.roots[j*step]
				if inverse {
					w = cmplx.Conj(w)
				}
				u := a[i+j]
				v := a[i+j+half] * w
				a[i+j] = u + v
				a[i+j+half] = u - v
			}
		}
	}
	if inverse {
		scale := 1 / float64(n)
		for i := range a {
			a[i] *= complex(scale, 0)
		}
	}
}

func (p *fftPlan) Forward(a []complex128) {
	p.transform(a, false)
}

func (p *fftPlan) Inverse(a []complex128) {
	p.transform(a, true)
}

func RealFFTMag(plan *fftPlan, samples []float64) []float64 {
	n := plan.n
	a := make([]complex128, n)
	for i := 0; i < n && i < len(samples); i++ {
		a[i] = complex(samples[i], 0)
	}
	plan.Forward(a)
	out := make([]float64, n/2+1)
	for k := 0; k <= n/2; k++ {
		out[k] = math.Hypot(real(a[k]), imag(a[k]))
	}
	return out
}
