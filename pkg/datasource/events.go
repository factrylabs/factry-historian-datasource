package datasource

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/factrylabs/factry-historian-datasource.git/pkg/util"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/data"
)

// Constants for the event frames
const (
	StartTimeColumnName       = "StartTime"
	StopTimeColumnName        = "StopTime"
	AssetUUIDColumnName       = "AssetUUID"
	AssetColumnName           = "Asset"
	AssetPathColumnName       = "AssetPath"
	DurationColumnName        = "Duration"
	PropertyColumnName        = "Property"
	EventTypeColumnName       = "EventType"
	EventUUIDColumnName       = "EventUUID"
	ParentEventUUIDColumnName = "ParentEventUUID"
	EventTypeUUIDColumnName   = "EventTypeUUID"
	EventNameColumnName       = "EventName"

	parentEventPrefix = "Parent_"

	// propertyColumnSuffix is appended to an event property column whose name
	// matches a built-in event column, so both can live in the same frame
	propertyColumnSuffix = " (property)"
)

// builtInEventColumnNames are the columns every simple event frame starts with
var builtInEventColumnNames = map[string]struct{}{
	EventUUIDColumnName:       {},
	ParentEventUUIDColumnName: {},
	AssetUUIDColumnName:       {},
	EventTypeUUIDColumnName:   {},
	AssetColumnName:           {},
	AssetPathColumnName:       {},
	EventTypeColumnName:       {},
	EventNameColumnName:       {},
	StartTimeColumnName:       {},
	StopTimeColumnName:        {},
	DurationColumnName:        {},
}

// propertyColumnName returns the column name of an event property in a simple
// event frame
func propertyColumnName(prefix string, propertyName string) string {
	if _, ok := builtInEventColumnNames[propertyName]; ok {
		return prefix + propertyName + propertyColumnSuffix
	}
	return prefix + propertyName
}

// EventQueryResultToDataFrame converts a event query result to data frames
func EventQueryResultToDataFrame(includeParentInfo bool, multipleAssetsSelected bool, assets []schemas.Asset, events []schemas.Event, eventTypes []schemas.EventType, eventTypeProperties []schemas.EventTypeProperty, selectedProperties map[string]struct{}, assetPropertyFieldTypes map[string]data.FieldType, eventAssetPropertyFrames map[uuid.UUID]data.Frames) (data.Frames, error) {
	dataFrames := data.Frames{}
	groupedEvents := map[uuid.UUID][]schemas.Event{}
	eventTypePropertiesForEventType := map[uuid.UUID][]schemas.EventTypeProperty{}
	eventTypesByUUID := map[uuid.UUID]schemas.EventType{}
	for _, eventType := range eventTypes {
		eventTypesByUUID[eventType.UUID] = eventType
		eventTypePropertiesForEventType[eventType.UUID] = []schemas.EventTypeProperty{}
		for _, eventTypeProperty := range eventTypeProperties {
			if eventTypeProperty.EventTypeUUID != eventType.UUID {
				continue
			}

			eventTypePropertiesForEventType[eventType.UUID] = append(eventTypePropertiesForEventType[eventType.UUID], eventTypeProperty)
		}
	}

	for i := range events {
		groupedEvents[events[i].EventTypeUUID] = append(groupedEvents[events[i].EventTypeUUID], events[i])
	}

	for eventTypeUUID, groupedEvents := range groupedEvents {
		dataFrames = append(dataFrames, dataFrameForEventType(includeParentInfo, multipleAssetsSelected, assets, eventTypesByUUID[eventTypeUUID], selectedProperties, eventTypesByUUID, groupedEvents, eventTypePropertiesForEventType, assetPropertyFieldTypes, eventAssetPropertyFrames))
	}

	return dataFrames, nil
}

// eventFrameColumn is used to keep track of the columns in the event frame
type eventFrameColumn struct {
	Field     *data.Field
	Name      string
	EventUUID uuid.UUID
}

