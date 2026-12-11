package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"strconv"
	"time"
)

const (
	// signedURLTTL is how long a signed image URL lasts, before rounding up
	// to the next minute.
	signedURLTTL = 10 * time.Minute
	// minSigningKey is the shortest key New accepts, in bytes.
	minSigningKey = 32
)

// imageSigner signs the image URLs of board memes. A browser cannot send a
// bearer token with an <img>, so the URL carries its own access: an expiry and
// an HMAC of the meme, its image version and that expiry. Every replica holds
// the same key.
type imageSigner struct {
	key []byte
	now func() time.Time
}

// expiry is the URL expiry in Unix seconds: signedURLTTL from now, rounded up
// to the next minute, so the URLs of one list agree.
func (s imageSigner) expiry() int64 {
	t := s.now().Add(signedURLTTL)
	e := t.Truncate(time.Minute)
	if e.Before(t) {
		e = e.Add(time.Minute)
	}
	return e.Unix()
}

func (s imageSigner) sign(shortID, version string, exp int64) string {
	mac := hmac.New(sha256.New, s.key)
	_, _ = mac.Write([]byte(shortID + "|" + version + "|" + strconv.FormatInt(exp, 10)))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

// query is the query string of a signed image URL for the meme's current
// image version.
func (s imageSigner) query(shortID, version string) string {
	exp := s.expiry()
	return "v=" + version + "&exp=" + strconv.FormatInt(exp, 10) + "&sig=" + s.sign(shortID, version, exp)
}

// valid reports whether sig signs the meme and version for an expiry that has
// not passed.
func (s imageSigner) valid(shortID, version string, exp int64, sig string) bool {
	if exp <= s.now().Unix() {
		return false
	}
	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}
	want, err := base64.RawURLEncoding.DecodeString(s.sign(shortID, version, exp))
	if err != nil {
		return false
	}
	return hmac.Equal(got, want)
}
