package legibility_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/legibility"
)

func TestContrast(t *testing.T) {
	t.Parallel()
	tests := []struct {
		a, b string
		want float64
	}{
		{"#000000", "#ffffff", 21},
		{"#ffffff", "#ffffff", 1},
		{"#1a1a1a", "#f5f0e1", 15.3},
	}
	for _, tt := range tests {
		got, err := legibility.Contrast(tt.a, tt.b)
		require.NoError(t, err)
		assert.InDelta(t, tt.want, got, 0.1, "%s on %s", tt.a, tt.b)
	}
	_, err := legibility.Contrast("nope", "#ffffff")
	assert.Error(t, err)
}

func TestCheck(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		capH     float64
		width    int
		ink      string
		overflow bool
		ok       bool
	}{
		{"readable", 20, 686, "#1a1a1a", false, true},
		{"small after scaling to a phone", 12, 1200, "#1a1a1a", false, false},
		{"small image shown at 1:1", 8, 300, "#1a1a1a", false, true},
		{"faint ink", 20, 600, "#bbbbbb", false, false},
		{"overflow", 20, 600, "#1a1a1a", true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			why := legibility.Check(tt.capH, tt.width, tt.ink, "#f5f0e1", tt.overflow)
			assert.Equal(t, tt.ok, why == "", why)
		})
	}
}
