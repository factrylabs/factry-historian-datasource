package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/api"
	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var lastKnownStart = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

type lastKnownRow struct {
	offset time.Duration // from lastKnownStart
	value  *float64
}

func lastKnownFrame(rows ...lastKnownRow) *data.Frame {
	frame := measurementFrame("m-a", 0)
	for _, row := range rows {
		frame.AppendRow(lastKnownStart.Add(row.offset), row.value)
	}
	return frame
}

func lastKnownRows(t *testing.T, frame *data.Frame) []lastKnownRow {
	t.Helper()
	rows := make([]lastKnownRow, 0, frame.Rows())
	for i := range frame.Rows() {
		timestamp, ok := frame.Fields[0].At(i).(time.Time)
		require.True(t, ok)
		value, ok := frame.Fields[1].At(i).(*float64)
		require.True(t, ok)
		rows = append(rows, lastKnownRow{offset: timestamp.Sub(lastKnownStart), value: value})
	}
	return rows
}

// lastKnownHistorian answers a query with a boundary type through boundary. The
// separate last queries get a point at -2h, and the main query gets inRange, by
// default a point at +10m.
func lastKnownHistorian(t *testing.T, version string, boundary func(w http.ResponseWriter), inRange ...lastKnownRow) (ds *HistorianDataSource, received func() []schemas.Query) {
	t.Helper()
	if len(inRange) == 0 {
		inRange = []lastKnownRow{{10 * time.Minute, new(2.0)}}
	}
	mu := sync.Mutex{}
	queries := []schemas.Query{}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, schemas.HistorianInfo{Version: version})
	})
	mux.HandleFunc("POST /api/timeseries/query", func(w http.ResponseWriter, r *http.Request) {
		query := schemas.Query{}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&query))
		mu.Lock()
		queries = append(queries, query)
		mu.Unlock()

		switch {
		case query.BoundaryType != "":
			boundary(w)
		case query.Start.Before(lastKnownStart):
			writeArrowResponse(t, w, data.Frames{lastKnownFrame(lastKnownRow{-2 * time.Hour, new(7.0)})})
		default:
			writeArrowResponse(t, w, data.Frames{lastKnownFrame(inRange...)})
		}
	})

	return newFakeHistorianDataSource(t, mux), func() []schemas.Query {
		mu.Lock()
		defer mu.Unlock()
		return queries
	}
}

func answerRows(t *testing.T, rows ...lastKnownRow) func(w http.ResponseWriter) {
	t.Helper()
	return func(w http.ResponseWriter) {
		writeArrowResponse(t, w, data.Frames{lastKnownFrame(rows...)})
	}
}

func answerStatus(status int) func(w http.ResponseWriter) {
	return func(w http.ResponseWriter) { w.WriteHeader(status) }
}

func queryLastKnown(ds *HistorianDataSource, options schemas.MeasurementQueryOptions) (data.Frames, error) {
	return ds.handleMeasurementQuery(context.Background(), schemas.MeasurementQuery{
		Measurements: []string{"m-a"},
		Options:      options,
	}, backend.TimeRange{From: lastKnownStart, To: lastKnownStart.Add(time.Hour)}, time.Minute)
}

func TestLastKnownPointIsQueriedWithTheBoundaryType(t *testing.T) {
	t.Parallel()

	for _, version := range []string{"v8.4.0", "v8.4.0-rc.0"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			want := []lastKnownRow{{-time.Hour, new(1.0)}, {10 * time.Minute, new(2.0)}}
			ds, queries := lastKnownHistorian(t, version, answerRows(t, want...))

			frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, want, lastKnownRows(t, frames[0]))
			require.Len(t, queries(), 1, "the last known point must not take extra queries")
			assert.Equal(t, schemas.BoundaryBefore, queries()[0].BoundaryType)
		})
	}
}

