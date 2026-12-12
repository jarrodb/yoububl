package memes_test

import (
	"context"
	"os"
	"slices"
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

	page, err := repo.List(ctx, nil, "", 1)
	require.NoError(t, err)
	require.Len(t, page.Items, 1)
	assert.NotEmpty(t, page.Next)
	rest, err := repo.List(ctx, nil, page.Next, 10)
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
	page, err = repo.List(ctx, nil, "", 10)
	require.NoError(t, err)
	assert.Empty(t, page.Items)
}

func TestBadCursor(t *testing.T) {
	t.Parallel()
	_, err := memes.New(testdb.New(t).Pool).List(context.Background(), nil, "%%%", 10)
	require.ErrorIs(t, err, memes.ErrBadCursor)
}

func TestListMix(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	pool := testdb.New(t).Pool
	srcRepo, repo := sources.New(pool), memes.New(pool)
	src, err := srcRepo.UpsertSeed(ctx, sources.Seed{
		Ref: "p", Title: "t", Width: 400, Height: 300, Keys: sources.Keys{Original: "o.png"},
		Areas: []sources.Area{{Seed: &[2]float64{0.5, 0.5}, Tolerance: 8}},
	})
	require.NoError(t, err)
	want := map[string]bool{}
	for i := range 9 {
		ref := string(rune('a' + i))
		short, err := repo.UpsertSeed(ctx, memes.Seed{
			Ref: ref, SourceID: src.ID, RenderVersion: "v", ImageKey: ref + ".png", Width: 1, Height: 1,
			Content: memes.Content{Version: 1, Areas: []memes.AreaText{{AreaID: src.AreaIDs[0], Text: ref}}},
		})
		require.NoError(t, err)
		want[short] = true
	}

	order := func(seed int64) []string {
		var out []string
		cursor := ""
		for {
			page, err := repo.ListMix(ctx, nil, seed, cursor, 4)
			require.NoError(t, err)
			for _, m := range page.Items {
				out = append(out, m.ShortID)
			}
			if page.Next == "" {
				return out
			}
			cursor = page.Next
		}
	}
	a := order(42)
	require.Len(t, a, 9, "paging visits every meme once")
	got := map[string]bool{}
	for _, id := range a {
		got[id] = true
	}
	assert.Equal(t, want, got)
	assert.Equal(t, a, order(42), "a seed gives the same order")

	// A meme published mid-scroll does not reshuffle the pages already
	// handed out: the rest of the walk still visits each earlier meme once.
	first, err := repo.ListMix(ctx, nil, 42, "", 4)
	require.NoError(t, err)
	_, err = repo.UpsertSeed(ctx, memes.Seed{
		Ref: "late", SourceID: src.ID, RenderVersion: "v", ImageKey: "late.png", Width: 1, Height: 1,
		Content: memes.Content{Version: 1, Areas: []memes.AreaText{{AreaID: src.AreaIDs[0], Text: "late"}}},
	})
	require.NoError(t, err)
	seen := map[string]bool{}
	for _, m := range first.Items {
		seen[m.ShortID] = true
	}
	for cursor := first.Next; cursor != ""; {
		page, err := repo.ListMix(ctx, nil, 42, cursor, 4)
		require.NoError(t, err)
		for _, m := range page.Items {
			assert.False(t, seen[m.ShortID], "meme repeated after a mid-scroll publish")
			seen[m.ShortID] = true
		}
		cursor = page.Next
	}
	for id := range want {
		assert.True(t, seen[id], "meme skipped after a mid-scroll publish")
	}

	differs := false
	for seed := int64(1); seed < 10 && !differs; seed++ {
		differs = !slices.Equal(a, order(seed))
	}
	assert.True(t, differs, "another seed gives another order")

	_, err = repo.ListMix(ctx, nil, 1, "%%%", 4)
	require.ErrorIs(t, err, memes.ErrBadCursor)
}
