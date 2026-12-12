package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"html"
	"html/template"
	"io"
	"log/slog"
	"net/http"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"golang.org/x/sync/singleflight"

	"github.com/jarrodb/yoububl/api/internal/memes"
)

const (
	// sharePath is a meme's page. The routes send it to the API, which
	// answers with the web app's HTML and the meme's preview tags.
	sharePath = "/m/{id}"
	// indexFetchTimeout bounds one fetch of index.html.
	indexFetchTimeout = 5 * time.Second
	// maxIndexBytes bounds the index.html the API accepts.
	maxIndexBytes = 1 << 20
	// sharePageCache makes browsers and CDNs revalidate the share page: it
	// names the web app's hashed assets, which a deploy replaces.
	sharePageCache = "no-cache"
	// descriptionLimit is the most characters of a meme's text in its
	// description.
	descriptionLimit = 200
	// previewWidth is the width of the image the preview tags name.
	previewWidth = 1200
	siteName     = "yoububl"
)

// securityHeaders are the response headers of the web app's index.html that
// the share page repeats: they come from the web server's configuration (the
// CSP names the sign-in origin), so the API passes them on instead of
// keeping its own copy.
var securityHeaders = []string{
	"Content-Security-Policy", "Strict-Transport-Security", "X-Content-Type-Options",
	"X-Frame-Options", "Referrer-Policy", "Permissions-Policy",
}

type indexPage struct {
	html    []byte
	headers http.Header
	// etag and lastModified are the validators the next fetch sends back.
	etag, lastModified string
}

// indexCache holds the web app's index.html and revalidates it with a
// conditional GET on every use, so a deploy's new assets show on the next
// request; the body is reused when the web server answers 304. A fetch that
// fails serves the last good copy.
type indexCache struct {
	url    string
	client *http.Client
	log    *slog.Logger

	mu    sync.Mutex
	page  indexPage
	have  bool
	group singleflight.Group
}

func (c *indexCache) get(ctx context.Context) (indexPage, error) {
	v, err, _ := c.group.Do("index", func() (any, error) {
		c.mu.Lock()
		prev, have := c.page, c.have
		c.mu.Unlock()
		p, err := c.fetch(ctx, prev, have)
		if err != nil {
			return nil, err
		}
		c.mu.Lock()
		c.page, c.have = p, true
		c.mu.Unlock()
		return p, nil
	})
	if err == nil {
		return v.(indexPage), nil //nolint:forcetypeassert // the group's function returns an indexPage
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.have {
		c.log.WarnContext(ctx, "web index fetch failed, serving the last copy", "error", err)
		return c.page, nil
	}
	return indexPage{}, err
}

// fetch gets index.html, asking only for a newer copy than prev when there is one.
func (c *indexCache) fetch(ctx context.Context, prev indexPage, have bool) (indexPage, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), indexFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.url, http.NoBody)
	if err != nil {
		return indexPage{}, err
	}
	if have {
		if prev.etag != "" {
			req.Header.Set("If-None-Match", prev.etag)
		}
		if prev.lastModified != "" {
			req.Header.Set("If-Modified-Since", prev.lastModified)
		}
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return indexPage{}, fmt.Errorf("fetch %s: %w", c.url, err)
	}
	defer resp.Body.Close() //nolint:errcheck // read-only
	if resp.StatusCode == http.StatusNotModified && have {
		return prev, nil
	}
	if resp.StatusCode != http.StatusOK {
		return indexPage{}, fmt.Errorf("fetch %s: status %d", c.url, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxIndexBytes+1))
	if err != nil {
		return indexPage{}, fmt.Errorf("fetch %s: %w", c.url, err)
	}
	if len(body) > maxIndexBytes {
		return indexPage{}, fmt.Errorf("fetch %s: more than %d bytes", c.url, maxIndexBytes)
	}
	p := indexPage{html: body, headers: http.Header{}, etag: resp.Header.Get("ETag"), lastModified: resp.Header.Get("Last-Modified")}
	for _, k := range securityHeaders {
		if v := resp.Header.Values(k); len(v) > 0 {
			p.headers[http.CanonicalHeaderKey(k)] = v
		}
	}
	return p, nil
}

type sharePage struct {
	memes  MemeStore
	index  *indexCache
	public string
	log    *slog.Logger
}

func newSharePage(d Deps, store MemeStore) *sharePage {
	client := d.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: indexFetchTimeout}
	}
	return &sharePage{
		memes:  store,
		index:  &indexCache{url: d.WebOrigin + "/index.html", client: client, log: d.Log},
		public: d.PublicURL,
		log:    d.Log,
	}
}

// preview is what a share page adds to the web app's <head>.
type preview struct {
	Title       string
	Description string
	NoIndex     bool
	// Card is nil on the page of a meme that is not there.
	Card *card
}

type card struct {
	URL, Image, Alt, Description, Title string
	Width, Height                       int
	// Srcset is the whole imagesrcset attribute for the JPEG widths of the
	// meme, as the meme page offers them. It is built here, escaped, because
	// html/template treats imagesrcset as one URL and would percent-encode the
	// spaces between the candidates.
	Srcset template.HTMLAttr
}

