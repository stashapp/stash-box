package query

import (
	"math"
	"testing"

	sq "github.com/Masterminds/squirrel"
	"github.com/stretchr/testify/assert"
)

func TestPagination(t *testing.T) {
	tests := []struct {
		name       string
		page       int
		perPage    int
		wantLimit  int32
		wantOffset int32
	}{
		{"negative page defaults", -1, 25, 25, 0},
		{"zero page defaults", 0, 25, 25, 0},
		{"page one offset zero", 1, 40, 40, 0},
		{"page two offset", 2, 40, 40, 40},
		{"offset exceeds int32", math.MaxInt32, 100, 100, math.MaxInt32},
		{"negative per page defaults", 1, -1, 25, 0},
		{"zero per page defaults", 1, 0, 25, 0},
		{"per page at max", 1, 100, 100, 0},
		{"per page above max", 1, 101, 100, 0},
		{"per page far above max", 1, 1000, 100, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := Pagination(tt.page, tt.perPage)
			assert.Equal(t, tt.wantLimit, p.Limit)
			assert.Equal(t, tt.wantOffset, p.Offset)
		})
	}
}

func TestSearchPagination(t *testing.T) {
	tests := []struct {
		name                 string
		limit, page, perPage *int
		want                 PageParams
	}{
		{"defaults", nil, nil, nil, PageParams{Limit: 10}},
		{"nonpositive values", new(-1), new(-2), new(0), PageParams{Limit: 10}},
		{"legacy limit", new(15), new(2), nil, PageParams{Limit: 15, Offset: 15}},
		{"nonpositive per_page falls back to limit", new(20), nil, new(-1), PageParams{Limit: 20}},
		{"per_page takes precedence", new(500), new(3), new(12), PageParams{Limit: 12, Offset: 24}},
		{"maximum page size", nil, new(3), new(100), PageParams{Limit: 100, Offset: 200}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := SearchPagination(tt.limit, tt.page, tt.perPage)
			assert.NoError(t, err)
			assert.Equal(t, tt.want, got)
		})
	}

	_, err := SearchPagination(new(5), nil, new(101))
	assert.EqualError(t, err, "per_page must be at most 100")
	_, err = SearchPagination(new(101), nil, new(0))
	assert.EqualError(t, err, "limit must be at most 100")
}

func TestSearchLimit(t *testing.T) {
	for _, tt := range []struct {
		limit *int
		want  int
	}{{nil, 10}, {new(0), 0}, {new(42), 42}, {new(100), 100}} {
		got, err := SearchLimit(tt.limit)
		assert.NoError(t, err)
		assert.Equal(t, tt.want, got)
	}
	_, err := SearchLimit(new(101))
	assert.EqualError(t, err, "limit must be at most 100")
}

func TestApplyPaginationNormalizes(t *testing.T) {
	q := sq.Select("scenes.*").From("scenes")

	sql, _, err := ApplyPagination(q, 1, 500).ToSql()
	assert.NoError(t, err)
	assert.Contains(t, sql, "LIMIT 100")
	assert.Contains(t, sql, "OFFSET 0")

	sql, _, err = ApplyPagination(q, 2, 40).ToSql()
	assert.NoError(t, err)
	assert.Contains(t, sql, "LIMIT 40")
	assert.Contains(t, sql, "OFFSET 40")

	// Unset per_page defaults to 25.
	sql, _, err = ApplyPagination(q, 1, 0).ToSql()
	assert.NoError(t, err)
	assert.Contains(t, sql, "LIMIT 25")

	// Unset page defaults to 1 (offset 0).
	sql, _, err = ApplyPagination(q, 0, 40).ToSql()
	assert.NoError(t, err)
	assert.Contains(t, sql, "LIMIT 40")
	assert.Contains(t, sql, "OFFSET 0")
}
