package memes_test

import (
	"context"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/jarrodb/yoububl/api/internal/memes"
	"github.com/jarrodb/yoububl/api/internal/sources"
	"github.com/jarrodb/yoububl/api/internal/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func TestSeedListGetPrune(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.New(t).Pool
	srcRepo, repo := sources.New(pool), memes.New(pool)

	year := 1922
	src, err := srcRepo.UpsertSeed(ctx, sources.Seed{
		Ref: "p", Title: "Mutt and Jeff", Artist: "Bud Fisher", CircaYear: &year, Width: 400, Height: 300,
		Keys:  sources.Keys{Original: "originals/seed/p.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.5, 0.2}, Tolerance: 8}},
	})
	require.NoError(t, err)

	seed := func(ref, text string) memes.Seed {
		return memes.Seed{
			Ref: ref, SourceID: src.ID, RenderVersion: "0.1.1", ImageKey: "renders/seed/" + ref + ".png", Width: 400, Height: 300,
			Content: memes.Content{Version: memes.ContentVersion, Areas: []memes.AreaText{{AreaID: src.AreaIDs[0], Text: text}}},
		}
	}
	a, err := repo.UpsertSeed(ctx, seed("m1", "first"))
	require.NoError(t, err)
	again, err := repo.UpsertSeed(ctx, seed("m1", "edited"))
	require.NoError(t, err)
	assert.Equal(t, a, again, "a re-import keeps the short ID")
	_, err = repo.UpsertSeed(ctx, seed("m2", "second"))
	require.NoError(t, err)

	page, err := repo.List(ctx, "", 1)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.NotEmpty(t, page.Next)
	rest, err := repo.List(ctx, page.Next, 10)
	require.NoError(t, err)
	require.Len(t, rest.Items, 1)
	assert.Empty(t, rest.Next)
	assert.NotEqual(t, page.Items[0].ShortID, rest.Items[0].ShortID)

	got, err := repo.Get(ctx, a)
	require.NoError(t, err)
	assert.Equal(t, src.ShortID, got.Source.ShortID)
	assert.Equal(t, "Bud Fisher", got.Source.Artist)

	n, err := repo.PruneSeeds(ctx, []string{"m2"})
	require.NoError(t, err)
	assert.Equal(t, int64(1), n)
	_, err = repo.Get(ctx, a)
	require.ErrorIs(t, err, memes.ErrNotFound)

	// A withdrawn panel takes its memes out of Funnies too.
	_, err = srcRepo.PruneSeeds(ctx, []string{})
	require.NoError(t, err)
	page, err = repo.List(ctx, "", 10)
	require.NoError(t, err)
	assert.Empty(t, page.Items)
}

func TestBadCursor(t *testing.T) {
	t.Parallel()
	_, err := memes.New(testdb.New(t).Pool).List(context.Background(), "%%%", 10)
	require.ErrorIs(t, err, memes.ErrBadCursor)
}
