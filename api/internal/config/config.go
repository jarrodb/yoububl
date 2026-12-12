// Package config reads the process configuration from YOUBUBL_* variables.
package config

import (
	"encoding/base64"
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
// DatabaseURL is required by Load; `serve` also requires Auth (Auth.Require)
// and Share (Share.Require).
type Config struct {
	DatabaseURL string
	HTTPAddr    string
	LogLevel    string
	Auth        Auth
	S3          S3
	Share       Share
	Images      Images
	Cloudflare  Cloudflare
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

// Share is what the share page (/m/{id}) needs.
type Share struct {
	// WebOrigin is where the API fetches the web app's index.html from; in
	// the cluster the web service, not the public host.
	WebOrigin string
	// PublicURL is the site's public origin: the base of the absolute URLs in
	// a share page's Open Graph tags.
	PublicURL string
}

// Require reports an unset web origin or public URL. `serve` calls it.
func (s Share) Require() error {
	var errs []error
	if s.WebOrigin == "" {
		errs = append(errs, fmt.Errorf("%sWEB_ORIGIN is required", Prefix))
	}
	if s.PublicURL == "" {
		errs = append(errs, fmt.Errorf("%sPUBLIC_URL is required", Prefix))
	}
	return errors.Join(errs...)
}

// Cloudflare is the CDN whose cache a hidden meme is dropped from. Both
// settings or neither: with neither, nothing is purged.
type Cloudflare struct {
	ZoneID   string
	APIToken string
}

// Enabled reports whether purging is configured.
func (c Cloudflare) Enabled() bool { return c.ZoneID != "" && c.APIToken != "" }

// MinSigningKeyBytes is the shortest key that signs image URLs.
const MinSigningKeyBytes = 32

// Images is what signs the URLs of board meme images.
type Images struct {
	// SigningKey is the HMAC key, decoded from base64. Every replica shares it.
	SigningKey []byte
}

// Require reports an unset signing key. `serve` calls it.
func (i Images) Require() error {
	if len(i.SigningKey) == 0 {
		return fmt.Errorf("%sIMAGE_SIGNING_KEY is required", Prefix)
	}
	return nil
}

// decodeSigningKey reads a base64 key of at least MinSigningKeyBytes. Its
// errors never carry the key.
func decodeSigningKey(s string) ([]byte, error) {
	var key []byte
	var err error
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if key, err = enc.DecodeString(s); err == nil {
			break
		}
	}
	if err != nil {
		return nil, errors.New("must be base64")
	}
	if len(key) < MinSigningKeyBytes {
		return nil, fmt.Errorf("must decode to at least %d bytes", MinSigningKeyBytes)
	}
	return key, nil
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
		Share:       Share{WebOrigin: strings.TrimRight(get("WEB_ORIGIN"), "/"), PublicURL: strings.TrimRight(get("PUBLIC_URL"), "/")},
		WasmDir:     get("WASM_DIR"),
	}

	c.Cloudflare = Cloudflare{ZoneID: get("CLOUDFLARE_ZONE_ID"), APIToken: get("CLOUDFLARE_API_TOKEN")}

	var errs []error
	if (c.Cloudflare.ZoneID == "") != (c.Cloudflare.APIToken == "") {
		errs = append(errs, fmt.Errorf("%sCLOUDFLARE_ZONE_ID and %sCLOUDFLARE_API_TOKEN go together", Prefix, Prefix))
	}
	if raw := get("IMAGE_SIGNING_KEY"); raw != "" {
		key, err := decodeSigningKey(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("%sIMAGE_SIGNING_KEY: %w", Prefix, err))
		}
		c.Images.SigningKey = key
	}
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
		{"WEB_ORIGIN", c.Share.WebOrigin},
		{"PUBLIC_URL", c.Share.PublicURL},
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
