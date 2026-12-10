// Package config reads the process configuration from YOUBUBL_* variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strings"
)

// Prefix starts every variable name the binary reads.
const Prefix = "YOUBUBL_"

// EnvLogLevel is read before Config is, so every command logs at the
// requested level, including those that need no other setting.
const EnvLogLevel = Prefix + "LOG_LEVEL"

// DefaultHTTPAddr is where `yoububl serve` listens when YOUBUBL_HTTP_ADDR
// is unset.
const DefaultHTTPAddr = ":8080"

// Config holds the settings `serve`, `work` and `migrate` read. Only
// DatabaseURL is required by Load; `serve` also requires Auth (Auth.Require).
type Config struct {
	DatabaseURL string
	HTTPAddr    string
	LogLevel    string
	Auth        Auth
	S3          S3
	// WasmDir holds the renderer's WebAssembly build the API serves to
	// browsers (render.wasm, wasm_exec.js). The image sets it; empty
	// serves neither.
	WasmDir string
}

// Auth is the token verification setting.
type Auth struct {
	Issuer   string
	Audience string
}

// Require reports an unset issuer or audience. `serve` calls it: the API
// verifies every token it is sent, so it does not start without them. The
// issuer is the token's iss exactly, trailing slash included.
func (a Auth) Require() error {
	var errs []error
	if a.Issuer == "" {
		errs = append(errs, fmt.Errorf("%sAUTH_ISSUER is required", Prefix))
	}
	if a.Audience == "" {
		errs = append(errs, fmt.Errorf("%sAUTH_AUDIENCE is required", Prefix))
	}
	return errors.Join(errs...)
}

// S3 is the image bucket. The AWS SDK reads AWS_REGION and credentials
// itself.
type S3 struct {
	Bucket string
	// Endpoint overrides the AWS endpoint: moto locally, empty in production.
	Endpoint string
}

// Getenv looks up one variable; os.LookupEnv in production.
type Getenv func(string) (string, bool)

// FromEnv reads Config from the process environment.
func FromEnv() (*Config, error) {
	return Load(os.LookupEnv)
}

// Load reads and validates Config through getenv. Every invalid or missing
// variable is reported in one joined error.
func Load(getenv Getenv) (*Config, error) {
	get := func(name string) string {
		v, _ := getenv(Prefix + name)
		return strings.TrimSpace(v)
	}
	httpAddr := get("HTTP_ADDR")
	if httpAddr == "" {
		httpAddr = DefaultHTTPAddr
	}
	c := &Config{
		DatabaseURL: get("DATABASE_URL"),
		HTTPAddr:    httpAddr,
		LogLevel:    get("LOG_LEVEL"),
		Auth:        Auth{Issuer: get("AUTH_ISSUER"), Audience: get("AUTH_AUDIENCE")},
		S3:          S3{Bucket: get("S3_BUCKET"), Endpoint: get("S3_ENDPOINT")},
		WasmDir:     get("WASM_DIR"),
	}

	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, fmt.Errorf("%sDATABASE_URL is required", Prefix))
	}
	if c.LogLevel != "" {
		var lvl slog.Level
		if err := lvl.UnmarshalText([]byte(c.LogLevel)); err != nil {
			errs = append(errs, fmt.Errorf("%sLOG_LEVEL: %w", Prefix, err))
		}
	}
	for _, u := range []struct{ name, val string }{
		{"AUTH_ISSUER", c.Auth.Issuer},
		{"S3_ENDPOINT", c.S3.Endpoint},
	} {
		if err := absoluteURL(u.val); err != nil {
			errs = append(errs, fmt.Errorf("%s%s: %w", Prefix, u.name, err))
		}
	}
	return c, errors.Join(errs...)
}

// absoluteURL accepts an empty value and an absolute http or https URL.
func absoluteURL(s string) error {
	if s == "" {
		return nil
	}
	u, err := url.Parse(s)
	if err != nil {
		return err
	}
	if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("must be an absolute http or https URL")
	}
	return nil
}