// EventQueryResultToTrendDataFrame converts a event query result to data frames
func EventQueryResultToTrendDataFrame(includeParentInfo bool, assets []schemas.Asset, events []schemas.Event, eventTypes map[uuid.UUID]schemas.EventType, eventTypePropertiesForEventType map[uuid.UUID][]schemas.EventTypeProperty, selectedProperties map[string]struct{}, eventAssetPropertyFrames map[uuid.UUID]data.Frames, byDimension bool, namePrefix string) (data.Frames, error) {
	uuidToAssetMap := make(map[uuid.UUID]schemas.Asset)
	for _, asset := range assets {
		uuidToAssetMap[asset.UUID] = asset
	}

	simpleEventTypeProperties := []schemas.EventTypeProperty{}
	periodicEventTypeProperties := []schemas.EventTypeProperty{}

	for _, eventType := range eventTypes {
		eventTypeProperties := eventTypePropertiesForEventType[eventType.UUID]
		for _, eventTypeProperty := range eventTypeProperties {
			if (!byDimension && eventTypeProperty.Type == schemas.EventTypePropertyTypePeriodic) || eventTypeProperty.Type == schemas.EventTypePropertyTypePeriodicWithDimension {
				if _, ok := selectedProperties[eventTypeProperty.Name]; len(selectedProperties) == 0 || ok {
					periodicEventTypeProperties = append(periodicEventTypeProperties, eventTypeProperty)
				} else if _, ok := selectedProperties[eventTypeProperty.UUID.String()]; len(selectedProperties) == 0 || ok {
					periodicEventTypeProperties = append(periodicEventTypeProperties, eventTypeProperty)
				}
			}
			if eventTypeProperty.Type == schemas.EventTypePropertyTypeSimple {
				simpleEventTypeProperties = append(simpleEventTypeProperties, eventTypeProperty)
			}
		}
	}

	periodicPropertyData := map[float64]map[eventFrameColumn]interface{}{}
	assetPropertyData := map[float64]map[eventFrameColumn]interface{}{}
	columns := []eventFrameColumn{}
	assetPropertyColumns := []eventFrameColumn{}

	for i := range events {
		eventNameLabel := eventName(events[i].Name)
		eventLabels := data.Labels{}
		for j := range simpleEventTypeProperties {
			name := simpleEventTypeProperties[j].Name
			if events[i].Properties == nil {
				break
			}

			if value, ok := events[i].Properties.Properties[name]; ok {
				eventLabels[propertyLabelName("", name)] = fmt.Sprintf("%v", value)
			}
		}

		eventLabels[AssetPathColumnName] = getAssetPath(uuidToAssetMap, events[i].AssetUUID)
		eventLabels[AssetColumnName] = uuidToAssetMap[events[i].AssetUUID].Name
		eventLabels[EventTypeColumnName] = eventTypes[events[i].EventTypeUUID].Name
		eventLabels[EventNameColumnName] = eventNameLabel
		eventLabels[StartTimeColumnName] = events[i].StartTime.Format(time.RFC3339)
		eventLabels[StopTimeColumnName] = ""
		eventLabels[EventUUIDColumnName] = events[i].UUID.String()
		eventLabels[EventTypeUUIDColumnName] = events[i].EventTypeUUID.String()
		eventLabels[AssetUUIDColumnName] = events[i].AssetUUID.String()
		if events[i].StopTime != nil {
			eventLabels[StopTimeColumnName] = events[i].StopTime.Format(time.RFC3339)
		}
		if events[i].ParentUUID != nil {
			eventLabels[ParentEventUUIDColumnName] = events[i].ParentUUID.String()
		}

		for j := range periodicEventTypeProperties {
			if events[i].EventTypeUUID != periodicEventTypeProperties[j].EventTypeUUID {
				continue
			}

			labels := data.Labels{}
			maps.Copy(labels, eventLabels)
			periodicPropertyValues := util.PeriodicPropertyValues{}
			if events[i].Properties == nil {
				continue
			}

			if err := events[i].Properties.Properties.Get(periodicEventTypeProperties[j].Name, &periodicPropertyValues); err != nil {
				continue
			}

			identifier := eventFrameColumn{
				Name:      periodicEventTypeProperties[j].UUID.String(),
				EventUUID: events[i].UUID,
			}

			labels[PropertyColumnName] = periodicEventTypeProperties[j].Name

			name := fmt.Sprintf("%s (%s)", periodicEventTypeProperties[j].Name, events[i].UUID)
			name = namePrefix + name

			// Add parent event details as labels if `includeParentInfo` is true
			if includeParentInfo && events[i].Parent != nil {
				parentEvent := *events[i].Parent
				parentType := eventTypes[parentEvent.EventTypeUUID]
				parentPrefix := parentEventPrefix

				// Add parent event details
				labels[parentPrefix+EventUUIDColumnName] = parentEvent.UUID.String()
				labels[parentPrefix+StartTimeColumnName] = parentEvent.StartTime.Format(time.RFC3339)
				labels[parentPrefix+StopTimeColumnName] = ""
				if parentEvent.StopTime != nil {
					labels[parentPrefix+StopTimeColumnName] = parentEvent.StopTime.Format(time.RFC3339)
				}
				labels[parentPrefix+AssetUUIDColumnName] = parentEvent.AssetUUID.String()
				labels[parentPrefix+AssetColumnName] = uuidToAssetMap[parentEvent.AssetUUID].Name
				labels[parentPrefix+AssetPathColumnName] = getAssetPath(uuidToAssetMap, parentEvent.AssetUUID)
				labels[parentPrefix+EventTypeUUIDColumnName] = parentEvent.EventTypeUUID.String()
				labels[parentPrefix+EventTypeColumnName] = parentType.Name
				labels[parentPrefix+EventNameColumnName] = eventName(parentEvent.Name)

				// Add parent event properties
				for _, parentProperty := range eventTypePropertiesForEventType[parentEvent.EventTypeUUID] {
					if parentProperty.Type == schemas.EventTypePropertyTypePeriodic {
						continue
					}

					labelName := propertyLabelName(parentPrefix, parentProperty.Name)
					if parentEvent.Properties == nil || parentEvent.Properties.Properties == nil {
						labels[labelName] = ""
						continue
					}

					if value, ok := parentEvent.Properties.Properties[parentProperty.Name]; ok {
						labels[labelName] = fmt.Sprintf("%v", value)
					} else {
						labels[labelName] = ""
					}
				}
			}

			switch periodicEventTypeProperties[j].Datatype {
			case schemas.EventTypePropertyDatatypeBool:
				identifier.Field = data.NewField(name, labels, []*bool{})
			case schemas.EventTypePropertyDatatypeNumber:
				identifier.Field = data.NewField(name, labels, []*float64{})
			case schemas.EventTypePropertyDatatypeString:
				identifier.Field = data.NewField(name, labels, []*string{})
			default:
				continue
			}

			setUOMFieldConfig(identifier.Field, periodicEventTypeProperties[j])
			columns = append(columns, identifier)

			for offset, value := range periodicPropertyValues.ValuesByOffset {
				if byDimension {
					if dimensionValue, ok := periodicPropertyValues.DimensionValuesByOffset[offset].(float64); ok {
						offset = dimensionValue
					}
				}

				if _, ok := periodicPropertyData[offset]; !ok {
					periodicPropertyData[offset] = map[eventFrameColumn]interface{}{}
				}
				periodicPropertyData[offset][identifier] = value
			}
		}

		assetPropertyFrames := eventAssetPropertyFrames[events[i].UUID]
		for _, assetPropertyFrame := range assetPropertyFrames {
			labels := data.Labels{}
			maps.Copy(labels, eventLabels)

			timeField, found := assetPropertyFrame.FieldByName("time")
			if found == -1 {
				continue
			}
			valueField, found := assetPropertyFrame.FieldByName("value")
			if found == -1 || !isAssetPropertyValueType(valueField.Type()) {
				continue
			}

			propertyName := getMetaValueFromFrame(assetPropertyFrame, "AssetProperty")
			labels[PropertyColumnName] = propertyName
			name := fmt.Sprintf("%s (%s)", propertyName, events[i].UUID)
			valueField.Name = name

			identifier := eventFrameColumn{
				Name:      valueField.Name,
				EventUUID: events[i].UUID,
			}
			displayName, unit := name, ""
			if valueField.Config != nil {
				displayName, unit = valueField.Config.DisplayNameFromDS, valueField.Config.Unit
			}
			switch valueField.Type() {
			case data.FieldTypeNullableFloat64:
				identifier.Field = data.NewField(displayName, labels, []*float64{})
			case data.FieldTypeNullableString:
				identifier.Field = data.NewField(displayName, labels, []*string{})
			case data.FieldTypeNullableBool:
				identifier.Field = data.NewField(displayName, labels, []*bool{})
			}
			identifier.Field.Config = &data.FieldConfig{
				Unit: unit,
			}

			// Separate asset properties when using dimension-based queries
			if byDimension {
				assetPropertyColumns = append(assetPropertyColumns, identifier)

				for k := 0; k < timeField.Len(); k++ {
					timestamp, ok := timeField.At(k).(time.Time)
					if !ok {
						continue
					}

					offset := timestamp.Sub(events[i].StartTime).Seconds()
					if _, ok := assetPropertyData[offset]; !ok {
						assetPropertyData[offset] = map[eventFrameColumn]interface{}{}
					}
					assetPropertyData[offset][identifier] = valueField.CopyAt(k)
				}
			} else {
				columns = append(columns, identifier)

				for k := 0; k < timeField.Len(); k++ {
					timestamp, ok := timeField.At(k).(time.Time)
					if !ok {
						continue
					}

					offset := timestamp.Sub(events[i].StartTime).Seconds()
					if _, ok := periodicPropertyData[offset]; !ok {
						periodicPropertyData[offset] = map[eventFrameColumn]interface{}{}
					}
					periodicPropertyData[offset][identifier] = valueField.CopyAt(k)
				}
			}
		}
	}

	resultFrames := data.Frames{}

	// Build dimension/periodic property frame
	fields := []*data.Field{
		data.NewField("Offset", nil, []float64{}),
	}

	if !byDimension {
		fields[0].Config = &data.FieldConfig{
			Unit: "dtdhms",
		}
	}

	offsets := slices.Sorted(maps.Keys(periodicPropertyData))

	for _, offset := range offsets {
		fields[0].Append(offset)
	}

	for i := range columns {
		fields = append(fields, columns[i].Field)

		for _, offset := range offsets {
			addValueToField(columns[i].Field, periodicPropertyData[offset][columns[i]])
		}
	}

	resultFrames = append(resultFrames, data.NewFrame("Result", fields...))

	// Build separate time-based asset property frame when using dimensions
	if byDimension && len(assetPropertyColumns) > 0 {
		assetFields := []*data.Field{
			data.NewField("Time Offset", nil, []float64{}).SetConfig(&data.FieldConfig{
				Unit: "dtdhms",
			}),
		}

		assetOffsets := slices.Sorted(maps.Keys(assetPropertyData))

		for _, offset := range assetOffsets {
			assetFields[0].Append(offset)
		}

		for i := range assetPropertyColumns {
			assetFields = append(assetFields, assetPropertyColumns[i].Field)

			for _, offset := range assetOffsets {
				addValueToField(assetPropertyColumns[i].Field, assetPropertyData[offset][assetPropertyColumns[i]])
			}
		}

		resultFrames = append(resultFrames, data.NewFrame("Asset Properties (Time-based)", assetFields...))
	}

	return resultFrames, nil
}