func TestLastKnownPointUsesSeparateQueries(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		version     string
		aggregation *schemas.Aggregation
		wantLast    float64
	}{
		{name: "historian without the boundary type", version: "v8.3.1", wantLast: 7},
		// A boundary point is a raw value. In a count series the last known point counts as 1.
		{name: "count", version: "v8.4.0", aggregation: &schemas.Aggregation{Name: schemas.Count, Period: "10m"}, wantLast: 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, queries := lastKnownHistorian(t, tt.version, answerStatus(http.StatusInternalServerError))

			frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true, Aggregation: tt.aggregation})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, []lastKnownRow{{-2 * time.Hour, new(tt.wantLast)}, {10 * time.Minute, new(2.0)}}, lastKnownRows(t, frames[0]))
			for _, query := range queries() {
				assert.Empty(t, query.BoundaryType)
			}
		})
	}
}

// The historian rejects the whole query when one measurement cannot take a raw
// boundary point, such as the mean of a boolean.
func TestLastKnownPointFallsBackWhenTheBoundaryTypeIsRejected(t *testing.T) {
	t.Parallel()
	ds, _ := lastKnownHistorian(t, "v8.4.0", answerStatus(http.StatusUnprocessableEntity))

	frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true})

	require.NoError(t, err)
	require.Len(t, frames, 1)
	assert.Equal(t, []lastKnownRow{{-2 * time.Hour, new(7.0)}, {10 * time.Minute, new(2.0)}}, lastKnownRows(t, frames[0]))
}

// Historian answers 400 for errors of the timeseries database. The separate
// queries would add load to a database that is already failing.
func TestLastKnownPointDoesNotRetryOtherErrors(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusBadRequest, http.StatusGatewayTimeout} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			t.Parallel()
			ds, queries := lastKnownHistorian(t, "v8.4.0", answerStatus(status))

			_, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true})

			httpError := &api.HTTPError{}
			require.ErrorAs(t, err, &httpError)
			assert.Equal(t, status, httpError.StatusCode)
			assert.Len(t, queries(), 1)
		})
	}
}

func TestQueryWithoutLastKnownPointHasNoBoundaryType(t *testing.T) {
	t.Parallel()
	ds, queries := lastKnownHistorian(t, "v8.4.0", answerStatus(http.StatusInternalServerError))

	_, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{})

	require.NoError(t, err)
	require.Len(t, queries(), 1)
	assert.Empty(t, queries()[0].BoundaryType)
}

func TestFillInitialEmptyValuesUsesTheBoundaryPoint(t *testing.T) {
	t.Parallel()

	boundary := lastKnownRow{-time.Hour, new(1.0)}
	first := lastKnownRow{0, nil}
	second := lastKnownRow{20 * time.Minute, nil}
	third := lastKnownRow{40 * time.Minute, new(2.0)}
	filledFirst := lastKnownRow{0, new(1.0)}
	filledSecond := lastKnownRow{20 * time.Minute, new(1.0)}

	tests := []struct {
		name    string
		options schemas.MeasurementQueryOptions
		answer  []lastKnownRow
		want    []lastKnownRow
	}{
		{
			name:   "hides the boundary point",
			answer: []lastKnownRow{boundary, first, second, third},
			want:   []lastKnownRow{filledFirst, filledSecond, third},
		},
		{
			name:    "keeps the boundary point when it is asked for",
			options: schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true},
			answer:  []lastKnownRow{boundary, first, second, third},
			want:    []lastKnownRow{boundary, filledFirst, filledSecond, third},
		},
		{
			name:    "descending",
			options: schemas.MeasurementQueryOptions{Desc: true},
			answer:  []lastKnownRow{third, second, first, boundary},
			want:    []lastKnownRow{third, filledSecond, filledFirst},
		},
		{
			name:   "keeps the first bucket without a boundary point",
			answer: []lastKnownRow{filledFirst, third},
			want:   []lastKnownRow{filledFirst, third},
		},
		{
			name:   "fills every bucket of a series with only a boundary point",
			answer: []lastKnownRow{boundary},
			want:   []lastKnownRow{filledFirst, filledSecond, {40 * time.Minute, new(1.0)}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, queries := lastKnownHistorian(t, "v8.4.0", answerRows(t, tt.answer...))
			options := tt.options
			options.FillInitialEmptyValues = true
			options.Aggregation = &schemas.Aggregation{Name: schemas.Mean, Period: "20m", Fill: schemas.Null}

			frames, err := queryLastKnown(ds, options)

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, tt.want, lastKnownRows(t, frames[0]))
			assert.Len(t, queries(), 1)
		})
	}
}

