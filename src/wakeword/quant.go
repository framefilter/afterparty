// Nach den Festkomma-Hilfen von TensorFlow Lite (Apache-2.0, The TensorFlow Authors), siehe NOTICE.

package wakeword

import "math"

// Festkomma-Hilfen wie in TensorFlow Lite (quantization_util, gemmlowp).

// quantizeMultiplier zerlegt m in einen 31-Bit-Multiplikator und eine Zweierpotenz.
func quantizeMultiplier(m float64) (int32, int) {
	if m == 0 {
		return 0, 0
	}
	q, shift := math.Frexp(m)
	qf := int64(math.Round(q * (1 << 31)))
	if qf == 1<<31 {
		qf /= 2
		shift++
	}
	if shift < -31 {
		return 0, 0
	}
	return int32(qf), shift
}

func satRoundDoublingHighMul(a, b int32) int32 {
	if a == b && a == math.MinInt32 {
		return math.MaxInt32
	}
	ab := int64(a) * int64(b)
	nudge := int64(1 << 30)
	if ab < 0 {
		nudge = 1 - (1 << 30)
	}
	return int32((ab + nudge) / (1 << 31))
}

func roundingDivideByPOT(x int32, exp int) int32 {
	mask := int32(1)<<exp - 1
	rem := x & mask
	th := mask >> 1
	if x < 0 {
		th++
	}
	r := x >> exp
	if rem > th {
		r++
	}
	return r
}

func multiplyByQuantizedMultiplier(x, mult int32, shift int) int32 {
	left, right := 0, 0
	if shift > 0 {
		left = shift
	} else {
		right = -shift
	}
	return roundingDivideByPOT(satRoundDoublingHighMul(x*(1<<left), mult), right)
}

func clamp32(v, lo, hi int32) int32 { return min(max(v, lo), hi) }

// actRange: Wertebereich der Ausgabe nach der eingebauten Aktivierung (int8).
func actRange(act int, scale float32, zp int64) (int32, int32) {
	q := func(f float32) int32 { return int32(zp) + int32(math.Round(float64(f/scale))) }
	lo, hi := int32(math.MinInt8), int32(math.MaxInt8)
	switch act {
	case 1: // RELU
		lo = max(lo, q(0))
	case 2: // RELU_N1_TO_1
		lo, hi = max(lo, q(-1)), min(hi, q(1))
	case 3: // RELU6
		lo, hi = max(lo, q(0)), min(hi, q(6))
	}
	return lo, hi
}
