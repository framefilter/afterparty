// Portiert aus dem Micro-Frontend von TensorFlow Lite Micro (Apache-2.0, The TensorFlow Authors), siehe NOTICE.

package wakeword

import (
	"math"
	"math/bits"
)

// Frontend: Merkmale wie das Micro-Frontend von TensorFlow Lite Micro mit den Einstellungen von microWakeWord
// (30-ms-Fenster, 10-ms-Schritt, 40 Mel-Kanäle 125-7500 Hz, Rauschminderung, PCAN, Logarithmus). Ganzzahlig und
// bitgenau wie das Original: Die Modelle sind auf genau diese Werte trainiert.
const (
	SampleRate   = 16000
	StepSamples  = 160 // 10 ms
	Channels     = 40
	windowSize   = 480 // 30 ms
	fftSize      = 512
	windowBits   = 12
	filterBits   = 12
	nrBits       = 14
	smoothBits   = 10
	pcanSnrBits  = 12
	pcanOutBits  = 6
	pcanGainBits = 21
	wdfBits      = 32
	logScaleLog2 = 16
	logSegLog2   = 7
	logCoeff     = 45426
	logShift     = 6
)

type Frontend struct {
	coef    [windowSize]int16
	input   [windowSize]int16
	used    int
	win     [fftSize]int16
	fft     *realFFT
	spec    [fftSize/2 + 1]cpx
	energy  [fftSize/2 + 1]int32
	fb      filterbank
	est     [Channels]uint32 // Rauschschätzung (auch Grundlage von PCAN)
	gainLUT [4*wdfBits - 3]int16
	out     [Channels]uint16
}

func msb32(x uint32) int { return 32 - bits.LeadingZeros32(x) }

func NewFrontend() *Frontend {
	f := &Frontend{fft: newRealFFT(fftSize)}
	arg := float32(math.Pi) * 2 / float32(windowSize)
	for i := range windowSize {
		v := 0.5 - 0.5*float32(math.Cos(float64(arg*(float32(i)+0.5))))
		f.coef[i] = int16(math.Floor(float64(float32(v*(1<<windowBits)) + 0.5)))
	}
	f.fb = newFilterbank(Channels, 125, 7500, SampleRate, fftSize/2+1)
	f.initPCAN()
	return f
}

// Reset vergisst Fenster und Rauschschätzung (neuer Strom).
func (f *Frontend) Reset() {
	f.input, f.used, f.est = [windowSize]int16{}, 0, [Channels]uint32{}
}

// Process nimmt Samples (16 kHz, mono) und liefert nach je 10 ms einen Merkmalsvektor; n = verbrauchte Samples.
func (f *Frontend) Process(s []int16) (feat []uint16, n int) {
	n = copy(f.input[f.used:], s)
	f.used += n
	if f.used < windowSize {
		return nil, n
	}
	var maxAbs int16
	for i := range windowSize {
		v := int16((int32(f.input[i]) * int32(f.coef[i])) >> windowBits)
		f.win[i] = v
		if v < 0 {
			v = -v
		}
		if v > maxAbs {
			maxAbs = v
		}
	}
	copy(f.input[:], f.input[StepSamples:])
	f.used -= StepSamples
	shift := 15 - msb32(uint32(maxAbs))
	for i := range windowSize {
		f.win[i] = int16(uint16(f.win[i]) << shift)
	}
	f.fft.compute(f.win[:], f.spec[:])
	sig := f.fb.apply(f.spec[:], f.energy[:], shift)
	f.noiseReduce(sig)
	f.pcan(sig)
	f.logScale(sig)
	return f.out[:], n
}

func (f *Frontend) noiseReduce(sig []uint32) {
	const even, odd, minRemain = 409, 983, 819 // 0,025, 0,06 und 0,05 mal 2^14, abgeschnitten wie im Original
	for i := range sig {
		sm := uint32(even)
		if i&1 == 1 {
			sm = odd
		}
		up := sig[i] << smoothBits
		est := uint32((uint64(up)*uint64(sm) + uint64(f.est[i])*uint64((1<<nrBits)-sm)) >> nrBits)
		f.est[i] = est
		est = min(est, up)
		floor := uint32((uint64(sig[i]) * uint64(minRemain)) >> nrBits)
		sig[i] = max((up-est)>>smoothBits, floor)
	}
}
