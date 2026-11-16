package datasource

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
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

// TestEventQueryResultToDataFrame_ParentAssetEnrichment is a builder-level contract test:
// when the parent's asset is present in the slice handed to the data-frame builder, the
// Parent_Asset and Parent_AssetPath fields populate correctly.
func TestEventQueryResultToDataFrame_ParentAssetEnrichment(t *testing.T) {
	t.Parallel()

	parentAsset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	childAsset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "sensor"},
		AssetPath: `\\site\\machine\\sensor`,
	}
	parentEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}
	childEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Phase"}}

	startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
	parentStop := startTime.Add(2 * time.Hour)
	childStop := startTime.Add(time.Hour)
	parentUUID := uuid.New()
	parentEvent := schemas.Event{
		UUID:          parentUUID,
		AssetUUID:     parentAsset.UUID,
		EventTypeUUID: parentEventType.UUID,
		StartTime:     startTime,
		StopTime:      &parentStop,
	}
	childEvent := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     childAsset.UUID,
		EventTypeUUID: childEventType.UUID,
		StartTime:     startTime,
		StopTime:      &childStop,
		ParentUUID:    &parentUUID,
		Parent:        &parentEvent,
	}

	frames, err := EventQueryResultToDataFrame(
		true,
		false,
		[]schemas.Asset{childAsset, parentAsset},
		[]schemas.Event{childEvent},
		[]schemas.EventType{childEventType, parentEventType},
		nil,
		map[string]struct{}{},
		map[string]data.FieldType{},
		map[uuid.UUID]data.Frames{},
	)
	require.NoError(t, err)
	require.Len(t, frames, 1)

	gotName := concreteString(t, frames[0], parentEventPrefix+AssetColumnName)
	gotPath := concreteString(t, frames[0], parentEventPrefix+AssetPathColumnName)
	gotUUID := concreteString(t, frames[0], parentEventPrefix+AssetUUIDColumnName)

	assert.Equal(t, parentAsset.Name, gotName)
	assert.Equal(t, parentAsset.AssetPath, gotPath)
	assert.Equal(t, parentAsset.UUID.String(), gotUUID)
}

// TestHandleEventQuery_PopulatesParentAssetOutsideSelection is the regression test for
// ticket 34763: when the user selects a leaf asset but enables "Include parent event",
// the parent event's asset is not in the selected asset filter. The handler must still
// populate Parent_Asset and Parent_AssetPath in the resulting frame.
//
// Without the fix in handleEventQuery, the asset map handed to the data-frame builder
// only contains the user-selected child asset, so the parent asset name/path lookups
// resolve to empty strings.
func TestHandleEventQuery_PopulatesParentAssetOutsideSelection(t *testing.T) {
	t.Parallel()

	parentAsset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	childAsset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "sensor"},
		AssetPath: `\\site\\machine\\sensor`,
	}
	parentEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}
	childEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Phase"}}

	startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
	parentStop := startTime.Add(2 * time.Hour)
	childStop := startTime.Add(time.Hour)
	parentUUID := uuid.New()
	parentEvent := schemas.Event{
		UUID:          parentUUID,
		AssetUUID:     parentAsset.UUID,
		EventTypeUUID: parentEventType.UUID,
		StartTime:     startTime,
		StopTime:      &parentStop,
	}
	childEvent := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     childAsset.UUID,
		EventTypeUUID: childEventType.UUID,
		StartTime:     startTime,
		StopTime:      &childStop,
		ParentUUID:    &parentUUID,
		Parent:        &parentEvent,
	}

	server := newFakeHistorianServer(t, fakeHistorianData{
		assetsByPath:    map[string]schemas.Asset{childAsset.AssetPath: childAsset},
		assetsByUUID:    map[string]schemas.Asset{parentAsset.UUID.String(): parentAsset, childAsset.UUID.String(): childAsset},
		eventTypesByKey: map[string]schemas.EventType{childEventType.Name: childEventType, childEventType.UUID.String(): childEventType, parentEventType.UUID.String(): parentEventType},
		allEventTypes:   []schemas.EventType{childEventType, parentEventType},
		events:          []schemas.Event{childEvent},
	})
	t.Cleanup(server.Close)

	apiClient, err := api.NewAPIWithToken(server.URL, "test-token", "test-org")
	require.NoError(t, err)
	ds := &HistorianDataSource{API: apiClient}

	historianInfo := &schemas.HistorianInfo{Version: "v7.0.0"}
	eventQuery := schemas.EventQuery{
		Type:              string(schemas.EventTypePropertyTypeSimple),
		Assets:            []string{childAsset.AssetPath},
		EventTypes:        []string{childEventType.Name},
		IncludeParentInfo: true,
	}
	timeRange := backend.TimeRange{From: startTime.Add(-time.Hour), To: startTime.Add(24 * time.Hour)}

	frames, err := ds.handleEventQuery(context.Background(), eventQuery, timeRange, time.Minute, 1000, historianInfo)
	require.NoError(t, err)
	require.Len(t, frames, 1, "expected one frame for the child event type")

	gotName := concreteString(t, frames[0], parentEventPrefix+AssetColumnName)
	gotPath := concreteString(t, frames[0], parentEventPrefix+AssetPathColumnName)
	gotUUID := concreteString(t, frames[0], parentEventPrefix+AssetUUIDColumnName)

	assert.Equal(t, parentAsset.Name, gotName, "Parent_Asset must reflect the parent event's asset name even when the parent's asset is outside the user-selected asset filter")
	assert.Equal(t, parentAsset.AssetPath, gotPath, "Parent_AssetPath must reflect the parent event's asset path even when the parent's asset is outside the user-selected asset filter")
	assert.Equal(t, parentAsset.UUID.String(), gotUUID)
}

