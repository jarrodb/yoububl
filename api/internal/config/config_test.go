package config_test

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/config"
)

func env(vars map[string]string) config.Getenv {
	return func(k string) (string, bool) {
		v, ok := vars[k]
		return v, ok
	}
}

func TestLoad(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		vars    map[string]string
		want    config.Config
		wantErr []string
	}{
		{
			name: "only the database url",
			vars: map[string]string{"YOUBUBL_DATABASE_URL": "postgres://u@db/y"},
			want: config.Config{DatabaseURL: "postgres://u@db/y", HTTPAddr: ":8080"},
		},
		{
			name: "every setting",
			vars: map[string]string{
				"YOUBUBL_DATABASE_URL":  " postgres://u@db/y ",
				"YOUBUBL_HTTP_ADDR":     "127.0.0.1:9000",
				"YOUBUBL_LOG_LEVEL":     "debug",
				"YOUBUBL_AUTH_ISSUER":   "https://auth.yoububl.test/",
				"YOUBUBL_AUTH_AUDIENCE": "https://yoububl.test/api",
				"YOUBUBL_S3_BUCKET":     "images",
				"YOUBUBL_S3_ENDPOINT":   "http://moto:5000",
				"YOUBUBL_WEB_ORIGIN":    "http://web:8080/",
				"YOUBUBL_PUBLIC_URL":    "https://yoububl.test",
			},
			want: config.Config{
				DatabaseURL: "postgres://u@db/y",
				HTTPAddr:    "127.0.0.1:9000",
				LogLevel:    "debug",
				Auth:        config.Auth{Issuer: "https://auth.yoububl.test/", Audience: "https://yoububl.test/api"},
				S3:          config.S3{Bucket: "images", Endpoint: "http://moto:5000"},
				Share:       config.Share{WebOrigin: "http://web:8080", PublicURL: "https://yoububl.test"},
			},
		},
		{
			name: "blank address falls back to the default",
			vars: map[string]string{"YOUBUBL_DATABASE_URL": "postgres://u@db/y", "YOUBUBL_HTTP_ADDR": "  "},
			want: config.Config{DatabaseURL: "postgres://u@db/y", HTTPAddr: ":8080"},
		},
		{
			name:    "database url missing",
			vars:    map[string]string{},
			wantErr: []string{"YOUBUBL_DATABASE_URL is required"},
		},
		{
			name: "unprefixed names are ignored",
			vars: map[string]string{"DATABASE_URL": "postgres://u@db/y"},
			wantErr: []string{
				"YOUBUBL_DATABASE_URL is required",
			},
		},
		{
			name: "every problem is reported",
			vars: map[string]string{
				"YOUBUBL_LOG_LEVEL":   "loud",
				"YOUBUBL_AUTH_ISSUER": "auth.yoububl.test",
				"YOUBUBL_S3_ENDPOINT": "ftp://moto",
				"YOUBUBL_WEB_ORIGIN":  "web",
				"YOUBUBL_PUBLIC_URL":  "yoububl.test",
			},
			wantErr: []string{
				"YOUBUBL_DATABASE_URL is required",
				"YOUBUBL_LOG_LEVEL",
				"YOUBUBL_AUTH_ISSUER: must be an absolute http or https URL",
				"YOUBUBL_S3_ENDPOINT: must be an absolute http or https URL",
				"YOUBUBL_WEB_ORIGIN: must be an absolute http or https URL",
				"YOUBUBL_PUBLIC_URL: must be an absolute http or https URL",
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got, err := config.Load(env(tt.vars))
			if len(tt.wantErr) > 0 {
				require.Error(t, err)
				for _, msg := range tt.wantErr {
					assert.ErrorContains(t, err, msg)
				}
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.want, *got)
		})
	}
}

func TestAuthRequire(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		auth    config.Auth
		wantErr []string
	}{
		{name: "both set", auth: config.Auth{Issuer: "https://auth.yoububl.test/", Audience: "https://yoububl.test/api"}},
		{name: "neither", wantErr: []string{"YOUBUBL_AUTH_ISSUER is required", "YOUBUBL_AUTH_AUDIENCE is required"}},
		{name: "no audience", auth: config.Auth{Issuer: "https://auth.yoububl.test/"}, wantErr: []string{"YOUBUBL_AUTH_AUDIENCE is required"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			err := tt.auth.Require()
			if len(tt.wantErr) == 0 {
				require.NoError(t, err)
				return
			}
			for _, msg := range tt.wantErr {
				assert.ErrorContains(t, err, msg)
			}
		})
	}
}

func TestShareRequire(t *testing.T) {
	t.Parallel()

	require.NoError(t, config.Share{WebOrigin: "http://web:8080", PublicURL: "https://yoububl.test"}.Require())
	err := config.Share{}.Require()
	assert.ErrorContains(t, err, "YOUBUBL_WEB_ORIGIN is required")
	assert.ErrorContains(t, err, "YOUBUBL_PUBLIC_URL is required")
	assert.ErrorContains(t, config.Share{WebOrigin: "http://web:8080"}.Require(), "YOUBUBL_PUBLIC_URL is required")
}

func TestImageSigningKey(t *testing.T) {
	t.Parallel()

	key32 := base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 32))
	tests := []struct {
		name    string
		value   string
		wantLen int
		wantErr string
	}{
		{name: "unset is allowed to load, serve requires it"},
		{name: "32 bytes", value: key32, wantLen: 32},
		{name: "longer", value: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 48)), wantLen: 48},
		{name: "unpadded", value: strings.TrimRight(key32, "="), wantLen: 32},
		{name: "31 bytes", value: base64.StdEncoding.EncodeToString(bytes.Repeat([]byte("k"), 31)), wantErr: "must decode to at least 32 bytes"},
		{name: "not base64", value: "not base64 at all!!", wantErr: "must be base64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := config.Load(env(map[string]string{"YOUBUBL_DATABASE_URL": "postgres://u@db/y", "YOUBUBL_IMAGE_SIGNING_KEY": tt.value}))
			if tt.wantErr != "" {
				require.ErrorContains(t, err, "YOUBUBL_IMAGE_SIGNING_KEY")
				assert.ErrorContains(t, err, tt.wantErr)
				if tt.value != "" {
					assert.NotContains(t, err.Error(), tt.value, "the key is never in an error")
				}
				return
			}
			require.NoError(t, err)
			assert.Len(t, c.Images.SigningKey, tt.wantLen)
			if tt.wantLen == 0 {
				assert.ErrorContains(t, c.Images.Require(), "YOUBUBL_IMAGE_SIGNING_KEY is required")
				return
			}
			assert.NoError(t, c.Images.Require())
		})
	}
}

func TestCloudflare(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		zone, token string
		wantEnabled bool
		wantErr     bool
	}{
		{name: "neither: nothing is purged"},
		{name: "both", zone: "zone", token: "token", wantEnabled: true},
		{name: "only the zone", zone: "zone", wantErr: true},
		{name: "only the token", token: "token", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			c, err := config.Load(env(map[string]string{
				"YOUBUBL_DATABASE_URL": "postgres://u@db/y", "YOUBUBL_CLOUDFLARE_ZONE_ID": tt.zone, "YOUBUBL_CLOUDFLARE_API_TOKEN": tt.token,
			}))
			if tt.wantErr {
				require.ErrorContains(t, err, "YOUBUBL_CLOUDFLARE_ZONE_ID and YOUBUBL_CLOUDFLARE_API_TOKEN go together")
				assert.NotContains(t, err.Error(), tt.token+"x", "no secret in the error")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantEnabled, c.Cloudflare.Enabled())
		})
	}
}
