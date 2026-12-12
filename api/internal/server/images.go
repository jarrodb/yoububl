package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"image/png"
	"slices"
	"strings"
	"time"

	xdraw "golang.org/x/image/draw"

	"github.com/jarrodb/yoububl/api/internal/memes"
)

// imageWidths are the widths a meme image is served at besides the PNG:
// the feed and the meme page offer them as a srcset, Open Graph takes the
// largest.
var imageWidths = []int{480, 960, 1200}

const (
	jpegQuality = 85
	// widthTimeout bounds making one width, which runs apart from the
	// request that asked, since other requests wait on it.
	widthTimeout = 30 * time.Second
	// resizeBudget is how many widths one process makes at once. Each decodes
	// a whole PNG, so it bounds the memory they hold.
	resizeBudget = 2
)

func validWidth(w int) bool { return slices.Contains(imageWidths, w) }

// widthKey is where the JPEG of a PNG at width w is stored: beside it.
func widthKey(pngKey string, w int) string {
	return fmt.Sprintf("%s-w%d.jpg", strings.TrimSuffix(pngKey, ".png"), w)
}

// makeWidth stores the JPEG of the PNG at pngKey scaled to width w, never
// upscaled, for the meme shortID. Concurrent requests for the same width
// share one run. A meme deleted while the JPEG was being made would leave it
// behind, since its delete may have run before the Put: so the meme is read
// again after the Put, and the JPEG removed when the meme is gone or has
// another image. It returns memes.ErrNotFound then.
func (h *handlers) makeWidth(ctx context.Context, shortID, pngKey string, w int) error {
	dst := widthKey(pngKey, w)
	_, err, _ := h.widths.Do(dst, func() (any, error) {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), widthTimeout)
		defer cancel()
		// Wait for a slot, as long as the work's own deadline allows. The
		// context is the work's, not the request's: other requests wait on
		// this run, so one client leaving must not fail them.
		select {
		case h.resizes <- struct{}{}:
			defer func() { <-h.resizes }()
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		obj, err := h.objects.Get(ctx, pngKey)
		if err != nil {
			return nil, err
		}
		img, err := png.Decode(obj.Body)
		_ = obj.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("decode %s: %w", pngKey, err)
		}
		var buf bytes.Buffer
		if err := jpeg.Encode(&buf, scaleTo(img, w), &jpeg.Options{Quality: jpegQuality}); err != nil {
			return nil, fmt.Errorf("encode %s: %w", dst, err)
		}
		if err := h.objects.Put(ctx, dst, "image/jpeg", bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil {
			return nil, err
		}
		m, _, err := h.memes.GetForImage(ctx, shortID)
		if err == nil && m.ImageKey == pngKey {
			return nil, nil //nolint:nilnil // the group's value is unused
		}
		if err != nil && !errors.Is(err, memes.ErrNotFound) {
			return nil, err
		}
		if err := h.objects.Delete(ctx, dst); err != nil {
			h.log.ErrorContext(ctx, "delete resized image of a deleted meme", "error", err, "key", dst)
		}
		return nil, memes.ErrNotFound
	})
	return err
}

// scaleTo scales img to width w, or leaves its size when it is narrower.
func scaleTo(img image.Image, w int) *image.RGBA {
	b := img.Bounds()
	tw := min(w, b.Dx())
	th := max(1, (b.Dy()*tw+b.Dx()/2)/b.Dx())
	dst := image.NewRGBA(image.Rect(0, 0, tw, th))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), img, b, xdraw.Src, nil)
	return dst
}

// deleteImages removes stored meme images and their widths. It logs a
// failure and goes on: the memes are already gone, and a leftover object is
// reachable by no URL.
func (h *handlers) deleteImages(ctx context.Context, pngKeys ...string) {
	keys := make([]string, 0, len(pngKeys)*(1+len(imageWidths)))
	for _, k := range pngKeys {
		keys = append(keys, k)
		for _, w := range imageWidths {
			keys = append(keys, widthKey(k, w))
		}
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), widthTimeout)
	defer cancel()
	if err := h.objects.Delete(ctx, keys...); err != nil {
		h.log.ErrorContext(ctx, "delete meme images", "error", err, "objects", len(keys))
	}
}