// fakeHistorianData is a minimal in-memory representation of a Historian server's state,
// keyed by the query parameters the datasource uses to look things up.
type fakeHistorianData struct {
	assetsByPath    map[string]schemas.Asset
	assetsByUUID    map[string]schemas.Asset
	eventTypesByKey map[string]schemas.EventType
	allEventTypes   []schemas.EventType
	events          []schemas.Event
	// eventTypeProperties is filtered by the EventTypeUUIDs of the request.
	eventTypeProperties []schemas.EventTypeProperty
	assetProperties     []schemas.AssetProperty
	// onEventsRequest, when set, is called with every /api/events and
	// /api/events/query request so a test can assert on the query the
	// datasource built.
	onEventsRequest func(*http.Request)
}

// newFakeHistorianServer spins up an httptest.Server that serves only the endpoints the
// event query handler touches, returning data based on the supplied filters.
func newFakeHistorianServer(t *testing.T, fixture fakeHistorianData) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()

	mux.HandleFunc("/api/assets", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		var matched []schemas.Asset
		uuids := indexedValues(q, "UUIDs")
		switch {
		case len(uuids) > 0:
			for _, u := range uuids {
				if asset, ok := fixture.assetsByUUID[u]; ok {
					matched = append(matched, asset)
				}
			}
		case q.Get("Path") != "":
			if asset, ok := fixture.assetsByPath[q.Get("Path")]; ok {
				matched = append(matched, asset)
			}
		case q.Get("Keyword") != "":
			if asset, ok := fixture.assetsByUUID[q.Get("Keyword")]; ok {
				matched = append(matched, asset)
			}
		default:
			for _, asset := range fixture.assetsByPath {
				matched = append(matched, asset)
			}
		}
		writeJSON(w, matched)
	})

	mux.HandleFunc("/api/event-types", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if keyword := q.Get("Keyword"); keyword != "" {
			if et, ok := fixture.eventTypesByKey[keyword]; ok {
				writeJSON(w, []schemas.EventType{et})
				return
			}
			writeJSON(w, []schemas.EventType{})
			return
		}
		writeJSON(w, fixture.allEventTypes)
	})

	mux.HandleFunc("/api/events", func(w http.ResponseWriter, r *http.Request) {
		if fixture.onEventsRequest != nil {
			fixture.onEventsRequest(r)
		}
		writeJSON(w, fixture.events)
	})

	mux.HandleFunc("/api/events/query", func(w http.ResponseWriter, r *http.Request) {
		if fixture.onEventsRequest != nil {
			fixture.onEventsRequest(r)
		}
		writeJSON(w, fixture.events)
	})

	mux.HandleFunc("/api/event-type-properties", func(w http.ResponseWriter, r *http.Request) {
		eventTypeUUIDs := indexedValues(r.URL.Query(), "EventTypeUUIDs")
		matched := []schemas.EventTypeProperty{}
		for _, property := range fixture.eventTypeProperties {
			if slices.Contains(eventTypeUUIDs, property.EventTypeUUID.String()) {
				matched = append(matched, property)
			}
		}
		writeJSON(w, matched)
	})

	mux.HandleFunc("/api/asset-properties", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, fixture.assetProperties)
	})

	mux.HandleFunc("POST /api/timeseries/query", func(w http.ResponseWriter, r *http.Request) {
		query := schemas.Query{}
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&query))
		frames := make(data.Frames, 0, len(query.MeasurementUUIDs))
		for _, measurementUUID := range query.MeasurementUUIDs {
			frames = append(frames, measurementFrame(measurementUUID, 1))
		}
		writeArrowResponse(t, w, frames)
	})

	return httptest.NewServer(mux)
}

// indexedValues returns the values of indexed query parameters like "Foo[0]=a&Foo[1]=b"
// in input order.
func indexedValues(q url.Values, prefix string) []string {
	var out []string
	for i := 0; ; i++ {
		v := q.Get(fmt.Sprintf("%s[%d]", prefix, i))
		if v == "" {
			return out
		}
		out = append(out, v)
	}
}

// writeJSON encodes body to w. Encode errors here would mean a programming bug in the
// test fixture (the input types are always serializable), so we panic — net/http's
// recoverer will abort the response and the production code's failed call will surface
// as a test-goroutine assertion. Calling t.FailNow from this handler goroutine is
// unsupported by testing.T.
func writeJSON(w http.ResponseWriter, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(body); err != nil {
		panic(err)
	}
}

