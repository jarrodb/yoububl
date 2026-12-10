package logging_test

import (
	"bytes"
	"context"
	"log/slog"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/logging"
)

func TestNewWriterLevel(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name      string
		level     string
		wantDebug bool
		wantErr   bool
	}{
		{name: "empty is info", level: ""},
		{name: "info", level: "info"},
		{name: "debug", level: "debug", wantDebug: true},
		{name: "case insensitive", level: "DEBUG", wantDebug: true},
		{name: "unknown", level: "loud", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			log, err := logging.NewWriter(&buf, tt.level)
			if tt.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			log.Debug("d")
			assert.Equal(t, tt.wantDebug, buf.Len() > 0)
		})
	}
}

func TestFromContext(t *testing.T) {
	t.Parallel()

	assert.NotNil(t, logging.FromContext(context.Background()), "a no-op logger, never nil")

	want := slog.New(slog.DiscardHandler)
	got := logging.FromContext(logging.WithLogger(context.Background(), want))
	assert.Same(t, want, got)
}
