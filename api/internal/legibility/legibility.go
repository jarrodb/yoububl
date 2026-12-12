// Package legibility scores how readable a rendered bubble is: the height of
// its capitals where it is shown smallest, and the contrast of its ink on its
// paper.
package legibility

import (
	"fmt"
	"math"
	"strings"
)

const (
	// PhoneColumn is the narrowest width a meme is shown at, in CSS pixels:
	// a 375-pixel phone less the 16-pixel gutters.
	PhoneColumn = 343.0
	// MinPhoneCap is the smallest capital height, in CSS pixels on a phone,
	// a bubble may have. About an 11-pixel font.
	MinPhoneCap = 7.0
	// MinContrast is the WCAG AA ratio for body text.
	MinContrast = 4.5
)

// PhoneCap is the capital height in CSS pixels when an image imageWidth
// pixels wide is shown in the phone column (never enlarged past 1:1).
func PhoneCap(capHeight float64, imageWidth int) float64 {
	if imageWidth <= 0 {
		return 0
	}
	return capHeight * math.Min(1, PhoneColumn/float64(imageWidth))
}

// Contrast is the WCAG 2 contrast ratio of two "#rrggbb" colors.
func Contrast(a, b string) (float64, error) {
	la, err := luminance(a)
	if err != nil {
		return 0, err
	}
	lb, err := luminance(b)
	if err != nil {
		return 0, err
	}
	hi, lo := math.Max(la, lb), math.Min(la, lb)
	return (hi + 0.05) / (lo + 0.05), nil
}

func luminance(hex string) (float64, error) {
	var r, g, b uint8
	if _, err := fmt.Sscanf(strings.TrimPrefix(hex, "#"), "%02x%02x%02x", &r, &g, &b); err != nil {
		return 0, fmt.Errorf("color %q: %w", hex, err)
	}
	ch := func(v uint8) float64 {
		c := float64(v) / 255
		if c <= 0.04045 {
			return c / 12.92
		}
		return math.Pow((c+0.055)/1.055, 2.4)
	}
	return 0.2126*ch(r) + 0.7152*ch(g) + 0.0722*ch(b), nil
}

// Check reports why a lettered bubble is not legible, or "" when it is.
func Check(capHeight float64, imageWidth int, ink, paper string, overflow bool) string {
	if overflow {
		return "text does not fit"
	}
	if c := PhoneCap(capHeight, imageWidth); c < MinPhoneCap {
		return fmt.Sprintf("capitals %.1fpx on a phone, under %.0fpx", c, MinPhoneCap)
	}
	if r, err := Contrast(ink, paper); err != nil || r < MinContrast {
		return fmt.Sprintf("contrast %.1f:1, under %.1f:1", r, MinContrast)
	}
	return ""
}