// An event can start between two milliseconds, while the historian returns the
// time of the first bucket in whole milliseconds.
func TestFillInitialEmptyValuesKeepsTheFirstBucketOfASubMillisecondStart(t *testing.T) {
	t.Parallel()
	ds, _ := lastKnownHistorian(t, "v8.4.0", answerRows(t, lastKnownRow{-time.Hour, new(1.0)}, lastKnownRow{0, new(2.0)}))
	end := lastKnownStart.Add(time.Hour)

	frames, err := ds.handleQuery(context.Background(), schemas.Query{
		MeasurementUUIDs: []string{"m-a"},
		Start:            lastKnownStart.Add(400 * time.Microsecond),
		End:              &end,
		Aggregation:      &schemas.Aggregation{Name: schemas.Mean, Period: "1h"},
	}, schemas.MeasurementQueryOptions{FillInitialEmptyValues: true})

	require.NoError(t, err)
	require.Len(t, frames, 1)
	assert.Equal(t, []lastKnownRow{{0, new(2.0)}}, lastKnownRows(t, frames[0]))
}

// The separate queries must give a descending result the same shape as the
// boundary type: the last known point comes last, and the oldest buckets are filled.
func TestSeparateLastKnownPointFollowsTheDescendingOrder(t *testing.T) {
	t.Parallel()

	newest := lastKnownRow{40 * time.Minute, nil}
	middle := lastKnownRow{20 * time.Minute, new(2.0)}
	filledOldest := lastKnownRow{0, new(7.0)}

	tests := []struct {
		name    string
		options schemas.MeasurementQueryOptions
		want    []lastKnownRow
	}{
		{
			name:    "last known point",
			options: schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true},
			want:    []lastKnownRow{newest, middle, {0, nil}, {-2 * time.Hour, new(7.0)}},
		},
		{
			name:    "fill",
			options: schemas.MeasurementQueryOptions{FillInitialEmptyValues: true},
			want:    []lastKnownRow{newest, middle, filledOldest},
		},
		{
			name:    "fill and last known point",
			options: schemas.MeasurementQueryOptions{FillInitialEmptyValues: true, IncludeLastKnownPoint: true},
			want:    []lastKnownRow{newest, middle, filledOldest, {-2 * time.Hour, new(7.0)}},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, _ := lastKnownHistorian(t, "v8.3.1", answerStatus(http.StatusInternalServerError), newest, middle, lastKnownRow{0, nil})
			options := tt.options
			options.Desc = true
			options.Aggregation = &schemas.Aggregation{Name: schemas.Mean, Period: "20m", Fill: schemas.Null}

			frames, err := queryLastKnown(ds, options)

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, tt.want, lastKnownRows(t, frames[0]))
		})
	}
}

// Without a last known point the value of the initial intervals is not known.
func TestFillInitialEmptyValuesNeedsALastKnownPoint(t *testing.T) {
	t.Parallel()

	tests := map[string][]lastKnownRow{
		"only one interval has data":  {{40 * time.Minute, new(5.0)}},
		"empty interval between data": {{0, new(5.0)}, {20 * time.Minute, nil}, {40 * time.Minute, new(8.0)}},
	}
	for name, rows := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ds, _ := lastKnownHistorian(t, "v8.4.0", answerRows(t, rows...))

			frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{
				FillInitialEmptyValues: true,
				Aggregation:            &schemas.Aggregation{Name: schemas.Mean, Period: "20m"},
			})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, rows, lastKnownRows(t, frames[0]))
		})
	}
}

