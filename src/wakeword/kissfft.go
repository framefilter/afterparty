// Portiert aus kissfft (BSD-3-Clause, Mark Borgerding), siehe NOTICE.

package wakeword

import "math"

// Reelle FFT in 16-Bit-Festkomma, Schritt für Schritt wie kissfft mit FIXED_POINT=16 (so rechnet das Frontend von
// TensorFlow Lite Micro, mit dem die Modelle trainiert sind). Jede Stufe teilt durch ihren Radix; Summen laufen wie
// in C in int16 über.

type cpx struct{ r, i int16 }

func sround(x int32) int16 { return int16((x + (1 << 14)) >> 15) }

func cmul(a, b cpx) cpx {
	return cpx{sround(int32(a.r)*int32(b.r) - int32(a.i)*int32(b.i)), sround(int32(a.r)*int32(b.i) + int32(a.i)*int32(b.r))}
}

func fixdiv(c cpx, div int32) cpx {
	k := int32(32767) / div
	return cpx{sround(int32(c.r) * k), sround(int32(c.i) * k)}
}

func cadd(a, b cpx) cpx { return cpx{a.r + b.r, a.i + b.i} }
func csub(a, b cpx) cpx { return cpx{a.r - b.r, a.i - b.i} }

func cexp(phase float64) cpx {
	return cpx{int16(math.Floor(.5 + 32767*math.Cos(phase))), int16(math.Floor(.5 + 32767*math.Sin(phase)))}
}

type kissFFT struct {
	n       int
	factors []int
	tw      []cpx
}

func newKissFFT(n int) *kissFFT {
	st := &kissFFT{n: n, tw: make([]cpx, n)}
	for i := range n {
		st.tw[i] = cexp(-2 * math.Pi * float64(i) / float64(n))
	}
	p, floorSqrt := 4, math.Floor(math.Sqrt(float64(n)))
	for m := n; m > 1; {
		for m%p != 0 {
			switch p {
			case 4:
				p = 2
			case 2:
				p = 3
			default:
				p += 2
			}
			if float64(p) > floorSqrt {
				p = m
			}
		}
		m /= p
		st.factors = append(st.factors, p, m)
	}
	return st
}

func (st *kissFFT) work(out []cpx, in []cpx, fstride int, factors []int) {
	p, m := factors[0], factors[1]
	if m == 1 {
		for k := range p {
			out[k] = in[k*fstride]
		}
	} else {
		for k := range p {
			st.work(out[k*m:], in[k*fstride:], fstride*p, factors[2:])
		}
	}
	switch p {
	case 2:
		st.bfly2(out, fstride, m)
	case 4:
		st.bfly4(out, fstride, m)
	default:
		panic("kissfft: nur Radix 2 und 4")
	}
}

func (st *kissFFT) bfly2(f []cpx, fstride, m int) {
	for k := range m {
		f[k], f[k+m] = fixdiv(f[k], 2), fixdiv(f[k+m], 2)
		t := cmul(f[k+m], st.tw[k*fstride])
		f[k+m] = csub(f[k], t)
		f[k] = cadd(f[k], t)
	}
}

func (st *kissFFT) bfly4(f []cpx, fstride, m int) {
	for k := range m {
		a, b, c, d := fixdiv(f[k], 4), fixdiv(f[k+m], 4), fixdiv(f[k+2*m], 4), fixdiv(f[k+3*m], 4)
		s0 := cmul(b, st.tw[k*fstride])
		s1 := cmul(c, st.tw[2*k*fstride])
		s2 := cmul(d, st.tw[3*k*fstride])
		s5 := csub(a, s1)
		a = cadd(a, s1)
		s3, s4 := cadd(s0, s2), csub(s0, s2)
		f[k+2*m] = csub(a, s3)
		f[k] = cadd(a, s3)
		f[k+m] = cpx{s5.r + s4.i, s5.i - s4.r}
		f[k+3*m] = cpx{s5.r - s4.i, s5.i + s4.r}
	}
}

// realFFT: kiss_fftr für n reelle Werte (n gerade), Ausgabe n/2+1 Werte.
type realFFT struct {
	sub   *kissFFT
	super []cpx
	tmp   []cpx
	in    []cpx
}

func newRealFFT(n int) *realFFT {
	h := n / 2
	r := &realFFT{sub: newKissFFT(h), super: make([]cpx, h/2), tmp: make([]cpx, h), in: make([]cpx, h)}
	for i := range h / 2 {
		r.super[i] = cexp(-math.Pi * (float64(i+1)/float64(h) + .5))
	}
	return r
}

func (r *realFFT) compute(x []int16, out []cpx) {
	h := r.sub.n
	for i := range h {
		r.in[i] = cpx{x[2*i], x[2*i+1]}
	}
	r.sub.work(r.tmp, r.in, 1, r.sub.factors)
	tdc := fixdiv(r.tmp[0], 2)
	out[0] = cpx{tdc.r + tdc.i, 0}
	out[h] = cpx{tdc.r - tdc.i, 0}
	for k := 1; k <= h/2; k++ {
		fpk := fixdiv(r.tmp[k], 2)
		fpnk := fixdiv(cpx{r.tmp[h-k].r, -r.tmp[h-k].i}, 2)
		f1k, f2k := cadd(fpk, fpnk), csub(fpk, fpnk)
		tw := cmul(f2k, r.super[k-1])
		out[k] = cpx{int16((int32(f1k.r) + int32(tw.r)) >> 1), int16((int32(f1k.i) + int32(tw.i)) >> 1)}
		out[h-k] = cpx{int16((int32(f1k.r) - int32(tw.r)) >> 1), int16((int32(tw.i) - int32(f1k.i)) >> 1)}
	}
}