func concreteString(t *testing.T, frame *data.Frame, name string) string {
	t.Helper()
	field, idx := frame.FieldByName(name)
	require.NotEqual(t, -1, idx, "missing field %q in frame %q", name, frame.Name)
	require.GreaterOrEqual(t, field.Len(), 1, "field %q is empty", name)
	v, _ := field.At(0).(*string)
	if v == nil {
		return ""
	}
	return *v
}

// TestAppendAssetPropertyValue covers the asset-property value merge in event
// queries. The production logs showed a recovered panic
// ("interface conversion: interface {} is *float64, not *string") when the
// declared destination column type and the concrete value type disagreed. The
// merge must convert across types and must never panic on a mismatch.
func TestAppendAssetPropertyValue(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		dstType data.FieldType
		value   interface{}
		want    interface{}
	}{
		{"string<-float", data.FieldTypeNullableString, new(1.5), new("1.5")},
		{"string<-bool", data.FieldTypeNullableString, new(true), new("true")},
		{"string<-string", data.FieldTypeNullableString, new("hello"), new("hello")},
		{"string<-int64", data.FieldTypeNullableString, new(int64(42)), new("42")},
		{"string<-int32", data.FieldTypeNullableString, new(int32(7)), new("7")},
		{"string<-uint64", data.FieldTypeNullableString, new(uint64(9)), new("9")},
		{"string<-float32", data.FieldTypeNullableString, new(float32(2.5)), new("2.5")},
		{"string<-time", data.FieldTypeNullableString, new(time.Date(2026, 6, 16, 12, 0, 0, 0, time.UTC)), new("2026-06-16T12:00:00Z")},
		{"string<-nil", data.FieldTypeNullableString, (*float64)(nil), (*string)(nil)},
		{"string<-nil-int64", data.FieldTypeNullableString, (*int64)(nil), (*string)(nil)},
		{"float<-float", data.FieldTypeNullableFloat64, new(2.5), new(2.5)},
		// Mismatches that previously panicked: unconvertible -> nil, no panic.
		{"float<-string", data.FieldTypeNullableFloat64, new("nope"), (*float64)(nil)},
		{"bool<-float", data.FieldTypeNullableBool, new(1.0), (*bool)(nil)},
		{"bool<-bool", data.FieldTypeNullableBool, new(false), new(false)},
		{"nil value", data.FieldTypeNullableString, nil, (*string)(nil)},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dst := data.NewFieldFromFieldType(tc.dstType, 0)
			require.NotPanics(t, func() {
				appendAssetPropertyValue(dst, tc.value)
			})
			require.Equal(t, 1, dst.Len())
			assert.Equal(t, tc.want, dst.At(0))
		})
	}
}

// TestGetAssetPropertyFieldTypes_UsesNamedValueField asserts the declared
// column type is taken from the named "value" field, not the positional
// Fields[1]. When frame formatting reorders/inserts fields (so Fields[1] is a
// string metric-name column while "value" stays float), the positional lookup
// previously declared the column as string, manufacturing a declared!=actual
// mismatch against the merge loop (which reads FieldByName("value")).
func TestGetAssetPropertyFieldTypes_UsesNamedValueField(t *testing.T) {
	t.Parallel()

	frame := data.NewFrame("",
		data.NewField("time", nil, []*time.Time{}),
		data.NewField("metricName", nil, []*string{}), // Fields[1] is a string column
		data.NewField(valueFieldName, nil, []*float64{}),
	)
	frame.Meta = &data.FrameMeta{Custom: map[string]interface{}{"AssetProperty": "Pressure"}}

	got := getAssetPropertyFieldTypes(map[uuid.UUID]data.Frames{uuid.New(): {frame}}, false)

	assert.Equal(t, data.FieldTypeNullableFloat64, got["Pressure"],
		"declared type must come from the named value field, not positional Fields[1]")
}

// The historian can return an asset property frame without metadata. It must
// be skipped, not dereferenced.
func TestGetAssetPropertyFieldTypes_SkipsFrameWithoutMeta(t *testing.T) {
	t.Parallel()

	withoutMeta := data.NewFrame("", data.NewField(valueFieldName, nil, []*float64{}))
	withMeta := data.NewFrame("", data.NewField(valueFieldName, nil, []*float64{}))
	withMeta.Meta = &data.FrameMeta{Custom: map[string]interface{}{"AssetProperty": "Pressure"}}

	got := getAssetPropertyFieldTypes(map[uuid.UUID]data.Frames{uuid.New(): {withoutMeta, withMeta}}, false)

	assert.Equal(t, map[string]data.FieldType{"Pressure": data.FieldTypeNullableFloat64}, got)
}