func buildSimpleFieldsForEvent(prefix string, eventTypeProperties []schemas.EventTypeProperty, selectedProperties map[string]struct{}) []*data.Field {
	fields := []*data.Field{
		data.NewField(prefix+EventUUIDColumnName, nil, []*string{}),
		data.NewField(prefix+ParentEventUUIDColumnName, nil, []string{}),
		data.NewField(prefix+AssetUUIDColumnName, nil, []*string{}),
		data.NewField(prefix+EventTypeUUIDColumnName, nil, []*string{}),
		data.NewField(prefix+AssetColumnName, nil, []*string{}),
		data.NewField(prefix+AssetPathColumnName, nil, []*string{}),
		data.NewField(prefix+EventTypeColumnName, nil, []*string{}),
		data.NewField(prefix+EventNameColumnName, nil, []*string{}),
		data.NewField(prefix+StartTimeColumnName, nil, []*time.Time{}),
		data.NewField(prefix+StopTimeColumnName, nil, []*time.Time{}),
		data.NewField(prefix+DurationColumnName, nil, []*float64{}).SetConfig(&data.FieldConfig{
			Unit: "dtdhms",
		}),
	}

	for _, parentEventTypeProperty := range eventTypeProperties {
		if parentEventTypeProperty.Type == schemas.EventTypePropertyTypePeriodic {
			continue
		}

		if len(selectedProperties) > 0 {
			if _, ok := selectedProperties[parentEventTypeProperty.Name]; !ok {
				if _, ok := selectedProperties[parentEventTypeProperty.UUID.String()]; !ok {
					continue
				}
			}
		}

		parentPropertyFieldName := propertyColumnName(prefix, parentEventTypeProperty.Name)
		var parentField *data.Field
		switch parentEventTypeProperty.Datatype {
		case schemas.EventTypePropertyDatatypeBool:
			parentField = data.NewField(parentPropertyFieldName, nil, []*bool{})
		case schemas.EventTypePropertyDatatypeNumber:
			parentField = data.NewField(parentPropertyFieldName, nil, []*float64{})
		case schemas.EventTypePropertyDatatypeString:
			parentField = data.NewField(parentPropertyFieldName, nil, []*string{})
		default:
			// Unknown datatypes fall back to a nullable string column
			parentField = data.NewField(parentPropertyFieldName, nil, []*string{})
		}
		fields = append(fields, parentField)
	}
	return fields
}

