package memes

import (
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestWithMemesDropsARowWhoseMemeWasDeleted(t *testing.T) {
	t.Parallel()
	type row struct {
		id   int
		meme uuid.UUID
		got  Detail
	}
	kept, gone := uuid.New(), uuid.New()
	rows := []row{{id: 1, meme: kept}, {id: 2, meme: gone}, {id: 3, meme: kept}}
	details := map[uuid.UUID]Detail{kept: {Status: StatusHidden}}

	items := withMemes(rows, func(r row) uuid.UUID { return r.meme }, details,
		func(r *row, d Detail) { r.got = d }, func(r row) row { return r })

	assert.Equal(t, []int{1, 3}, []int{items[0].id, items[1].id}, "the row of the deleted meme is not shown")
	assert.Len(t, items, 2)
	for _, it := range items {
		assert.Equal(t, StatusHidden, it.got.Status, "and the others carry their meme")
	}
	assert.Empty(t, withMemes(rows, func(r row) uuid.UUID { return r.meme }, nil, func(*row, Detail) {}, func(r row) row { return r }))
}