// dataFrameForEventType dereferences events[i].Parent guarded only by
// ParentUUID != nil. An event whose parent is not embedded in the response
// must not panic the query.
func TestEventWithParentUUIDButNoParentDoesNotPanic(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	parentUUID := uuid.New()
	events := []schemas.Event{{
		UUID:          uuid.New(),
		AssetUUID:     uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(0, 0).UTC(),
		ParentUUID:    &parentUUID,
		Parent:        nil, // parent not preloaded
	}}
	eventTypes := []schemas.EventType{{BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "batch"}}}

	assert.NotPanics(t, func() {
		_, _ = EventQueryResultToDataFrame(true, false, nil, events, eventTypes, nil,
			map[string]struct{}{}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	})
}

// In EventQueryResultToTrendDataFrame the parent stop time must be written to
// labels, not eventLabels, so the Parent_StopTime label on periodic property
// columns carries the parent's stop time instead of being empty.
func TestTrendFrameParentStopTimeLabel(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	parentEventTypeUUID := uuid.New()
	stopTime := time.Unix(500, 0).UTC()

	parent := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     uuid.New(),
		EventTypeUUID: parentEventTypeUUID,
		StartTime:     time.Unix(0, 0).UTC(),
		StopTime:      &stopTime,
	}
	event := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(100, 0).UTC(),
		Parent:        &parent,
		Properties: &schemas.EventProperties{
			Properties: schemas.Attributes{
				"profile": map[string]interface{}{
					"t": []interface{}{0.0, 1.0},
					"v": []interface{}{1.0, 2.0},
				},
			},
		},
	}

	eventTypes := map[uuid.UUID]schemas.EventType{
		eventTypeUUID:       {BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "batch"}},
		parentEventTypeUUID: {BaseModel: schemas.BaseModel{UUID: parentEventTypeUUID, Name: "order"}},
	}
	properties := map[uuid.UUID][]schemas.EventTypeProperty{
		eventTypeUUID: {{
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: "profile"},
			Datatype:      schemas.EventTypePropertyDatatypeNumber,
			Type:          schemas.EventTypePropertyTypePeriodic,
			EventTypeUUID: eventTypeUUID,
		}},
	}

	frames, err := EventQueryResultToTrendDataFrame(true, nil, []schemas.Event{event}, eventTypes,
		properties, map[string]struct{}{}, map[uuid.UUID]data.Frames{}, false, "")
	require.NoError(t, err)
	require.Len(t, frames, 1)

	var propertyField *data.Field
	for _, field := range frames[0].Fields {
		if field.Name != "Offset" {
			propertyField = field
		}
	}
	require.NotNil(t, propertyField, "expected a periodic property column")
	assert.Equal(t, stopTime.Format(time.RFC3339), propertyField.Labels[parentEventPrefix+StopTimeColumnName],
		"Parent_StopTime label must carry the parent's stop time")
}

func TestHandleEventQueryPrefixesPeriodicSeriesWithQueryName(t *testing.T) {
	t.Parallel()

	asset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}
	startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
	stopTime := startTime.Add(time.Hour)
	event := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     asset.UUID,
		EventTypeUUID: eventType.UUID,
		StartTime:     startTime,
		StopTime:      &stopTime,
		Properties: &schemas.EventProperties{
			Properties: schemas.Attributes{
				"profile": map[string]interface{}{
					"t": []interface{}{0.0},
					"v": []interface{}{1.0},
				},
			},
		},
	}
	periodicName := "profile (" + event.UUID.String() + ")"
	assetPropertyName := asset.AssetPath + "\\\\speed"

	tests := []struct {
		name                 string
		queryAssetProperties bool
		want                 []string
		notWant              []string
	}{
		{name: "with asset properties", queryAssetProperties: true, want: []string{"Hourly " + periodicName, "Hourly " + assetPropertyName}},
		{name: "without asset properties", queryAssetProperties: false, want: []string{periodicName}, notWant: []string{"Hourly " + periodicName}},
	}

	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			server := newFakeHistorianServer(t, fakeHistorianData{
				assetsByPath:    map[string]schemas.Asset{asset.AssetPath: asset},
				assetsByUUID:    map[string]schemas.Asset{asset.UUID.String(): asset},
				eventTypesByKey: map[string]schemas.EventType{eventType.Name: eventType},
				allEventTypes:   []schemas.EventType{eventType},
				events:          []schemas.Event{event},
				eventTypeProperties: []schemas.EventTypeProperty{{
					BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: "profile"},
					Datatype:      schemas.EventTypePropertyDatatypeNumber,
					Type:          schemas.EventTypePropertyTypePeriodic,
					EventTypeUUID: eventType.UUID,
				}},
				assetProperties: []schemas.AssetProperty{{
					BaseModel:       schemas.BaseModel{UUID: uuid.New(), Name: "speed"},
					AssetUUID:       asset.UUID,
					MeasurementUUID: uuid.New(),
				}},
			})
			t.Cleanup(server.Close)

			apiClient, err := api.NewAPIWithToken(server.URL, "test-token", "test-org")
			require.NoError(t, err)
			ds := &HistorianDataSource{API: apiClient}

			frames, err := ds.handleEventQuery(context.Background(), schemas.EventQuery{
				Type:                 string(schemas.EventTypePropertyTypePeriodic),
				Assets:               []string{asset.AssetPath},
				EventTypes:           []string{eventType.Name},
				QueryAssetProperties: tt.queryAssetProperties,
				Options: &schemas.MeasurementQueryOptions{
					QueryName:   "Hourly",
					Aggregation: &schemas.Aggregation{Name: "mean", Period: "1h"},
				},
			}, backend.TimeRange{From: startTime, To: stopTime}, time.Minute, 1000, &schemas.HistorianInfo{Version: "v8.1.0"})
			require.NoError(t, err)

			names := []string{}
			for _, frame := range frames {
				for _, field := range frame.Fields {
					name := field.Name
					if field.Config != nil && field.Config.DisplayNameFromDS != "" {
						name = field.Config.DisplayNameFromDS
					}
					names = append(names, name)
				}
			}
			assert.Subset(t, names, tt.want)
			for _, name := range tt.notWant {
				assert.NotContains(t, names, name)
			}
		})
	}
}

