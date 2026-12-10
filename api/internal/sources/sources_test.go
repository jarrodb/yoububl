package sources_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func seed(ref string, areas int) sources.Seed {
	year := 1922
	s := sources.Seed{
		Ref: ref, Title: "Mutt and Jeff " + ref, Artist: "Bud Fisher", CircaYear: &year,
		SourceURL: "https://commons.wikimedia.org/wiki/File:x.jpg", Width: 640, Height: 480,
		Keys: sources.Keys{Original: "originals/seed/" + ref + ".png", Thumb: "thumbs/seed/" + ref + ".jpg"},
	}
	for i := range areas {
		paper, ink := "#fdfcf8", "#1a1a1a"
		s.Areas = append(s.Areas, sources.Area{Seed: &[2]float64{0.1 * float64(i+1), 0.2}, Tolerance: 8, Paper: &paper, Ink: &ink})
	}
	return s
}

func TestUpsertSeedIsIdempotent(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := sources.New(testdb.New(t).Pool)

	first, err := repo.UpsertSeed(ctx, seed("a", 2))
	require.NoError(t, err)
	again, err := repo.UpsertSeed(ctx, seed("a", 3))
	require.NoError(t, err)
	assert.Equal(t, first.ID, again.ID, "a second import updates the same source")
	assert.Equal(t, first.ShortID, again.ShortID, "and keeps its public ID")
	assert.Regexp(t, `^[A-Za-z0-9_-]{8}$`, again.ShortID)
	assert.Len(t, again.AreaIDs, 3)

	got, err := repo.Get(ctx, again.ShortID)
	require.NoError(t, err)
	assert.Equal(t, "Mutt and Jeff a", got.Title)
	require.Len(t, got.Areas, 3, "areas are replaced, not appended")
	for i, a := range got.Areas {
		assert.Equal(t, i, a.Order)
		assert.Equal(t, "speech", a.Kind)
		require.NotNil(t, a.Seed)
		assert.InDelta(t, 0.1*float64(i+1), a.Seed[0], 1e-9)
	}

	assert.Equal(t, again.ShortID, got.ShortID)
	keys, err := repo.Keys(ctx, again.ShortID)
	require.NoError(t, err)
	assert.Equal(t, sources.Keys{Original: "originals/seed/a.png", Thumb: "thumbs/seed/a.jpg"}, keys)
}

func TestGetUnknown(t *testing.T) {
	t.Parallel()
	repo := sources.New(testdb.New(t).Pool)
	_, err := repo.Get(context.Background(), "nOsUcH00")
	require.ErrorIs(t, err, sources.ErrNotFound)
	_, err = repo.Keys(context.Background(), "nOsUcH00")
	require.ErrorIs(t, err, sources.ErrNotFound)
}

func TestListPages(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := sources.New(testdb.New(t).Pool)
	for _, ref := range []string{"a", "b", "c", "d", "e"} {
		_, err := repo.UpsertSeed(ctx, seed(ref, 1))
		require.NoError(t, err)
	}

	var titles []string
	cursor := ""
	pages := 0
	for {
		page, err := repo.List(ctx, cursor, 2)
		require.NoError(t, err)
		pages++
		for _, s := range page.Items {
			titles = append(titles, s.Title)
			assert.Len(t, s.Areas, 1)
		}
		if page.Next == "" {
			break
		}
		cursor = page.Next
	}
	assert.Equal(t, 3, pages)
	assert.Equal(t, []string{"Mutt and Jeff e", "Mutt and Jeff d", "Mutt and Jeff c", "Mutt and Jeff b", "Mutt and Jeff a"}, titles,
		"newest first, every source once")
}

func TestListBadCursor(t *testing.T) {
	t.Parallel()
	repo := sources.New(testdb.New(t).Pool)
	for _, c := range []string{"not base64!", "e30", "bnVsbA"} {
		_, err := repo.List(context.Background(), c, 10)
		require.ErrorIs(t, err, sources.ErrBadCursor, c)
	}
}

func TestPruneSeeds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repo := sources.New(testdb.New(t).Pool)
	ids := map[string]string{}
	for _, ref := range []string{"a", "b", "c"} {
		s, err := repo.UpsertSeed(ctx, seed(ref, 1))
		require.NoError(t, err)
		ids[ref] = s.ShortID
	}

	n, err := repo.PruneSeeds(ctx, []string{"a", "c"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	_, err = repo.Get(ctx, ids["b"])
	require.ErrorIs(t, err, sources.ErrNotFound, "a pruned panel leaves the library")
	_, err = repo.Get(ctx, ids["a"])
	require.NoError(t, err)

	// Seeding b again does not bring it back by itself: withdrawal is a
	// decision, and UpsertSeed leaves status alone.
	_, err = repo.UpsertSeed(ctx, seed("b", 1))
	require.NoError(t, err)
	_, err = repo.Get(ctx, ids["b"])
	require.ErrorIs(t, err, sources.ErrNotFound)
}