// Both orders keep the point where the value changed, which is the oldest of a
// run of equal values.
func TestChangesOnlyKeepsTheSamePointsInBothOrders(t *testing.T) {
	t.Parallel()

	lastKnown := lastKnownRow{-time.Hour, new(5.0)}
	repeated := lastKnownRow{30 * time.Minute, new(5.0)}
	changed := lastKnownRow{45 * time.Minute, new(8.0)}

	tests := []struct {
		name   string
		desc   bool
		answer []lastKnownRow
		want   []lastKnownRow
	}{
		{name: "ascending", answer: []lastKnownRow{lastKnown, repeated, changed}, want: []lastKnownRow{lastKnown, changed}},
		{name: "descending", desc: true, answer: []lastKnownRow{changed, repeated, lastKnown}, want: []lastKnownRow{changed, lastKnown}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, _ := lastKnownHistorian(t, "v8.4.0", answerRows(t, tt.answer...))

			frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{
				IncludeLastKnownPoint: true,
				ChangesOnly:           true,
				Desc:                  tt.desc,
			})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, tt.want, lastKnownRows(t, frames[0]))
		})
	}
}

// A limit on a descending query keeps the newest rows, so the initial intervals
// can be missing from the result.
func TestFillInitialEmptyValuesSkipsADescendingResultCutOffByItsLimit(t *testing.T) {
	t.Parallel()

	newest := lastKnownRow{30 * time.Minute, new(9.0)}
	empty := lastKnownRow{20 * time.Minute, nil}

	tests := []struct {
		name  string
		limit int
		want  func(lastKnown lastKnownRow) []lastKnownRow
	}{
		{
			name:  "as many rows as the limit",
			limit: 2,
			want:  func(lastKnown lastKnownRow) []lastKnownRow { return []lastKnownRow{newest, empty, lastKnown} },
		},
		{
			name:  "fewer rows than the limit",
			limit: 3,
			want: func(lastKnown lastKnownRow) []lastKnownRow {
				return []lastKnownRow{newest, {20 * time.Minute, lastKnown.value}, lastKnown}
			},
		},
	}
	paths := []struct {
		version   string
		lastKnown lastKnownRow
	}{
		{version: "v8.4.0", lastKnown: lastKnownRow{-time.Hour, new(1.0)}},
		{version: "v8.3.1", lastKnown: lastKnownRow{-2 * time.Hour, new(7.0)}},
	}
	for _, tt := range tests {
		for _, path := range paths {
			for _, includeLastKnownPoint := range []bool{true, false} {
				t.Run(fmt.Sprintf("%s/%s/include=%t", tt.name, path.version, includeLastKnownPoint), func(t *testing.T) {
					t.Parallel()
					ds, _ := lastKnownHistorian(t, path.version, answerRows(t, newest, empty, path.lastKnown), newest, empty)
					want := tt.want(path.lastKnown)
					if !includeLastKnownPoint {
						want = want[:len(want)-1]
					}

					frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{
						FillInitialEmptyValues: true,
						IncludeLastKnownPoint:  includeLastKnownPoint,
						Desc:                   true,
						Limit:                  new(tt.limit),
						Aggregation:            &schemas.Aggregation{Name: schemas.Mean, Period: "10m", Fill: schemas.Null},
					})

					require.NoError(t, err)
					require.Len(t, frames, 1)
					assert.Equal(t, want, lastKnownRows(t, frames[0]))
				})
			}
		}
	}
}