// The per-event asset-property fill loop must break after a successful append.
// When one asset property yields multiple frames (e.g. GroupBy status produces
// a Good and a Bad frame), the column must not get two values for one event row
// and misalign the table.
// Asset property columns are only built as nullable float64, string or bool.
// A value field of another type, a value field without config, or a frame
// without a time field must be skipped without a panic, and must not drop the
// frames after it.
func TestTrendFrameSkipsUnusableAssetPropertyFrames(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	event := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(0, 0).UTC(),
	}
	eventTypes := map[uuid.UUID]schemas.EventType{
		eventTypeUUID: {BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "batch"}},
	}

	assetPropertyFrame := func(property string, fields ...*data.Field) *data.Frame {
		frame := data.NewFrame("", fields...)
		frame.Meta = &data.FrameMeta{Custom: map[string]interface{}{"AssetProperty": property}}
		return frame
	}
	count, temperature := int64(3), 21.5
	at := []time.Time{time.Unix(10, 0).UTC()}

	frames, err := EventQueryResultToTrendDataFrame(false, nil, []schemas.Event{event}, eventTypes,
		map[uuid.UUID][]schemas.EventTypeProperty{}, map[string]struct{}{},
		map[uuid.UUID]data.Frames{event.UUID: {
			assetPropertyFrame("no time", data.NewField(valueFieldName, nil, []*float64{&temperature})),
			assetPropertyFrame("count",
				data.NewField("time", nil, at),
				data.NewField(valueFieldName, nil, []*int64{&count})),
			assetPropertyFrame("temperature",
				data.NewField("time", nil, at),
				data.NewField(valueFieldName, nil, []*float64{&temperature})),
		}}, false, "")
	require.NoError(t, err)
	require.Len(t, frames, 1)

	properties := []string{}
	for _, field := range frames[0].Fields {
		if field.Name != "Offset" {
			properties = append(properties, field.Labels[PropertyColumnName])
		}
	}
	assert.Equal(t, []string{"temperature"}, properties)
}

// A simple event query must leave out an asset property whose values are of a
// type it cannot build a column for, instead of adding a nil field.
func TestEventTableSkipsAssetPropertyOfUnsupportedType(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	eventUUID := uuid.New()
	events := []schemas.Event{{
		UUID:          eventUUID,
		AssetUUID:     uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(0, 0).UTC(),
	}}
	eventTypes := []schemas.EventType{{BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "batch"}}}

	count := int64(3)
	frame := data.NewFrame("",
		data.NewField("time", nil, []time.Time{time.Unix(10, 0).UTC()}),
		data.NewField(valueFieldName, nil, []*int64{&count}),
	)
	frame.Meta = &data.FrameMeta{Custom: map[string]interface{}{"AssetProperty": "count"}}
	assetPropertyFrames := map[uuid.UUID]data.Frames{eventUUID: {frame}}

	fieldTypes := getAssetPropertyFieldTypes(assetPropertyFrames, false)
	assert.Empty(t, fieldTypes)

	frames, err := EventQueryResultToDataFrame(false, false, nil, events, eventTypes, nil,
		map[string]struct{}{}, map[string]data.FieldType{"count": data.FieldTypeNullableInt64}, assetPropertyFrames)
	require.NoError(t, err)
	require.Len(t, frames, 1)
	for _, field := range frames[0].Fields {
		require.NotNil(t, field)
		assert.NotEqual(t, "count", field.Name)
	}
}

func TestEventTableColumnsStayAlignedWithMultipleFramesPerProperty(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	eventUUID := uuid.New()
	events := []schemas.Event{{
		UUID:          eventUUID,
		AssetUUID:     uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(0, 0).UTC(),
	}}
	eventTypes := []schemas.EventType{{BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "batch"}}}

	makeAssetPropertyFrame := func(value float64, status string) *data.Frame {
		frame := data.NewFrame("",
			data.NewField("time", nil, []time.Time{time.Unix(10, 0).UTC()}),
			data.NewField(valueFieldName, nil, []*float64{&value}),
		)
		frame.Meta = &data.FrameMeta{
			Custom: map[string]interface{}{
				"AssetProperty": "temperature",
				"Labels":        map[string]interface{}{"status": status},
			},
		}
		return frame
	}

	frames, err := EventQueryResultToDataFrame(false, false, nil, events, eventTypes, nil,
		map[string]struct{}{},
		map[string]data.FieldType{"temperature": data.FieldTypeNullableFloat64},
		map[uuid.UUID]data.Frames{eventUUID: {
			makeAssetPropertyFrame(1.0, "Good"),
			makeAssetPropertyFrame(2.0, "Bad"),
		}})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	rowCounts := map[string]int{}
	for _, field := range frames[0].Fields {
		rowCounts[field.Name] = field.Len()
	}
	for name, count := range rowCounts {
		assert.Equal(t, 1, count, "field %q must have exactly one row per event", name)
	}
}

