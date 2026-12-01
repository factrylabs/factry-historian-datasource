package datasource

import (
	"testing"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// nullableStrings returns the values of a nullable string field, with nil for
// a null cell, and fails the test on a missing field.
func nullableStrings(t *testing.T, frame *data.Frame, name string) []*string {
	t.Helper()
	field, idx := frame.FieldByName(name)
	require.NotEqual(t, -1, idx, "missing field %q in frame %q", name, frame.Name)
	values := make([]*string, 0, field.Len())
	for i := range field.Len() {
		v, ok := field.At(i).(*string)
		require.True(t, ok, "field %q row %d is not a nullable string", name, i)
		values = append(values, v)
	}
	return values
}

func TestEventTableHasEventNameColumn(t *testing.T) {
	t.Parallel()

	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "batch"}}
	stopTime := time.Unix(60, 0).UTC()
	events := []schemas.Event{
		{UUID: uuid.New(), EventTypeUUID: eventType.UUID, StartTime: time.Unix(0, 0).UTC(), StopTime: &stopTime, Name: new("B-001")},
		{UUID: uuid.New(), EventTypeUUID: eventType.UUID, StartTime: time.Unix(0, 0).UTC(), StopTime: &stopTime},
	}

	frames, err := EventQueryResultToDataFrame(false, false, nil, events, []schemas.EventType{eventType}, nil,
		map[string]struct{}{}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	assert.Equal(t, []*string{new("B-001"), nil}, nullableStrings(t, frames[0], EventNameColumnName))
}

func TestEventTableHasParentEventNameColumn(t *testing.T) {
	t.Parallel()

	parentEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "batch"}}
	childEventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "phase"}}
	parent := schemas.Event{UUID: uuid.New(), EventTypeUUID: parentEventType.UUID, StartTime: time.Unix(0, 0).UTC(), Name: new("B-001")}
	child := schemas.Event{
		UUID:          uuid.New(),
		EventTypeUUID: childEventType.UUID,
		StartTime:     time.Unix(0, 0).UTC(),
		ParentUUID:    &parent.UUID,
		Parent:        &parent,
	}

	frames, err := EventQueryResultToDataFrame(true, false, nil, []schemas.Event{child},
		[]schemas.EventType{childEventType, parentEventType}, nil,
		map[string]struct{}{}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	assert.Equal(t, []*string{nil}, nullableStrings(t, frames[0], EventNameColumnName))
	assert.Equal(t, []*string{new("B-001")}, nullableStrings(t, frames[0], parentEventPrefix+EventNameColumnName))
}

// A property named EventName keeps its value in its own column, like a
// property named after any other built-in column.
func TestEventTablePropertyNamedLikeEventNameColumn(t *testing.T) {
	t.Parallel()

	eventType := schemas.EventType{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "batch"}}
	properties := []schemas.EventTypeProperty{{
		BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: EventNameColumnName},
		Datatype:      schemas.EventTypePropertyDatatypeString,
		Type:          schemas.EventTypePropertyTypeSimple,
		EventTypeUUID: eventType.UUID,
	}}
	events := []schemas.Event{{
		UUID:          uuid.New(),
		EventTypeUUID: eventType.UUID,
		StartTime:     time.Unix(0, 0).UTC(),
		Name:          new("B-001"),
		Properties:    &schemas.EventProperties{Properties: schemas.Attributes{EventNameColumnName: "legacy"}},
	}}

	frames, err := EventQueryResultToDataFrame(false, false, nil, events, []schemas.EventType{eventType}, properties,
		map[string]struct{}{}, map[string]data.FieldType{}, map[uuid.UUID]data.Frames{})
	require.NoError(t, err)
	require.Len(t, frames, 1)

	rowLen, err := frames[0].RowLen()
	require.NoError(t, err)
	assert.Equal(t, 1, rowLen)
	assert.Equal(t, []*string{new("B-001")}, nullableStrings(t, frames[0], EventNameColumnName))
	assert.Equal(t, []*string{new("legacy")}, nullableStrings(t, frames[0], EventNameColumnName+propertyColumnSuffix))
}