// Historian answers a descending twa query with ascending rows on some
// timeseries databases, and puts the boundary point after them.
func TestDescendingQueryAnsweredWithAscendingRows(t *testing.T) {
	t.Parallel()

	empty := lastKnownRow{0, nil}
	first := lastKnownRow{20 * time.Minute, new(2.0)}
	repeated := lastKnownRow{40 * time.Minute, new(2.0)}
	boundary := lastKnownRow{-time.Hour, new(1.0)}
	separate := lastKnownRow{-2 * time.Hour, new(7.0)}

	tests := []struct {
		name    string
		version string
		options schemas.MeasurementQueryOptions
		want    []lastKnownRow
	}{
		{
			name:    "changes only",
			version: "v8.4.0",
			options: schemas.MeasurementQueryOptions{ChangesOnly: true},
			want:    []lastKnownRow{first, empty},
		},
		{
			name:    "last known point with the boundary type",
			version: "v8.4.0",
			options: schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true},
			want:    []lastKnownRow{repeated, first, empty, boundary},
		},
		{
			name:    "last known point with separate queries",
			version: "v8.3.1",
			options: schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true},
			want:    []lastKnownRow{repeated, first, empty, separate},
		},
		{
			name:    "fill with the boundary type",
			version: "v8.4.0",
			options: schemas.MeasurementQueryOptions{FillInitialEmptyValues: true},
			want:    []lastKnownRow{repeated, first, {0, new(1.0)}},
		},
		{
			name:    "fill with separate queries",
			version: "v8.3.1",
			options: schemas.MeasurementQueryOptions{FillInitialEmptyValues: true},
			want:    []lastKnownRow{repeated, first, {0, new(7.0)}},
		},
		{
			name:    "changes only and last known point",
			version: "v8.4.0",
			options: schemas.MeasurementQueryOptions{ChangesOnly: true, IncludeLastKnownPoint: true},
			want:    []lastKnownRow{first, empty, boundary},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, _ := lastKnownHistorian(t, tt.version, answerRows(t, empty, first, repeated, boundary), empty, first, repeated)
			options := tt.options
			options.Desc = true
			options.Aggregation = &schemas.Aggregation{Name: schemas.TWA, Period: "20m", Fill: schemas.Null}

			frames, err := queryLastKnown(ds, options)

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, tt.want, lastKnownRows(t, frames[0]))
		})
	}
}

func TestDescendingRowsStayTogetherAcrossFields(t *testing.T) {
	t.Parallel()

	at := func(minutes int) time.Time { return lastKnownStart.Add(time.Duration(minutes) * time.Minute) }
	valuesOf := func(frame *data.Frame, name string) []interface{} {
		field, _ := frame.FieldByName(name)
		require.NotNil(t, field)
		values := make([]interface{}, 0, field.Len())
		for i := range field.Len() {
			values = append(values, field.At(i))
		}
		return values
	}

	tests := []struct {
		name   string
		fields []*data.Field
		want   []interface{}
	}{
		{
			name: "ascending with equal timestamps and the boundary point last",
			fields: []*data.Field{
				data.NewField("time", nil, []time.Time{at(10), at(20), at(20), at(30), at(-60)}),
				data.NewField("row", nil, []string{"10", "20a", "20b", "30", "boundary"}),
			},
			want: []interface{}{"30", "20b", "20a", "10", "boundary"},
		},
		{
			name: "descending with equal timestamps",
			fields: []*data.Field{
				data.NewField("time", nil, []time.Time{at(30), at(20), at(20), at(-60)}),
				data.NewField("row", nil, []string{"30", "20b", "20a", "boundary"}),
			},
			want: []interface{}{"30", "20b", "20a", "boundary"},
		},
		{
			name:   "without a time field",
			fields: []*data.Field{data.NewField("row", nil, []string{"b", "c", "a"})},
			want:   []interface{}{"b", "c", "a"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, _ := lastKnownHistorian(t, "v8.4.0", func(w http.ResponseWriter) {
				writeArrowResponse(t, w, data.Frames{data.NewFrame("", tt.fields...)})
			})

			frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{IncludeLastKnownPoint: true, Desc: true})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, tt.want, valuesOf(frames[0], "row"))
		})
	}
}