// buildSimpleFieldsForEvent must fall back to a nullable string column for
// unknown property datatypes instead of building a []interface{} field that
// data.NewField rejects with a panic. Any datatype value other than
// number/boolean/string (legacy empty value, future historian datatype) would
// otherwise panic every simple event query.
func TestUnknownEventPropertyDatatypeDoesNotPanic(t *testing.T) {
	t.Parallel()

	assert.NotPanics(t, func() {
		buildSimpleFieldsForEvent("", []schemas.EventTypeProperty{{
			BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "when"},
			Datatype:  "datetime", // not one of the three known datatypes
			Type:      schemas.EventTypePropertyTypeSimple,
		}}, nil)
	})
}

// eventsWithDurationProperty returns an event type with a simple number
// property named like the built-in Duration column, and two 60s events whose
// Duration property holds 5.
func eventsWithDurationProperty() (schemas.EventType, []schemas.EventTypeProperty, []schemas.Event) {
	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "batch"}}
	properties := []schemas.EventTypeProperty{
		{
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: DurationColumnName},
			Datatype:      schemas.EventTypePropertyDatatypeNumber,
			Type:          schemas.EventTypePropertyTypeSimple,
			EventTypeUUID: eventType.UUID,
		},
		{
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: "density"},
			Datatype:      schemas.EventTypePropertyDatatypeNumber,
			Type:          schemas.EventTypePropertyTypeSimple,
			EventTypeUUID: eventType.UUID,
		},
	}

	startTime := time.Unix(0, 0).UTC()
	stopTime := startTime.Add(time.Minute)
	events := make([]schemas.Event, 0, 2)
	for range 2 {
		events = append(events, schemas.Event{
			UUID:          uuid.New(),
			AssetUUID:     uuid.New(),
			EventTypeUUID: eventType.UUID,
			StartTime:     startTime,
			StopTime:      &stopTime,
			Properties: &schemas.EventProperties{
				Properties: schemas.Attributes{DurationColumnName: 5.0, "density": 1.2},
			},
		})
	}

	return eventType, properties, events
}

// concreteFloats returns the values of a nullable float64 field and fails the
// test on a missing field or a nil value.
func concreteFloats(t *testing.T, frame *data.Frame, name string) []float64 {
	t.Helper()
	field, idx := frame.FieldByName(name)
	require.NotEqual(t, -1, idx, "missing field %q in frame %q", name, frame.Name)
	values := make([]float64, 0, field.Len())
	for i := range field.Len() {
		v, ok := field.At(i).(*float64)
		require.True(t, ok && v != nil, "field %q row %d is not a float", name, i)
		values = append(values, *v)
	}
	return values
}