// propertyLabelName returns the label name of a simple event property in a
// trend frame. A property named EventName gets the column suffix, so it does not
// overwrite the event name label.
func propertyLabelName(prefix string, propertyName string) string {
	if propertyName == EventNameColumnName {
		return prefix + propertyName + propertyColumnSuffix
	}
	return prefix + propertyName
}

// eventName returns the name of an event, or "" for an unnamed event
func eventName(name *string) string {
	if name == nil {
		return ""
	}
	return *name
}

func fillFields(prefix string, fieldByColumn map[string]*data.Field, event *schemas.Event, uuidToAssetMap map[uuid.UUID]schemas.Asset, eventType schemas.EventType, eventTypeProperties []schemas.EventTypeProperty) {
	parentUUID := ""
	if event.ParentUUID != nil {
		parentUUID = event.ParentUUID.String()
	}
	addValueToField(fieldByColumn[prefix+EventUUIDColumnName], event.UUID.String())
	addValueToField(fieldByColumn[prefix+ParentEventUUIDColumnName], parentUUID)
	addValueToField(fieldByColumn[prefix+AssetUUIDColumnName], event.AssetUUID.String())
	addValueToField(fieldByColumn[prefix+EventTypeUUIDColumnName], event.EventTypeUUID.String())
	addValueToField(fieldByColumn[prefix+AssetColumnName], uuidToAssetMap[event.AssetUUID].Name)
	addValueToField(fieldByColumn[prefix+AssetPathColumnName], getAssetPath(uuidToAssetMap, event.AssetUUID))
	addValueToField(fieldByColumn[prefix+EventTypeColumnName], eventType.Name)
	addValueToField(fieldByColumn[prefix+EventNameColumnName], event.Name)
	addValueToField(fieldByColumn[prefix+StartTimeColumnName], &event.StartTime)
	addValueToField(fieldByColumn[prefix+StopTimeColumnName], event.StopTime)

	if event.StopTime != nil {
		duration := event.StopTime.Sub(event.StartTime).Seconds()
		fieldByColumn[prefix+DurationColumnName].Append(&duration)
	} else {
		fieldByColumn[prefix+DurationColumnName].Append(nil)
	}

	for _, eventTypeProperty := range eventTypeProperties {
		if eventTypeProperty.Type == schemas.EventTypePropertyTypePeriodic {
			continue
		}

		field, ok := fieldByColumn[propertyColumnName(prefix, eventTypeProperty.Name)]
		if !ok {
			continue
		}

		if event.Properties == nil {
			addValueToField(field, nil)
			continue
		}

		setUOMFieldConfig(field, eventTypeProperty)
		addValueToField(field, event.Properties.Properties[eventTypeProperty.Name])
	}
}

