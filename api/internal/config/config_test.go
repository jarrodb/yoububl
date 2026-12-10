package config_test

import (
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
			},
			want: config.Config{
				DatabaseURL: "postgres://u@db/y",
				HTTPAddr:    "127.0.0.1:9000",
				LogLevel:    "debug",
				Auth:        config.Auth{Issuer: "https://auth.yoububl.test/", Audience: "https://yoububl.test/api"},
				S3:          config.S3{Bucket: "images", Endpoint: "http://moto:5000"},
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
			},
			wantErr: []string{
				"YOUBUBL_DATABASE_URL is required",
				"YOUBUBL_LOG_LEVEL",
				"YOUBUBL_AUTH_ISSUER: must be an absolute http or https URL",
				"YOUBUBL_S3_ENDPOINT: must be an absolute http or https URL",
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