// A property named like a built-in column must not write into that column when
// it is not selected. Otherwise every event appends a second value to the
// built-in column and Grafana rejects the frame with "frame has different field
// lengths" (bug 38222).
func TestEventTableUnselectedPropertyNamedLikeBuiltInColumn(t *testing.T) {
	t.Parallel()

	eventType, properties, events := eventsWithDurationProperty()
	frames, err := EventQueryResultToDataFrame(false, false, nil, events, []schemas.EventType{eventType}, properties,
		map[string]struct{}{"density": {}}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	rowLen, err := frames[0].RowLen()
	require.NoError(t, err)
	assert.Equal(t, 2, rowLen)
	assert.Equal(t, []float64{60, 60}, concreteFloats(t, frames[0], DurationColumnName))
}

// A selected property named like a built-in column gets its own column, and
// the built-in column keeps the event duration.
func TestEventTableSelectedPropertyNamedLikeBuiltInColumn(t *testing.T) {
	t.Parallel()

	eventType, properties, events := eventsWithDurationProperty()
	frames, err := EventQueryResultToDataFrame(false, false, nil, events, []schemas.EventType{eventType}, properties,
		map[string]struct{}{}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	rowLen, err := frames[0].RowLen()
	require.NoError(t, err)
	assert.Equal(t, 2, rowLen)
	assert.Equal(t, []float64{60, 60}, concreteFloats(t, frames[0], DurationColumnName))
	assert.Equal(t, []float64{5, 5}, concreteFloats(t, frames[0], DurationColumnName+propertyColumnSuffix))
}

// The parent columns follow the same rule: a parent event property named like a
// built-in column gets its own Parent_ column next to the built-in one.
func TestEventTableParentPropertyNamedLikeBuiltInColumn(t *testing.T) {
	t.Parallel()

	parentEventType, properties, parentEvents := eventsWithDurationProperty()
	childEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "phase"}}
	childStop := parentEvents[0].StartTime.Add(time.Minute)
	child := schemas.Event{
		UUID:          uuid.New(),
		AssetUUID:     uuid.New(),
		EventTypeUUID: childEventType.UUID,
		StartTime:     parentEvents[0].StartTime,
		StopTime:      &childStop,
		ParentUUID:    &parentEvents[0].UUID,
		Parent:        &parentEvents[0],
	}

	frames, err := EventQueryResultToDataFrame(true, false, nil, []schemas.Event{child},
		[]schemas.EventType{childEventType, parentEventType}, properties,
		map[string]struct{}{}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	rowLen, err := frames[0].RowLen()
	require.NoError(t, err)
	assert.Equal(t, 1, rowLen)
	assert.Equal(t, []float64{60}, concreteFloats(t, frames[0], parentEventPrefix+DurationColumnName))
	assert.Equal(t, []float64{5}, concreteFloats(t, frames[0], parentEventPrefix+DurationColumnName+propertyColumnSuffix))
}

// Historian >= 8.2 validates query parameters against its OpenAPI spec and
// rejects an empty value with 400 'empty value is not allowed'. A statuses
// variable that resolves to "" reaches the event filter as [""], which the form
// encoder writes as "Status=", so the entry must be dropped before the query is
// built.
func TestHandleEventQuery_OmitsStatusFromEmptyVariable(t *testing.T) {
	t.Parallel()

	asset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}

	tests := []struct {
		name     string
		statuses []string
		want     []string
	}{
		{name: "variable resolved to an empty string", statuses: []string{""}, want: nil},
		{name: "one resolved status and one empty variable", statuses: []string{"processed", ""}, want: []string{"processed"}},
		{name: "resolved statuses", statuses: []string{"processed", "open"}, want: []string{"processed", "open"}},
		{name: "no statuses selected", statuses: nil, want: nil},
	}

	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var eventsQuery url.Values
			server := newFakeHistorianServer(t, fakeHistorianData{
				assetsByPath:    map[string]schemas.Asset{asset.AssetPath: asset},
				assetsByUUID:    map[string]schemas.Asset{asset.UUID.String(): asset},
				eventTypesByKey: map[string]schemas.EventType{eventType.Name: eventType},
				allEventTypes:   []schemas.EventType{eventType},
				onEventsRequest: func(r *http.Request) { eventsQuery = r.URL.Query() },
			})
			t.Cleanup(server.Close)

			apiClient, err := api.NewAPIWithToken(server.URL, "test-token", "test-org")
			require.NoError(t, err)
			ds := &HistorianDataSource{API: apiClient}

			startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
			_, err = ds.handleEventQuery(context.Background(), schemas.EventQuery{
				Type:       string(schemas.EventTypePropertyTypeSimple),
				Assets:     []string{asset.AssetPath},
				EventTypes: []string{eventType.Name},
				Statuses:   tt.statuses,
			}, backend.TimeRange{From: startTime, To: startTime.Add(time.Hour)}, time.Minute, 1000, &schemas.HistorianInfo{Version: "v8.1.0"})
			require.NoError(t, err)
			require.NotNil(t, eventsQuery, "the event query must reach /api/events")

			assert.Equal(t, tt.want, eventsQuery["Status"])
		})
	}
}

// Release candidates count as their release, so a Historian 8.2 RC uses the
// POST endpoint too.
func TestHandleEventQueryUsesPostEndpointFromHistorian82(t *testing.T) {
	t.Parallel()

	asset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}

	tests := []struct {
		version    string
		wantMethod string
		wantPath   string
	}{
		{version: "v8.1.3", wantMethod: http.MethodGet, wantPath: "/api/events"},
		{version: "v8.2.0-rc.1", wantMethod: http.MethodPost, wantPath: "/api/events/query"},
		{version: "v8.2.0", wantMethod: http.MethodPost, wantPath: "/api/events/query"},
		{version: "v8.3.1", wantMethod: http.MethodPost, wantPath: "/api/events/query"},
	}

	for i := range tests {
		tt := tests[i]
		t.Run(tt.version, func(t *testing.T) {
			t.Parallel()

			var gotMethod, gotPath string
			server := newFakeHistorianServer(t, fakeHistorianData{
				assetsByPath:    map[string]schemas.Asset{asset.AssetPath: asset},
				assetsByUUID:    map[string]schemas.Asset{asset.UUID.String(): asset},
				eventTypesByKey: map[string]schemas.EventType{eventType.Name: eventType},
				allEventTypes:   []schemas.EventType{eventType},
				onEventsRequest: func(r *http.Request) { gotMethod, gotPath = r.Method, r.URL.Path },
			})
			t.Cleanup(server.Close)

			apiClient, err := api.NewAPIWithToken(server.URL, "test-token", "test-org")
			require.NoError(t, err)
			ds := &HistorianDataSource{API: apiClient}

			startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
			_, err = ds.handleEventQuery(context.Background(), schemas.EventQuery{
				Type:       string(schemas.EventTypePropertyTypeSimple),
				Assets:     []string{asset.AssetPath},
				EventTypes: []string{eventType.Name},
			}, backend.TimeRange{From: startTime, To: startTime.Add(time.Hour)}, time.Minute, 1000, &schemas.HistorianInfo{Version: tt.version})
			require.NoError(t, err)

			assert.Equal(t, tt.wantMethod, gotMethod)
			assert.Equal(t, tt.wantPath, gotPath)
		})
	}
}

