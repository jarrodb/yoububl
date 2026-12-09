package render

import "math"

type lab struct{ L, A, B float64 }

var srgbLinear [256]float64

func init() {
	for i := range srgbLinear {
		c := float64(i) / 255
		if c <= 0.04045 {
			srgbLinear[i] = c / 12.92
		} else {
			srgbLinear[i] = math.Pow((c+0.055)/1.055, 2.4)
		}
	}
}

// toLab converts an sRGB pixel to OKLab. Products are wrapped in float64()
// conversions so no target fuses them into FMA instructions.
func toLab(r, g, b uint8) lab {
	lr, lg, lb := srgbLinear[r], srgbLinear[g], srgbLinear[b]
	l := float64(0.4122214708*lr) + float64(0.5363325363*lg) + float64(0.0514459929*lb)
	m := float64(0.2119034982*lr) + float64(0.6806995451*lg) + float64(0.1073969566*lb)
	s := float64(0.0883024619*lr) + float64(0.2817188376*lg) + float64(0.6299787005*lb)
	l, m, s = math.Cbrt(l), math.Cbrt(m), math.Cbrt(s)
	return lab{
		L: float64(0.2104542553*l) + float64(0.7936177850*m) - float64(0.0040720468*s),
		A: float64(1.9779984951*l) - float64(2.4285922050*m) + float64(0.4505937099*s),
		B: float64(0.0259040371*l) + float64(0.7827717662*m) - float64(0.8086757660*s),
	}
}

// deltaE is the OKLab distance scaled by 100.
func deltaE(a, b lab) float64 {
	dl, da, db := a.L-b.L, a.A-b.A, a.B-b.B
	return 100 * math.Sqrt(float64(dl*dl)+float64(da*da)+float64(db*db))
}
