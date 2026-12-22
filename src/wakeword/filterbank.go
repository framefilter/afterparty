// Portiert aus dem Micro-Frontend von TensorFlow Lite Micro (Apache-2.0, The TensorFlow Authors), siehe NOTICE.

package wakeword

import (
	"math"
	"math/bits"
)

type filterbank struct {
	start, end int // genutzte FFT-Bins
	freqStart  []int
	wStart     []int
	width      []int
	weights    []int16
	unweights  []int16
	work       []uint64
	out        []uint32
}

func freqToMel(f float32) float32 { return 1127 * float32(math.Log1p(float64(f/700))) }

func newFilterbank(nch int, lo, hi float32, rate, spectrum int) filterbank {
	n1 := nch + 1
	fb := filterbank{freqStart: make([]int, n1), wStart: make([]int, n1), width: make([]int, n1), work: make([]uint64, n1),
		out: make([]uint32, nch)}
	melLo, melHi := freqToMel(lo), freqToMel(hi)
	spacing := (melHi - melLo) / float32(n1) // wie im Original über nch+1 Kanäle
	center := make([]float32, n1)
	for i := range n1 {
		center[i] = melLo + spacing*float32(i+1)
	}
	hzPerBin := 0.5 * float32(rate) / (float32(spectrum) - 1)
	fb.start = int(1.5 + lo/hzPerBin)
	actStart, actWidth := make([]int, n1), make([]int, n1)
	chStart, wIdx, needsZeros := fb.start, 0, false
	for ch := range n1 {
		fi := chStart
		for freqToMel(float32(fi)*hzPerBin) <= center[ch] {
			fi++
		}
		w := fi - chStart
		actStart[ch], actWidth[ch] = chStart, w
		if w == 0 {
			fb.freqStart[ch], fb.wStart[ch], fb.width[ch] = 0, 0, 4
			if !needsZeros {
				needsZeros = true
				for j := range ch {
					fb.wStart[j] += 4
				}
				wIdx += 4
			}
		} else {
			aligned := (chStart / 2) * 2
			padded := ((chStart-aligned+w-1)/4 + 1) * 4
			fb.freqStart[ch], fb.wStart[ch], fb.width[ch] = aligned, wIdx, padded
			wIdx += padded
		}
		chStart = fi
	}
	fb.weights, fb.unweights = make([]int16, wIdx), make([]int16, wIdx)
	for ch := range n1 {
		freq, off := actStart[ch], actStart[ch]-fb.freqStart[ch]
		denom := melLo
		if ch > 0 {
			denom = center[ch-1]
		}
		for j := 0; j < actWidth[ch]; j, freq = j+1, freq+1 {
			w := (center[ch] - freqToMel(float32(freq)*hzPerBin)) / (center[ch] - denom)
			k := fb.wStart[ch] + off + j
			fb.weights[k] = int16(math.Floor(float64(float32(w*(1<<filterBits)) + 0.5)))
			fb.unweights[k] = int16(math.Floor(float64(float32((1-w)*(1<<filterBits)) + 0.5)))
		}
		fb.end = max(fb.end, freq)
	}
	return fb
}

// apply: Energie je Bin, gewichtete Summen je Kanal, Wurzel und Rückskalierung um shift.
func (fb *filterbank) apply(spec []cpx, energy []int32, shift int) []uint32 {
	for i := fb.start; i < fb.end; i++ {
		re, im := int32(spec[i].r), int32(spec[i].i)
		energy[i] = re*re + im*im
	}
	var wAcc, uAcc uint64
	for ch := range fb.work {
		mag := energy[fb.freqStart[ch]:]
		ws, us := fb.weights[fb.wStart[ch]:], fb.unweights[fb.wStart[ch]:]
		for j := range fb.width[ch] {
			m := uint64(int64(mag[j]))
			wAcc += uint64(int64(ws[j])) * m
			uAcc += uint64(int64(us[j])) * m
		}
		fb.work[ch] = wAcc
		wAcc, uAcc = uAcc, 0
	}
	for i := range fb.out {
		fb.out[i] = sqrt64(fb.work[i+1]) >> shift
	}
	return fb.out
}

func sqrt32(num uint32) uint32 {
	if num == 0 {
		return 0
	}
	var res uint32
	maxBit := (32 - msb32(num)) | 1
	bit := uint32(1) << (31 - maxBit)
	for it := (31-maxBit)/2 + 1; it > 0; it-- {
		if num >= res+bit {
			num -= res + bit
			res = (res >> 1) + bit
		} else {
			res >>= 1
		}
		bit >>= 2
	}
	if num > res && res != 0xFFFF {
		res++
	}
	return res
}

func sqrt64(num uint64) uint32 {
	if num>>32 == 0 {
		return sqrt32(uint32(num))
	}
	var res uint64
	maxBit := (64 - (64 - bits.LeadingZeros64(num))) | 1
	bit := uint64(1) << (63 - maxBit)
	for it := (63-maxBit)/2 + 1; it > 0; it-- {
		if num >= res+bit {
			num -= res + bit
			res = (res >> 1) + bit
		} else {
			res >>= 1
		}
		bit >>= 2
	}
	if num > res && res != 0xFFFFFFFF {
		res++
	}
	return uint32(res)
}