// Only simple queries limit the fetched properties to the selection. Periodic
// queries select periodic properties but label each series with every simple
// property, so they need all of them.
func TestHandleEventQueryLimitsFetchedPropertiesForSimpleQueries(t *testing.T) {
	t.Parallel()

	asset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}
	batch := schemas.EventTypeProperty{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "batch"}, EventTypeUUID: eventType.UUID, Type: schemas.EventTypePropertyTypeSimple}
	recipe := schemas.EventTypeProperty{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "recipe"}, EventTypeUUID: eventType.UUID, Type: schemas.EventTypePropertyTypeSimple}

	tests := []struct {
		name       string
		queryType  schemas.PropertyType
		properties []string
		want       []string
	}{
		{name: "simple query", queryType: schemas.EventTypePropertyTypeSimple, properties: []string{"batch"}, want: []string{batch.UUID.String()}},
		{name: "simple query selecting by property UUID", queryType: schemas.EventTypePropertyTypeSimple, properties: []string{recipe.UUID.String()}, want: []string{recipe.UUID.String()}},
		{name: "simple query without a selection", queryType: schemas.EventTypePropertyTypeSimple, want: nil},
		{name: "periodic query", queryType: schemas.EventTypePropertyTypePeriodic, properties: []string{"profile"}, want: nil},
	}

	for i := range tests {
		tt := tests[i]
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			var gotBody struct{ IncludedEventPropertyUUIDs []string }
			server := newFakeHistorianServer(t, fakeHistorianData{
				assetsByPath:        map[string]schemas.Asset{asset.AssetPath: asset},
				assetsByUUID:        map[string]schemas.Asset{asset.UUID.String(): asset},
				eventTypesByKey:     map[string]schemas.EventType{eventType.Name: eventType},
				allEventTypes:       []schemas.EventType{eventType},
				eventTypeProperties: []schemas.EventTypeProperty{batch, recipe},
				onEventsRequest:     func(r *http.Request) { _ = json.NewDecoder(r.Body).Decode(&gotBody) },
			})
			t.Cleanup(server.Close)

			apiClient, err := api.NewAPIWithToken(server.URL, "test-token", "test-org")
			require.NoError(t, err)
			ds := &HistorianDataSource{API: apiClient}

			startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
			_, err = ds.handleEventQuery(context.Background(), schemas.EventQuery{
				Type:       string(tt.queryType),
				Assets:     []string{asset.AssetPath},
				EventTypes: []string{eventType.Name},
				Properties: tt.properties,
			}, backend.TimeRange{From: startTime, To: startTime.Add(time.Hour)}, time.Minute, 1000, &schemas.HistorianInfo{Version: "v8.3.0"})
			require.NoError(t, err)

			assert.ElementsMatch(t, tt.want, gotBody.IncludedEventPropertyUUIDs)
		})
	}
}

func TestHandleEventQueryPassesMatchModeToHistorian(t *testing.T) {
	t.Parallel()

	asset := schemas.Asset{
		BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "machine"},
		AssetPath: `\\site\\machine`,
	}
	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Batch"}}

	var gotBody struct{ Filter map[string]interface{} }
	server := newFakeHistorianServer(t, fakeHistorianData{
		assetsByPath:    map[string]schemas.Asset{asset.AssetPath: asset},
		assetsByUUID:    map[string]schemas.Asset{asset.UUID.String(): asset},
		eventTypesByKey: map[string]schemas.EventType{eventType.Name: eventType},
		allEventTypes:   []schemas.EventType{eventType},
		onEventsRequest: func(r *http.Request) { _ = json.NewDecoder(r.Body).Decode(&gotBody) },
	})
	t.Cleanup(server.Close)

	apiClient, err := api.NewAPIWithToken(server.URL, "test-token", "test-org")
	require.NoError(t, err)
	ds := &HistorianDataSource{API: apiClient}

	startTime := time.Date(2026, 4, 30, 12, 0, 0, 0, time.UTC)
	_, err = ds.handleEventQuery(context.Background(), schemas.EventQuery{
		Type:       string(schemas.EventTypePropertyTypeSimple),
		Assets:     []string{asset.AssetPath},
		EventTypes: []string{eventType.Name},
		MatchMode:  "overlapping",
	}, backend.TimeRange{From: startTime, To: startTime.Add(time.Hour)}, time.Minute, 1000, &schemas.HistorianInfo{Version: "v8.4.0"})
	require.NoError(t, err)

	assert.Equal(t, "overlapping", gotBody.Filter["MatchMode"])
}