// The EventName labels hold the event names, also when the event types have a
// simple property named EventName, whose value goes to its own label.
func TestTrendFrameHasEventNameLabels(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	parentEventTypeUUID := uuid.New()
	parent := schemas.Event{
		UUID:          uuid.New(),
		EventTypeUUID: parentEventTypeUUID,
		StartTime:     time.Unix(0, 0).UTC(),
		Name:          new("B-001"),
		Properties:    &schemas.EventProperties{Properties: schemas.Attributes{EventNameColumnName: "parent-legacy"}},
	}
	event := schemas.Event{
		UUID:          uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(100, 0).UTC(),
		Name:          new("B-001.1"),
		Parent:        &parent,
		Properties: &schemas.EventProperties{
			Properties: schemas.Attributes{
				"profile": map[string]interface{}{
					"t": []interface{}{0.0, 1.0},
					"v": []interface{}{1.0, 2.0},
				},
				EventNameColumnName: "legacy",
			},
		},
	}
	eventTypes := map[uuid.UUID]schemas.EventType{
		eventTypeUUID:       {BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "phase"}},
		parentEventTypeUUID: {BaseModel: schemas.BaseModel{UUID: parentEventTypeUUID, Name: "batch"}},
	}
	properties := map[uuid.UUID][]schemas.EventTypeProperty{
		eventTypeUUID: {{
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: "profile"},
			Datatype:      schemas.EventTypePropertyDatatypeNumber,
			Type:          schemas.EventTypePropertyTypePeriodic,
			EventTypeUUID: eventTypeUUID,
		}, {
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: EventNameColumnName},
			Datatype:      schemas.EventTypePropertyDatatypeString,
			Type:          schemas.EventTypePropertyTypeSimple,
			EventTypeUUID: eventTypeUUID,
		}},
		parentEventTypeUUID: {{
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: EventNameColumnName},
			Datatype:      schemas.EventTypePropertyDatatypeString,
			Type:          schemas.EventTypePropertyTypeSimple,
			EventTypeUUID: parentEventTypeUUID,
		}},
	}

	frames, err := EventQueryResultToTrendDataFrame(true, nil, []schemas.Event{event}, eventTypes,
		properties, map[string]struct{}{}, map[uuid.UUID]data.Frames{}, false, "")
	require.NoError(t, err)
	require.Len(t, frames, 1)
	require.Len(t, frames[0].Fields, 2)

	labels := frames[0].Fields[1].Labels
	assert.Equal(t, "B-001.1", labels[EventNameColumnName])
	assert.Equal(t, "B-001", labels[parentEventPrefix+EventNameColumnName])
	assert.Equal(t, "legacy", labels[EventNameColumnName+propertyColumnSuffix])
	assert.Equal(t, "parent-legacy", labels[parentEventPrefix+EventNameColumnName+propertyColumnSuffix])
}

func TestTrendFrameUnnamedEventHasEmptyEventNameLabel(t *testing.T) {
	t.Parallel()

	eventTypeUUID := uuid.New()
	event := schemas.Event{
		UUID:          uuid.New(),
		EventTypeUUID: eventTypeUUID,
		StartTime:     time.Unix(100, 0).UTC(),
		Properties: &schemas.EventProperties{
			Properties: schemas.Attributes{
				"profile": map[string]interface{}{"t": []interface{}{0.0}, "v": []interface{}{1.0}},
			},
		},
	}
	eventTypes := map[uuid.UUID]schemas.EventType{
		eventTypeUUID: {BaseModel: schemas.BaseModel{UUID: eventTypeUUID, Name: "phase"}},
	}
	properties := map[uuid.UUID][]schemas.EventTypeProperty{
		eventTypeUUID: {{
			BaseModel:     schemas.BaseModel{UUID: uuid.New(), Name: "profile"},
			Datatype:      schemas.EventTypePropertyDatatypeNumber,
			Type:          schemas.EventTypePropertyTypePeriodic,
			EventTypeUUID: eventTypeUUID,
		}},
	}

	frames, err := EventQueryResultToTrendDataFrame(false, nil, []schemas.Event{event}, eventTypes,
		properties, map[string]struct{}{}, map[uuid.UUID]data.Frames{}, false, "")
	require.NoError(t, err)
	require.Len(t, frames, 1)
	require.Len(t, frames[0].Fields, 2)

	name, ok := frames[0].Fields[1].Labels[EventNameColumnName]
	assert.True(t, ok, "an unnamed event still carries the EventName label")
	assert.Empty(t, name)
}