// headTemplate's imagesizes must equal COLUMN_SIZES in web/src/api/saved.ts,
// or the browser fetches the image twice.
var headTemplate = template.Must(template.New("head").Parse(`<title>{{.Title}}</title>
{{if .Description}}<meta name="description" content="{{.Description}}">
{{end}}{{if .NoIndex}}<meta name="robots" content="noindex">
{{end}}{{with .Card}}<meta property="og:type" content="website">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.URL}}">
<meta property="og:image" content="{{.Image}}">
<meta property="og:image:width" content="{{.Width}}">
<meta property="og:image:height" content="{{.Height}}">
<meta property="og:image:alt" content="{{.Alt}}">
<meta name="twitter:card" content="summary_large_image">
<link rel="preload" as="image" fetchpriority="high" {{.Srcset}} imagesizes="(min-width: 752px) 720px, calc(100vw - 32px)">
{{end}}`))

var (
	existingTitle       = regexp.MustCompile(`(?is)<title\b[^>]*>.*?</title>\s*`)
	existingDescription = regexp.MustCompile(`(?is)<meta\s+name\s*=\s*["']description["'][^>]*>\s*`)
	headClose           = regexp.MustCompile(`(?i)</head\s*>`)
)

// inject puts fragment before the closing </head> of page, in place of the
// page's own title and description.
func inject(page, fragment []byte) []byte {
	page = existingTitle.ReplaceAll(page, nil)
	page = existingDescription.ReplaceAll(page, nil)
	loc := headClose.FindIndex(page)
	if loc == nil {
		return page
	}
	out := make([]byte, 0, len(page)+len(fragment))
	out = append(out, page[:loc[0]]...)
	out = append(out, fragment...)
	return append(out, page[loc[0]:]...)
}

func (s *sharePage) serve(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	index, err := s.index.get(ctx)
	if err != nil {
		s.log.ErrorContext(ctx, "share page: web index", "error", err)
		s.unavailable(w)
		return
	}
	id := chi.URLParam(r, "id")
	status := http.StatusOK
	var d memes.Detail
	if shortIDPattern.MatchString(id) {
		d, err = s.memes.GetDetail(ctx, id, nil)
	} else {
		err = memes.ErrNotFound
	}
	switch {
	case err == nil:
	case errors.Is(err, memes.ErrNotFound):
		status = http.StatusNotFound
	default:
		s.log.ErrorContext(ctx, "share page: meme", "error", err)
		s.unavailable(w)
		return
	}

	var buf bytes.Buffer
	if err := headTemplate.Execute(&buf, s.preview(d, status == http.StatusOK)); err != nil {
		s.log.ErrorContext(ctx, "share page: template", "error", err)
		s.unavailable(w)
		return
	}
	h := w.Header()
	for k, v := range index.headers {
		h[k] = v
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Set("Cache-Control", sharePageCache)
	w.WriteHeader(status)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(inject(index.html, buf.Bytes()))
}

func (s *sharePage) unavailable(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "This page is not available. Try again in a moment.", http.StatusServiceUnavailable)
}

func (s *sharePage) preview(d memes.Detail, found bool) preview {
	if !found {
		return preview{Title: "Not found · " + siteName, NoIndex: true}
	}
	title := "A meme · " + siteName
	if d.AuthorHandle != nil {
		title = "Meme by @" + *d.AuthorHandle + " · " + siteName
	}
	desc := truncateRunes(memeText(d.Content), descriptionLimit)
	if desc == "" {
		desc = credit(d.Source)
	}
	img := memeView(d.Meme).Image + "&w=" + fmt.Sprint(previewWidth)
	w := min(previewWidth, d.Width)
	return preview{
		Title:       title,
		Description: desc,
		NoIndex:     d.FeaturedAt == nil,
		Card: &card{
			Title: title, Description: desc, Alt: desc,
			URL:    s.public + "/m/" + d.ShortID,
			Image:  s.public + img,
			Width:  w,
			Height: max(1, (d.Height*w+d.Width/2)/d.Width),
			Srcset: template.HTMLAttr(`imagesrcset="` + html.EscapeString(srcset(memeView(d.Meme).Image, d.Width)) + `"`), //nolint:gosec // escaped here
		},
	}
}

var shortIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{8}$`)

// srcset lists the JPEG widths of the image at path (which carries ?v=),
// each described by its real width: min(w, width). Widths wider than the
// panel all describe the same image, so only the first is listed. It is the
// list the web app builds, so the preload and the page's <img> share a fetch.
func srcset(path string, width int) string {
	var parts []string
	seen := map[int]bool{}
	for _, w := range imageWidths {
		d := min(w, width)
		if seen[d] {
			continue
		}
		seen[d] = true
		parts = append(parts, fmt.Sprintf("%s&w=%d %dw", path, w, d))
	}
	return strings.Join(parts, ", ")
}

// memeText is the words on a meme: its balloons' texts, then its added
// bubbles', each on one line, joined by " / ".
func memeText(c memes.Content) string {
	var parts []string
	add := func(t string) {
		if t = strings.Join(strings.Fields(t), " "); t != "" {
			parts = append(parts, t)
		}
	}
	for _, a := range c.Areas {
		add(a.Text)
	}
	for _, a := range c.Added {
		add(a.Text)
	}
	return strings.Join(parts, " / ")
}

// credit names the panel a meme was made from.
func credit(s memes.SourceRef) string {
	out := s.Title
	if s.Artist != "" {
		out += ", " + s.Artist
	}
	if s.CircaYear != nil {
		out += fmt.Sprintf(" (%d)", *s.CircaYear)
	}
	return out
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}
