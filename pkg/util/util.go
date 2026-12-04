package util

import (
	"bytes"
	"fmt"
	"maps"
	"net/url"
	"slices"

	"github.com/google/uuid"
)

// Dedupe returns a copy of arr with duplicate entries removed, preserving the order
// of first occurrence.
func Dedupe[T comparable](arr []T) []T {
	seen := make(map[T]struct{}, len(arr))
	out := make([]T, 0, len(arr))
	for _, v := range arr {
		if _, ok := seen[v]; ok {
			continue
		}
		seen[v] = struct{}{}
		out = append(out, v)
	}
	return out
}

// AddSortedIndexedParams adds values to query as name[0], name[1], ... in
// sorted order. url.Values.Encode sorts by key name only, so a caller whose
// encoded query doubles as a cache key needs the values themselves in a
// stable order. The input slice is not modified.
func AddSortedIndexedParams(query url.Values, name string, values []string) {
	for i, value := range slices.Sorted(slices.Values(values)) {
		query.Add(fmt.Sprintf("%s[%d]", name, i), value)
	}
}

// AddSortedIndexedUUIDs adds the keys of uuids to query as name[0], name[1],
// ... in sorted order. Sorting the raw bytes gives the same order as sorting
// the lowercase-hex string form, so the encoding matches
// AddSortedIndexedParams over the same UUIDs as strings.
func AddSortedIndexedUUIDs[T any](query url.Values, name string, uuids map[uuid.UUID]T) {
	sorted := slices.SortedFunc(maps.Keys(uuids), func(a, b uuid.UUID) int {
		return bytes.Compare(a[:], b[:])
	})
	for i, id := range sorted {
		query.Add(fmt.Sprintf("%s[%d]", name, i), id.String())
	}
}

// DropEmpty returns a copy of arr without its empty strings. A dashboard variable
// that resolves to an empty string reaches the backend as "", and the form encoder
// writes that as an empty query parameter, which historian >= 8.2 rejects with 400
// 'empty value is not allowed'. Returns nil when nothing is left, so the encoder
// omits the parameter entirely.
func DropEmpty(arr []string) []string {
	out := make([]string, 0, len(arr))
	for _, v := range arr {
		if v != "" {
			out = append(out, v)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// Model is an interface for objects with a UUID field
type Model interface {
	// GetUUID returns the UUID of the object
	GetUUID() uuid.UUID
}

// ByUUID converts a slice of objects with a UUID field to a map with the UUID as key
func ByUUID[T Model](arr []T) map[uuid.UUID]T {
	return ByFunc(arr, func(obj T) (uuid.UUID, bool) {
		return obj.GetUUID(), true
	})
}

// ByFunc converts a slice of objects to a map, using the provided key selector
func ByFunc[T any, K comparable](arr []T, keySelector func(T) (K, bool)) map[K]T {
	m := make(map[K]T)
	for _, obj := range arr {
		if key, ok := keySelector(obj); ok {
			m[key] = obj
		}
	}
	return m
}
