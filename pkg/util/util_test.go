package util_test

import (
	"net/url"
	"testing"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/util"
	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeModel struct {
	UUID uuid.UUID
	Name string
}

func (f fakeModel) GetUUID() uuid.UUID { return f.UUID }

func TestDropEmpty(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		arr  []string
		want []string
	}{
		{name: "nil stays nil", arr: nil, want: nil},
		{name: "only empty strings", arr: []string{"", ""}, want: nil},
		{name: "keeps the non-empty entries in order", arr: []string{"open", "", "processed"}, want: []string{"open", "processed"}},
		{name: "leaves a filled slice untouched", arr: []string{"open", "processed"}, want: []string{"open", "processed"}},
	}

	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, util.DropEmpty(tt.arr))
		})
	}
}

func TestDedupe(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		in   []string
		want []string
	}{
		{"empty stays empty", []string{}, []string{}},
		{"distinct stays the same", []string{"a", "b", "c"}, []string{"a", "b", "c"}},
		{"adjacent duplicates collapse", []string{"a", "a", "b"}, []string{"a", "b"}},
		{"non-adjacent duplicates collapse and preserve first-seen order", []string{"a", "b", "a", "c", "b"}, []string{"a", "b", "c"}},
		{"all duplicates collapse to single element", []string{"x", "x", "x"}, []string{"x"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, util.Dedupe(tt.in))
		})
	}

	t.Run("does not mutate the input slice", func(t *testing.T) {
		t.Parallel()
		in := []string{"a", "a", "b"}
		_ = util.Dedupe(in)
		assert.Equal(t, []string{"a", "a", "b"}, in)
	})
}

func TestByUUID(t *testing.T) {
	t.Parallel()

	u1 := uuid.MustParse("11111111-1111-1111-1111-111111111111")
	u2 := uuid.MustParse("22222222-2222-2222-2222-222222222222")
	m1 := fakeModel{UUID: u1, Name: "first"}
	m2 := fakeModel{UUID: u2, Name: "second"}

	got := util.ByUUID([]fakeModel{m1, m2})

	require.Len(t, got, 2)
	assert.Equal(t, m1, got[u1])
	assert.Equal(t, m2, got[u2])
}

func TestByUUIDEmpty(t *testing.T) {
	t.Parallel()

	got := util.ByUUID([]fakeModel{})
	assert.Empty(t, got)
	assert.NotNil(t, got, "ByUUID should return a non-nil map even when empty")
}

func TestByFunc(t *testing.T) {
	t.Parallel()

	t.Run("indexes by selector key", func(t *testing.T) {
		t.Parallel()
		in := []fakeModel{
			{Name: "alpha"},
			{Name: "beta"},
		}

		got := util.ByFunc(in, func(m fakeModel) (string, bool) { return m.Name, true })

		require.Len(t, got, 2)
		assert.Equal(t, "alpha", got["alpha"].Name)
		assert.Equal(t, "beta", got["beta"].Name)
	})

	t.Run("skips entries where the selector returns ok=false", func(t *testing.T) {
		t.Parallel()
		in := []fakeModel{
			{Name: "keep"},
			{Name: "drop"},
		}

		got := util.ByFunc(in, func(m fakeModel) (string, bool) { return m.Name, m.Name != "drop" })

		require.Len(t, got, 1)
		_, present := got["drop"]
		assert.False(t, present)
	})

	t.Run("later duplicates overwrite earlier entries", func(t *testing.T) {
		t.Parallel()
		in := []fakeModel{
			{Name: "key", UUID: uuid.MustParse("00000000-0000-0000-0000-000000000001")},
			{Name: "key", UUID: uuid.MustParse("00000000-0000-0000-0000-000000000002")},
		}

		got := util.ByFunc(in, func(m fakeModel) (string, bool) { return m.Name, true })

		require.Len(t, got, 1)
		assert.Equal(t, "00000000-0000-0000-0000-000000000002", got["key"].UUID.String())
	})
}

// url.Values.Encode sorts by key name only, so the values of an indexed
// parameter have to go in sorted for the encoded query to be stable.
func TestAddSortedIndexedParams(t *testing.T) {
	t.Parallel()

	first := url.Values{}
	util.AddSortedIndexedParams(first, "AssetUUIDs", []string{"b", "a", "c"})
	second := url.Values{}
	util.AddSortedIndexedParams(second, "AssetUUIDs", []string{"c", "b", "a"})

	assert.Equal(t, first.Encode(), second.Encode(), "permutations of one set must encode identically")
	assert.Equal(t, "AssetUUIDs%5B0%5D=a&AssetUUIDs%5B1%5D=b&AssetUUIDs%5B2%5D=c", first.Encode())

	input := []string{"b", "a"}
	util.AddSortedIndexedParams(url.Values{}, "UUIDs", input)
	assert.Equal(t, []string{"b", "a"}, input, "the input slice must not be modified")
}

func TestAddSortedIndexedUUIDs(t *testing.T) {
	t.Parallel()

	uuids := map[uuid.UUID]struct{}{
		uuid.MustParse("cccccccc-0000-0000-0000-000000000000"): {},
		uuid.MustParse("aaaaaaaa-0000-0000-0000-000000000000"): {},
		uuid.MustParse("bbbbbbbb-0000-0000-0000-000000000000"): {},
	}
	query := url.Values{}
	util.AddSortedIndexedUUIDs(query, "AssetUUIDs", uuids)

	assert.Equal(t, "aaaaaaaa-0000-0000-0000-000000000000", query.Get("AssetUUIDs[0]"))
	assert.Equal(t, "bbbbbbbb-0000-0000-0000-000000000000", query.Get("AssetUUIDs[1]"))
	assert.Equal(t, "cccccccc-0000-0000-0000-000000000000", query.Get("AssetUUIDs[2]"))
}