// A simple event table shows the first row of an asset property, so the order
// option must not change which value that is.
func TestSimpleEventAssetPropertyShowsTheSameValueInBothOrders(t *testing.T) {
	t.Parallel()

	oldestFirst := []lastKnownRow{{-time.Hour, new(1.0)}, {0, new(2.0)}}
	newestFirst := []lastKnownRow{oldestFirst[1], oldestFirst[0]}
	assets, properties, _ := seriesLimitFixture(1)
	assetsByUUID := map[uuid.UUID]schemas.Asset{}
	for _, asset := range assets {
		assetsByUUID[asset.UUID] = asset
	}
	stopTime := lastKnownStart.Add(time.Hour)

	for _, desc := range []bool{false, true} {
		t.Run(fmt.Sprintf("desc=%t", desc), func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, schemas.HistorianInfo{Version: "v8.4.0"})
			})
			mux.HandleFunc("POST /api/timeseries/query", func(w http.ResponseWriter, r *http.Request) {
				query := schemas.Query{}
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&query))
				rows := oldestFirst
				if query.Desc {
					rows = newestFirst
				}
				writeArrowResponse(t, w, data.Frames{lastKnownFrame(rows...)})
			})
			ds := newFakeHistorianDataSource(t, mux)

			frames, err := ds.handleEventAssetMeasurementQuery(context.Background(), "simple", schemas.Event{
				StartTime: lastKnownStart,
				StopTime:  &stopTime,
			}, schemas.AssetMeasurementQuery{Options: schemas.MeasurementQueryOptions{
				Aggregation:           &schemas.Aggregation{Name: schemas.Mean},
				IncludeLastKnownPoint: true,
				Desc:                  desc,
			}}, assetsByUUID, properties, backend.TimeRange{}, time.Minute, 0)

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, oldestFirst, lastKnownRows(t, frames[0]))
		})
	}
}

// An event can start less than a millisecond after a point. Historian returns
// that point with the timestamp of the first interval, so it cannot be told
// apart from a row in the range.
func TestFillInitialEmptyValuesWithAPointInTheMillisecondOfTheStart(t *testing.T) {
	t.Parallel()

	points := []lastKnownRow{{-time.Hour, new(3.0)}, {200 * time.Microsecond, new(1.0)}, {30 * time.Minute, new(2.0)}}
	// newestBefore returns the newest point before end, in whole milliseconds.
	newestBefore := func(end time.Time) lastKnownRow {
		newest := lastKnownRow{}
		for _, point := range points {
			if lastKnownStart.Add(point.offset).Before(end) {
				newest = lastKnownRow{point.offset.Truncate(time.Millisecond), point.value}
			}
		}
		return newest
	}

	for _, version := range []string{"v8.4.0", "v8.3.1"} {
		t.Run(version, func(t *testing.T) {
			t.Parallel()
			mux := http.NewServeMux()
			mux.HandleFunc("GET /api/info", func(w http.ResponseWriter, _ *http.Request) {
				writeJSON(w, schemas.HistorianInfo{Version: version})
			})
			mux.HandleFunc("POST /api/timeseries/query", func(w http.ResponseWriter, r *http.Request) {
				query := schemas.Query{}
				assert.NoError(t, json.NewDecoder(r.Body).Decode(&query))
				if query.Start.Before(lastKnownStart) {
					writeArrowResponse(t, w, data.Frames{lastKnownFrame(newestBefore(*query.End))})
					return
				}

				first := lastKnownRow{0, nil}
				if !lastKnownStart.Add(points[1].offset).Before(query.Start) {
					first.value = points[1].value
				}
				rows := []lastKnownRow{first, points[2]}
				// Historian leaves out a boundary point with the timestamp of another row.
				if boundary := newestBefore(query.Start); query.BoundaryType != "" && boundary.offset != first.offset {
					rows = append([]lastKnownRow{boundary}, rows...)
				}
				writeArrowResponse(t, w, data.Frames{lastKnownFrame(rows...)})
			})
			ds := newFakeHistorianDataSource(t, mux)
			end := lastKnownStart.Add(time.Hour)

			frames, err := ds.handleQuery(context.Background(), schemas.Query{
				MeasurementUUIDs: []string{"m-a"},
				Start:            lastKnownStart.Add(400 * time.Microsecond),
				End:              &end,
				Aggregation:      &schemas.Aggregation{Name: schemas.Mean, Period: "30m", Fill: schemas.Null},
			}, schemas.MeasurementQueryOptions{FillInitialEmptyValues: true})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, []lastKnownRow{{0, new(1.0)}, {30 * time.Minute, new(2.0)}}, lastKnownRows(t, frames[0]))
		})
	}
}

