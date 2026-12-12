package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/spf13/cobra"

	"github.com/jarrodb/yoububl/api/internal/config"
	"github.com/jarrodb/yoububl/api/internal/db"
	"github.com/jarrodb/yoububl/api/internal/legibility"
	"github.com/jarrodb/yoububl/api/internal/logging"
	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/render"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/storage"
)

// seedManifest is manifest.json in a seed bundle. Image paths are relative
// to the bundle directory.
type seedManifest struct {
	Sources []struct {
		Ref       string `json:"ref"`
		Title     string `json:"title"`
		Artist    string `json:"artist"`
		Year      *int   `json:"year"`
		SourceURL string `json:"source_url"`
		Image     string `json:"image"`
		Thumb     string `json:"thumb"`
		Width     int    `json:"width"`
		Height    int    `json:"height"`
		Areas     []struct {
			Seed      [2]float64 `json:"seed"`
			Tolerance float64    `json:"tolerance"`
			Paper     string     `json:"paper"`
			Ink       string     `json:"ink"`
		} `json:"areas"`
		// Example memes: one text per area, in area order.
		Memes []struct {
			Ref   string   `json:"ref"`
			Texts []string `json:"texts"`
		} `json:"memes"`
	} `json:"sources"`
}

var seedRef = regexp.MustCompile(`^[A-Za-z0-9._-]{1,200}$`)

func newSeed() *cobra.Command {
	var prune bool
	cmd := &cobra.Command{
		Use:   "seed DIR",
		Short: "Import a seed bundle (manifest.json and images) as approved public domain panels",
		Long: "Uploads each panel's PNG and preview to the bucket and upserts the source and its areas by ref. " +
			"Running it again updates panels in place. --prune withdraws seeded panels the bundle no longer has.",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			log := logging.FromContext(ctx)
			dir := args[0]

			raw, err := os.ReadFile(filepath.Join(dir, "manifest.json")) //nolint:gosec // operator-supplied path
			if err != nil {
				return err
			}
			var m seedManifest
			if err := json.Unmarshal(raw, &m); err != nil {
				return fmt.Errorf("manifest: %w", err)
			}

			cfg, err := config.FromEnv()
			if err != nil {
				return err
			}
			pool, err := db.New(ctx, cfg.DatabaseURL)
			if err != nil {
				return fmt.Errorf("connect to database: %w", err)
			}
			defer pool.Close()
			if err := checkSchema(ctx, pool); err != nil {
				return err
			}
			store, err := storage.New(ctx, cfg.S3)
			if err != nil {
				return err
			}
			// Locally moto loses the bucket when it restarts; production
			// buckets come from OpenTofu and are never created here.
			if cfg.S3.Endpoint != "" {
				if err := store.EnsureBucket(ctx); err != nil {
					return err
				}
			}
			repo := sources.New(pool.Pool)
			memeRepo := memes.New(pool.Pool)
			// Non-nil: pgx sends a nil slice as NULL, and NOT (ref = ANY(NULL))
			// would prune nothing when no example qualifies.
			memeRefs := []string{}
			skipped := 0

			put := func(key, path, contentType string) error {
				f, err := os.Open(filepath.Join(dir, path)) //nolint:gosec // paths come from the operator's manifest
				if err != nil {
					return err
				}
				defer f.Close() //nolint:errcheck // read-only
				st, err := f.Stat()
				if err != nil {
					return err
				}
				return store.Put(ctx, key, contentType, f, st.Size())
			}

			for _, s := range m.Sources {
				if !seedRef.MatchString(s.Ref) {
					return fmt.Errorf("seed ref %q: letters, digits, dot, dash and underscore only", s.Ref)
				}
				// Keys carry a content hash: a changed image gets a new key, and
				// so a new URL, never new pixels under a cached one.
				imgSum, err := fileHash(filepath.Join(dir, s.Image))
				if err != nil {
					return fmt.Errorf("%s: %w", s.Ref, err)
				}
				seed := sources.Seed{
					Ref: s.Ref, Title: s.Title, Artist: s.Artist, CircaYear: s.Year, SourceURL: s.SourceURL,
					Width: s.Width, Height: s.Height,
					Keys: sources.Keys{Original: "originals/seed/" + s.Ref + "-" + imgSum + ".png"},
				}
				if err := put(seed.Keys.Original, s.Image, "image/png"); err != nil {
					return fmt.Errorf("%s: %w", s.Ref, err)
				}
				if s.Thumb != "" {
					thumbSum, err := fileHash(filepath.Join(dir, s.Thumb))
					if err != nil {
						return fmt.Errorf("%s: %w", s.Ref, err)
					}
					seed.Keys.Thumb = "thumbs/seed/" + s.Ref + "-" + thumbSum + ".jpg"
					if err := put(seed.Keys.Thumb, s.Thumb, "image/jpeg"); err != nil {
						return fmt.Errorf("%s: %w", s.Ref, err)
					}
				}
				for _, a := range s.Areas {
					a := a
					seed.Areas = append(seed.Areas, sources.Area{Seed: &a.Seed, Tolerance: a.Tolerance, Paper: &a.Paper, Ink: &a.Ink})
				}
				seeded, err := repo.UpsertSeed(ctx, seed)
				if err != nil {
					return err
				}
				for _, mm := range s.Memes {
					if !seedRef.MatchString(mm.Ref) {
						return fmt.Errorf("meme ref %q: letters, digits, dot, dash and underscore only", mm.Ref)
					}
					if len(mm.Texts) != len(s.Areas) {
						return fmt.Errorf("meme %s: %d texts for %d areas", mm.Ref, len(mm.Texts), len(s.Areas))
					}
					m, why, err := renderSeedMeme(ctx, store, filepath.Join(dir, s.Image), seeded, mm.Ref, mm.Texts, seed.Areas)
					if err != nil {
						return fmt.Errorf("meme %s: %w", mm.Ref, err)
					}
					if why != "" {
						log.WarnContext(ctx, "meme not legible, skipped", "meme", mm.Ref, "why", why)
						skipped++
						continue
					}
					if _, err := memeRepo.UpsertSeed(ctx, m); err != nil {
						return err
					}
					memeRefs = append(memeRefs, mm.Ref)
				}
			}
			pruned := int64(0)
			if prune {
				refs := make([]string, len(m.Sources)) // non-nil even when empty
				for i, s := range m.Sources {
					refs[i] = s.Ref
				}
				if pruned, err = repo.PruneSeeds(ctx, refs); err != nil {
					return err
				}
				if _, err := memeRepo.PruneSeeds(ctx, memeRefs); err != nil {
					return err
				}
			}
			log.InfoContext(ctx, "seeded", "sources", len(m.Sources), "memes", len(memeRefs), "illegible", skipped, "withdrawn", pruned)
			return nil
		},
	}
	cmd.Flags().BoolVar(&prune, "prune", false, "withdraw seeded panels that are not in this bundle")
	return cmd
}