// appendAssetPropertyValue appends an asset-property value (taken from the
// "value" field of an asset-property frame) to dst, converting between types
// when the declared destination column type differs from the concrete value
// type. It never panics on a type mismatch: unconvertible combinations append
// nil. This guards against asset-property frames whose declared field type and
// concrete element type disagree, which previously caused a recovered
// "interface conversion" panic during event queries.
func appendAssetPropertyValue(dst *data.Field, value interface{}) {
	if value == nil {
		dst.Append(nil)
		return
	}

	switch dst.Type() {
	case data.FieldTypeNullableString:
		dst.Append(nullableStringFromValue(value))
	case data.FieldTypeNullableFloat64:
		if v, ok := value.(*float64); ok {
			dst.Append(v)
			return
		}
		dst.Append((*float64)(nil))
	case data.FieldTypeNullableBool:
		if v, ok := value.(*bool); ok {
			dst.Append(v)
			return
		}
		dst.Append((*bool)(nil))
	default:
		// Asset-property columns are only ever created as nullable
		// string/float64/bool. For any other destination type, only append
		// when the concrete types already match to avoid a panic.
		if dst.Type() == data.FieldTypeFor(value) {
			dst.Append(value)
			return
		}
		dst.Append(nil)
	}
}

// isAssetPropertyValueType reports whether an asset property column can be
// built for a value field of this type.
func isAssetPropertyValueType(fieldType data.FieldType) bool {
	return fieldType == data.FieldTypeNullableFloat64 ||
		fieldType == data.FieldTypeNullableString ||
		fieldType == data.FieldTypeNullableBool
}