// The intervals of a series with only a last known point are not known without
// an end or a valid period. Other series can still be filled.
func TestFillInitialEmptyValuesContinuesAfterASeriesItCannotFill(t *testing.T) {
	t.Parallel()

	end := lastKnownStart.Add(time.Hour)
	tests := []struct {
		name   string
		end    *time.Time
		period string
	}{
		{name: "running event", period: "20m"},
		{name: "invalid period", end: &end, period: "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			boundary := lastKnownRow{-time.Hour, new(1.0)}
			value := lastKnownRow{20 * time.Minute, new(2.0)}
			ds, _ := lastKnownHistorian(t, "v8.4.0", func(w http.ResponseWriter) {
				writeArrowResponse(t, w, data.Frames{
					lastKnownFrame(boundary),
					lastKnownFrame(boundary, lastKnownRow{0, nil}, value),
				})
			})

			frames, err := ds.handleQuery(context.Background(), schemas.Query{
				MeasurementUUIDs: []string{"m-a"},
				Start:            lastKnownStart,
				End:              tt.end,
				Aggregation:      &schemas.Aggregation{Name: schemas.Mean, Period: tt.period, Fill: schemas.Null},
			}, schemas.MeasurementQueryOptions{FillInitialEmptyValues: true, IncludeLastKnownPoint: true})

			require.NoError(t, err)
			require.Len(t, frames, 2)
			assert.Equal(t, []lastKnownRow{boundary}, lastKnownRows(t, frames[0]))
			assert.Equal(t, []lastKnownRow{boundary, {0, new(1.0)}, value}, lastKnownRows(t, frames[1]))
		})
	}
}

func TestFillInitialEmptyValuesLimitsASeriesWithOnlyALastKnownPoint(t *testing.T) {
	t.Parallel()

	first := lastKnownRow{0, new(1.0)}
	second := lastKnownRow{20 * time.Minute, new(1.0)}
	third := lastKnownRow{40 * time.Minute, new(1.0)}

	tests := []struct {
		name  string
		desc  bool
		limit int
		want  []lastKnownRow
	}{
		{name: "ascending keeps the oldest intervals", limit: 2, want: []lastKnownRow{first, second}},
		{name: "descending keeps the newest intervals", desc: true, limit: 2, want: []lastKnownRow{third, second}},
		{name: "limit above the number of intervals", limit: 5, want: []lastKnownRow{first, second, third}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			ds, _ := lastKnownHistorian(t, "v8.4.0", answerRows(t, lastKnownRow{-time.Hour, new(1.0)}))

			frames, err := queryLastKnown(ds, schemas.MeasurementQueryOptions{
				FillInitialEmptyValues: true,
				Desc:                   tt.desc,
				Limit:                  new(tt.limit),
				Aggregation:            &schemas.Aggregation{Name: schemas.Mean, Period: "20m", Fill: schemas.Null},
			})

			require.NoError(t, err)
			require.Len(t, frames, 1)
			assert.Equal(t, tt.want, lastKnownRows(t, frames[0]))
		})
	}
}