// fileHash is the first 16 hex digits of the file's SHA-256.
func fileHash(path string) (string, error) {
	f, err := os.Open(path) //nolint:gosec // paths come from the operator's manifest
	if err != nil {
		return "", err
	}
	defer f.Close() //nolint:errcheck // read-only
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil))[:16], nil
}

// renderSeedMeme renders an example meme with the server's renderer and
// stores the PNG under a key that carries its content hash. A meme with an
// illegible bubble (legibility.Check) is not stored; why says which and why.
//
// The spec's source ID is the panel's short ID, as the browser builder
// passes it, so the same texts render to the same pixels in both.
func renderSeedMeme(ctx context.Context, store *storage.Store, imagePath string, src sources.Seeded,
	ref string, texts []string, areas []sources.Area,
) (memes.Seed, string, error) {
	f, err := os.Open(imagePath) //nolint:gosec // paths come from the operator's manifest
	if err != nil {
		return memes.Seed{}, "", err
	}
	img, err := png.Decode(f)
	_ = f.Close() // read-only
	if err != nil {
		return memes.Seed{}, "", err
	}
	spec := render.Spec{SourceID: src.ShortID}
	content := memes.Content{Version: memes.ContentVersion}
	for i, a := range areas {
		spec.Areas = append(spec.Areas, render.Area{Seed: *a.Seed, Tolerance: a.Tolerance, Text: texts[i]})
		content.Areas = append(content.Areas, memes.AreaText{AreaID: src.AreaIDs[i], Text: texts[i]})
	}
	res, err := render.Render(img, spec)
	if err != nil {
		return memes.Seed{}, "", err
	}
	for i, a := range res.Areas {
		if strings.TrimSpace(texts[i]) == "" {
			continue
		}
		if why := legibility.Check(a.CapHeight, img.Bounds().Dx(), a.Ink, a.Paper, a.Overflow); why != "" {
			return memes.Seed{}, fmt.Sprintf("bubble %d: %s", i+1, why), nil
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, res.Rendered); err != nil {
		return memes.Seed{}, "", err
	}
	sum := sha256.Sum256(buf.Bytes())
	key := "renders/seed/" + ref + "-" + render.Version + "-" + hex.EncodeToString(sum[:8]) + ".png"
	if err := store.Put(ctx, key, "image/png", bytes.NewReader(buf.Bytes()), int64(buf.Len())); err != nil {
		return memes.Seed{}, "", err
	}
	b := res.Rendered.Bounds()
	return memes.Seed{
		Ref: ref, SourceID: src.ID, Content: content, RenderVersion: render.Version,
		ImageKey: key, Width: b.Dx(), Height: b.Dy(),
	}, "", nil
}
