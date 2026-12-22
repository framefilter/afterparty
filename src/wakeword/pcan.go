// Portiert aus dem Micro-Frontend von TensorFlow Lite Micro (Apache-2.0, The TensorFlow Authors), siehe NOTICE.

package wakeword

import "math"

const corrBits = 10 - 1 - filterBits/2 // höchstes Bit von fftSize (512) - 1 - filterBits/2

// PCAN (per-channel amplitude normalisation) und Logarithmus, wie im Micro-Frontend.

func pcanGain(inputBits int, x uint32) int16 {
	xf := float32(x) / float32(uint32(1)<<inputBits)
	g := float32(uint32(1)<<pcanGainBits) * float32(math.Pow(float64(xf+80), float64(float32(-0.95))))
	if g > 0x7FFF {
		return 0x7FFF
	}
	return int16(g + 0.5)
}

func (f *Frontend) initPCAN() {
	inBits := smoothBits - corrBits
	lut := f.gainLUT[:]
	lut[0], lut[1] = pcanGain(inBits, 0), pcanGain(inBits, 1)
	for iv := 2; iv <= wdfBits; iv++ {
		x0 := uint32(1) << (iv - 1)
		x1 := x0 + x0>>1
		x2 := 2 * x0
		if iv == wdfBits {
			x2 = x0 + (x0 - 1)
		}
		y0, y1, y2 := pcanGain(inBits, x0), pcanGain(inBits, x1), pcanGain(inBits, x2)
		d1, d2 := int32(y1)-int32(y0), int32(y2)-int32(y0)
		a1 := 4*d1 - d2
		k := 4*iv - 6
		lut[k], lut[k+1], lut[k+2] = y0, int16(a1), int16(d2-a1)
	}
}

func (f *Frontend) wideDynamic(x uint32) int16 {
	if x <= 2 {
		return f.gainLUT[x]
	}
	iv := msb32(x)
	lut := f.gainLUT[4*iv-6:]
	var fr uint32
	if iv < 11 {
		fr = x << (11 - iv)
	} else {
		fr = x >> (iv - 11)
	}
	frac := int32(int16(fr & 0x3FF))
	r := (int32(lut[2]) * frac) >> 5
	r += int32(uint32(int32(lut[1])) << 5)
	r *= frac
	r = (r + (1 << 14)) >> 15
	r += int32(lut[0])
	return int16(r)
}

func (f *Frontend) pcan(sig []uint32) {
	const snrShift = pcanGainBits - corrBits - pcanSnrBits
	for i := range sig {
		gain := uint32(int32(f.wideDynamic(f.est[i])))
		snr := uint32((uint64(sig[i]) * uint64(gain)) >> snrShift)
		if snr < 2<<pcanSnrBits {
			sig[i] = (snr * snr) >> (2 + 2*pcanSnrBits - pcanOutBits)
		} else {
			sig[i] = (snr >> (pcanSnrBits - pcanOutBits)) - (1 << pcanOutBits)
		}
	}
}

var logLUT = [...]uint16{0, 224, 442, 654, 861, 1063, 1259, 1450, 1636, 1817, 1992, 2163,
	2329, 2490, 2646, 2797, 2944, 3087, 3224, 3358, 3487, 3611, 3732, 3848,
	3960, 4068, 4172, 4272, 4368, 4460, 4549, 4633, 4714, 4791, 4864, 4934,
	5001, 5063, 5123, 5178, 5231, 5280, 5326, 5368, 5408, 5444, 5477, 5507,
	5533, 5557, 5578, 5595, 5610, 5622, 5631, 5637, 5640, 5641, 5638, 5633,
	5626, 5615, 5602, 5586, 5568, 5547, 5524, 5498, 5470, 5439, 5406, 5370,
	5332, 5291, 5249, 5203, 5156, 5106, 5054, 5000, 4944, 4885, 4825, 4762,
	4697, 4630, 4561, 4490, 4416, 4341, 4264, 4184, 4103, 4020, 3935, 3848,
	3759, 3668, 3575, 3481, 3384, 3286, 3186, 3084, 2981, 2875, 2768, 2659,
	2549, 2437, 2323, 2207, 2090, 1971, 1851, 1729, 1605, 1480, 1353, 1224,
	1094, 963, 830, 695, 559, 421, 282, 142, 0, 0}

func log2Frac(x uint32, log2x int) uint32 {
	frac := int32(int64(x) - int64(1)<<log2x)
	if log2x < logScaleLog2 {
		frac <<= logScaleLog2 - log2x
	} else {
		frac >>= log2x - logScaleLog2
	}
	seg := uint32(frac) >> (logScaleLog2 - logSegLog2)
	unit := uint32(1<<logScaleLog2) >> logSegLog2
	c0, c1 := int32(logLUT[seg]), int32(logLUT[seg+1])
	rel := ((c1 - c0) * (frac - int32(unit*seg))) >> logScaleLog2
	return uint32(frac + c0 + rel)
}

func logScaled(x uint32) uint32 {
	integer := msb32(x) - 1
	l2 := uint32(integer)<<logScaleLog2 + log2Frac(x, integer)
	const round = 1 << (logScaleLog2 - 1)
	loge := uint32((uint64(logCoeff)*uint64(l2) + round) >> logScaleLog2)
	return ((loge << logShift) + round) >> logScaleLog2
}

func (f *Frontend) logScale(sig []uint32) {
	for i, v := range sig {
		v <<= corrBits
		if v > 1 {
			v = logScaled(v)
		} else {
			v = 0
		}
		f.out[i] = uint16(min(v, 0xFFFF))
	}
}