// formatPointer formats a non-string pointer value to a *string, returning nil
// for nil pointers.
func formatPointer[T any](v *T) *string {
	if v == nil {
		return nil
	}
	s := fmt.Sprintf("%v", *v)
	return &s
}

// nullableStringFromValue converts a pointer value of any supported type to a
// *string, returning nil for nil pointers.
func nullableStringFromValue(value interface{}) *string {
	switch v := value.(type) {
	case *string:
		return v
	case *bool:
		if v == nil {
			return nil
		}
		s := strconv.FormatBool(*v)
		return &s
	case *time.Time:
		if v == nil {
			return nil
		}
		s := v.Format(time.RFC3339)
		return &s
	case *float64:
		return formatPointer(v)
	case *float32:
		return formatPointer(v)
	case *int64:
		return formatPointer(v)
	case *int32:
		return formatPointer(v)
	case *int16:
		return formatPointer(v)
	case *int8:
		return formatPointer(v)
	case *uint64:
		return formatPointer(v)
	case *uint32:
		return formatPointer(v)
	case *uint16:
		return formatPointer(v)
	case *uint8:
		return formatPointer(v)
	default:
		s := fmt.Sprintf("%v", v)
		return &s
	}
}

func dataFrameForEventType(includeParentInfo bool, multipleAssetsSelected bool, assets []schemas.Asset, eventType schemas.EventType, selectedProperties map[string]struct{}, eventTypes map[uuid.UUID]schemas.EventType, events []schemas.Event, eventTypePropertiesForEventType map[uuid.UUID][]schemas.EventTypeProperty, assetPropertyFieldTypes map[string]data.FieldType, eventAssetPropertyFrames map[uuid.UUID]data.Frames) *data.Frame {
	uuidToAssetMap := make(map[uuid.UUID]schemas.Asset)
	for _, asset := range assets {
		uuidToAssetMap[asset.UUID] = asset
	}

	eventTypeProperties := eventTypePropertiesForEventType[eventType.UUID]
	fields := buildSimpleFieldsForEvent("", eventTypeProperties, selectedProperties)

	fieldByColumn := map[string]*data.Field{}
	for _, field := range fields {
		fieldByColumn[field.Name] = field
	}

	for assetProperty := range assetPropertyFieldTypes {
		switch assetPropertyFieldTypes[assetProperty] {
		case data.FieldTypeNullableFloat64:
			fieldByColumn[assetProperty] = data.NewField(assetProperty, nil, []*float64{})
		case data.FieldTypeNullableBool:
			fieldByColumn[assetProperty] = data.NewField(assetProperty, nil, []*bool{})
		case data.FieldTypeNullableString:
			fieldByColumn[assetProperty] = data.NewField(assetProperty, nil, []*string{})
		default:
			continue
		}
		fields = append(fields, fieldByColumn[assetProperty])
	}

	for _, eventTypeProperty := range eventTypeProperties {
		if eventTypeProperty.Type == schemas.EventTypePropertyTypePeriodic {
			continue
		}

		columnName := propertyColumnName("", eventTypeProperty.Name)
		if _, ok := fieldByColumn[columnName]; ok {
			continue
		}

		if len(selectedProperties) > 0 {
			if _, ok := selectedProperties[eventTypeProperty.Name]; !ok {
				if _, ok := selectedProperties[eventTypeProperty.UUID.String()]; !ok {
					continue
				}
			}
		}

		var field *data.Field
		switch eventTypeProperty.Datatype {
		case schemas.EventTypePropertyDatatypeBool:
			field = data.NewField(columnName, nil, []*bool{})
		case schemas.EventTypePropertyDatatypeNumber:
			field = data.NewField(columnName, nil, []*float64{})
		case schemas.EventTypePropertyDatatypeString:
			field = data.NewField(columnName, nil, []*string{})
		default:
			// Unknown datatypes fall back to a nullable string column
			field = data.NewField(columnName, nil, []*string{})
		}

		fields = append(fields, field)
		fieldByColumn[columnName] = field
	}

	parentFields := []*data.Field{}
	parentFieldsAdded := make(map[string]bool) // Track added fields for parent event types

	for i := range events {
		if events[i].ParentUUID != nil && events[i].Parent != nil {
			if includeParentInfo {
				parentEvent := *events[i].Parent
				_, parentEventTypeExists := eventTypes[parentEvent.EventTypeUUID]
				if !parentEventTypeExists {
					continue
				}

				parentPrefix := parentEventPrefix
				if !parentFieldsAdded[parentPrefix] {
					parentFieldsAdded[parentPrefix] = true

					parentFieldsForEventType := buildSimpleFieldsForEvent(parentPrefix, eventTypePropertiesForEventType[parentEvent.EventTypeUUID], selectedProperties)
					for _, parentField := range parentFieldsForEventType {
						fieldByColumn[parentField.Name] = parentField
						parentFields = append(parentFields, parentField)
					}
				}
			}
		}

		fillFields("", fieldByColumn, &events[i], uuidToAssetMap, eventType, eventTypeProperties)
		assetPropertyFrames := eventAssetPropertyFrames[events[i].UUID]
		for assetProperty := range assetPropertyFieldTypes {
			found := false
			field, ok := fieldByColumn[assetProperty]
			if !ok {
				continue
			}
			for _, assetPropertyFrame := range assetPropertyFrames {
				// custom := assetPropertyFrame.Meta.Custom.(map[string]interface{})
				// assetPath := custom["AssetPath"].(string)
				// name := custom["AssetProperty"].(string)
				// fullName := fmt.Sprintf("%s.%s", assetPath, name)
				name, ok := getAssetPropertyFieldName(assetPropertyFrame, multipleAssetsSelected)
				if !ok {
					continue
				}

				if assetProperty != name {
					continue
				}

				valueField, exists := assetPropertyFrame.FieldByName("value")
				if exists == -1 {
					break
				}

				found = true
				if valueField.Len() == 0 {
					field.Append(nil)
					break
				}
				appendAssetPropertyValue(field, valueField.At(0))
				break
			}
			if !found {
				field.Append(nil)
			}
		}
	}

	if includeParentInfo {
		// Populate parent data or append nil for rows without a parent
		for i := range events {
			if events[i].Parent != nil {
				if _, ok := eventTypes[events[i].Parent.EventTypeUUID]; ok {
					parentEvent := *events[i].Parent
					parentEventType := eventTypes[parentEvent.EventTypeUUID]
					parentPrefix := parentEventPrefix

					fillFields(parentPrefix, fieldByColumn, &parentEvent, uuidToAssetMap, parentEventType, eventTypePropertiesForEventType[parentEvent.EventTypeUUID])

					// Append nil for other parent-related fields if there are multiple parent event types
					for otherParentPrefix := range parentFieldsAdded {
						if otherParentPrefix == parentPrefix {
							continue
						}

						for _, field := range fieldByColumn {
							// skip if field is not a parent-related field
							if !strings.HasPrefix(field.Name, otherParentPrefix) {
								continue
							}

							addValueToField(field, nil)
						}
					}
				}
				continue
			}

			// Append nil for all parent-related fields if no parent exists
			for parentPrefix := range parentFieldsAdded {
				for _, parentField := range fieldByColumn {
					if !strings.HasPrefix(parentField.Name, parentPrefix) {
						continue
					}

					addValueToField(parentField, nil)
				}
			}
		}

		fields = append(parentFields, fields...)
	}

	return data.NewFrame(eventType.Name, fields...)
}

func setUOMFieldConfig(field *data.Field, eventTypeProperty schemas.EventTypeProperty) {
	uom := eventTypeProperty.UoM
	if uom == "" {
		return
	}

	field.Config = &data.FieldConfig{
		Unit: uom,
	}
}
