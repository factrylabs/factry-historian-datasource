package datasource

import (
	"context"
	"fmt"
	"maps"
	"math"
	"net/url"
	"slices"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/factrylabs/factry-historian-datasource.git/pkg/util"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/pkg/errors"
)

func (ds *HistorianDataSource) handleEventQuery(ctx context.Context, eventQuery schemas.EventQuery, timeRange backend.TimeRange, interval time.Duration, seriesLimit int, historianInfo *schemas.HistorianInfo) (data.Frames, error) {
	assets, err := ds.API.GetFilteredAssets(ctx, eventQuery.Assets, historianInfo)
	if err != nil {
		return nil, err
	}

	eventTypes, err := ds.API.GetFilteredEventTypes(ctx, eventQuery.EventTypes, historianInfo)
	if err != nil {
		return nil, err
	}

	allEventTypes, err := ds.API.GetEventTypesCached(ctx, "")
	if err != nil {
		return nil, err
	}

	if len(assets) == 0 || len(eventTypes) == 0 {
		return data.Frames{}, nil
	}

	limit := math.MaxInt
	if eventQuery.Limit > 0 {
		limit = eventQuery.Limit
	}

	var startTime = &timeRange.From
	var stopTime = &timeRange.To

	if eventQuery.OverrideTimeRange {
		startTime = eventQuery.TimeRange.From
		stopTime = eventQuery.TimeRange.To
	}

	filter := schemas.EventFilter{
		StartTime:         startTime,
		StopTime:          stopTime,
		AssetUUIDs:        slices.AppendSeq(make([]uuid.UUID, 0, len(assets)), maps.Keys(assets)),
		EventTypeUUIDs:    slices.AppendSeq(make([]uuid.UUID, 0, len(eventTypes)), maps.Keys(eventTypes)),
		PreloadProperties: true,
		Limit:             limit,
		PropertyFilter:    eventQuery.PropertyFilter,
		Status:            util.DropEmpty(eventQuery.Statuses),
		Ascending:         eventQuery.Ascending,
		MatchMode:         eventQuery.MatchMode,
	}

	// Periodic queries label each series with every simple property, so only simple queries
	// limit the fetched properties.
	if eventQuery.Type == string(schemas.EventTypePropertyTypeSimple) && len(eventQuery.Properties) > 0 {
		filter.Properties, err = ds.selectedEventTypeProperties(ctx, eventTypes, eventQuery.Properties)
		if err != nil {
			return nil, err
		}
	}

	events, err := ds.API.EventQuery(ctx, filter, historianInfo)
	if err != nil {
		return nil, err
	}

	if len(events) == 0 {
		return data.Frames{}, nil
	}

	// get all unique event types from the events
	eventTypeUUIDs := map[uuid.UUID]struct{}{}
	missingParentAssetUUIDs := map[uuid.UUID]struct{}{}
	for i := range events {
		eventTypeUUIDs[events[i].EventTypeUUID] = struct{}{}
		if eventQuery.IncludeParentInfo && events[i].Parent != nil {
			eventTypeUUIDs[events[i].Parent.EventTypeUUID] = struct{}{}
			parentAssetUUID := events[i].Parent.AssetUUID
			if _, ok := assets[parentAssetUUID]; !ok {
				missingParentAssetUUIDs[parentAssetUUID] = struct{}{}
			}
		}
	}

	// Parent events often live on assets that are not part of the user's selected
	// asset filter (e.g. user picks leaf assets, parent event lives on the parent
	// asset). Fetch those assets so the data-frame builders can populate
	// Parent_Asset and Parent_AssetPath instead of leaving them empty.
	parentAssets := map[uuid.UUID]schemas.Asset{}
	if len(missingParentAssetUUIDs) > 0 {
		missingAssetStrings := make([]string, 0, len(missingParentAssetUUIDs))
		for parentAssetUUID := range missingParentAssetUUIDs {
			missingAssetStrings = append(missingAssetStrings, parentAssetUUID.String())
		}
		parentAssets, err = ds.API.GetFilteredAssets(ctx, missingAssetStrings, historianInfo)
		if err != nil {
			return nil, err
		}
	}

	eventTypeQuery := url.Values{}
	// Sorted so the encoded query is stable for a given event-type set.
	util.AddSortedIndexedUUIDs(eventTypeQuery, "EventTypeUUIDs", eventTypeUUIDs)
	if eventQuery.Type == string(schemas.EventTypePropertyTypeSimple) {
		eventTypeQuery.Add("Types[0]", eventQuery.Type)
	}
	eventTypeProperties, err := ds.API.GetEventTypePropertiesCached(ctx, eventTypeQuery.Encode())
	if err != nil {
		return nil, err
	}

	selectedPropertiesSet := map[string]struct{}{}
	for _, property := range eventQuery.Properties {
		selectedPropertiesSet[property] = struct{}{}
	}

	eventAssetPropertyFrames := make(map[uuid.UUID]data.Frames)
	multipleAssetsSelected := len(assets) > 1
	namePrefix := ""
	if eventQuery.QueryAssetProperties && eventQuery.Options != nil {
		// The query name option is only shown when asset properties are fetched.
		namePrefix = queryNamePrefix(*eventQuery.Options)
		assetMeasurementQueryAssets := assets
		if len(eventQuery.OverrideAssets) > 0 {
			assetMeasurementQueryAssets, err = ds.API.GetFilteredAssets(ctx, eventQuery.OverrideAssets, historianInfo)
			if err != nil {
				return nil, err
			}

			multipleAssetsSelected = len(assetMeasurementQueryAssets) > 1
		}
		assetMeasurementQuery := schemas.AssetMeasurementQuery{
			AssetProperties: eventQuery.AssetProperties,
			Options:         *eventQuery.Options,
		}
		assetProperties, err := ds.API.GetAssetPropertiesCached(ctx, "")
		if err != nil {
			return nil, err
		}

		for i := range events {
			var err error
			frames, err := ds.handleEventAssetMeasurementQuery(ctx, eventQuery.Type, events[i], assetMeasurementQuery, assetMeasurementQueryAssets, assetProperties, timeRange, interval, seriesLimit)
			if err != nil {
				return nil, err
			}

			if len(frames) > 0 {
				eventAssetPropertyFrames[events[i].UUID] = frames
			}
		}
	}

	eventTypePropertiesByEventType := map[uuid.UUID][]schemas.EventTypeProperty{}
	for _, eventTypeProperty := range eventTypeProperties {
		if _, ok := eventTypePropertiesByEventType[eventTypeProperty.EventTypeUUID]; !ok {
			eventTypePropertiesByEventType[eventTypeProperty.EventTypeUUID] = []schemas.EventTypeProperty{}
		}
		eventTypePropertiesByEventType[eventTypeProperty.EventTypeUUID] = append(eventTypePropertiesByEventType[eventTypeProperty.EventTypeUUID], eventTypeProperty)
	}

	assetsForFrames := slices.AppendSeq(make([]schemas.Asset, 0, len(assets)+len(parentAssets)), maps.Values(assets))
	assetsForFrames = slices.AppendSeq(assetsForFrames, maps.Values(parentAssets))

	switch eventQuery.Type {
	case string(schemas.EventTypePropertyTypeSimple):
		assetPropertyFieldTypes := getAssetPropertyFieldTypes(eventAssetPropertyFrames, multipleAssetsSelected)
		return EventQueryResultToDataFrame(eventQuery.IncludeParentInfo, multipleAssetsSelected, assetsForFrames, events, allEventTypes, eventTypeProperties, selectedPropertiesSet, assetPropertyFieldTypes, eventAssetPropertyFrames)
	case string(schemas.EventTypePropertyTypePeriodic):
		return EventQueryResultToTrendDataFrame(eventQuery.IncludeParentInfo, assetsForFrames, events, util.ByUUID(allEventTypes), eventTypePropertiesByEventType, selectedPropertiesSet, eventAssetPropertyFrames, false, namePrefix)
	case string(schemas.EventTypePropertyTypePeriodicWithDimension):
		return EventQueryResultToTrendDataFrame(eventQuery.IncludeParentInfo, assetsForFrames, events, util.ByUUID(allEventTypes), eventTypePropertiesByEventType, selectedPropertiesSet, eventAssetPropertyFrames, true, namePrefix)
	default:
		return nil, fmt.Errorf("unsupported event query type %s", eventQuery.Type)
	}
}

func (ds *HistorianDataSource) handleEventAssetMeasurementQuery(ctx context.Context, queryType string, event schemas.Event, assetMeasurementQuery schemas.AssetMeasurementQuery, assets map[uuid.UUID]schemas.Asset, assetProperties []schemas.AssetProperty, timeRange backend.TimeRange, interval time.Duration, seriesLimit int) (data.Frames, error) {
	if assetMeasurementQuery.Options.Aggregation == nil {
		return nil, errors.New("no aggregation specified")
	}

	measurementUUIDs := map[string]struct{}{}
	measurementIndexToPropertyMap := make([]schemas.AssetProperty, 0)

	for _, assetProperty := range selectAssetProperties(assets, assetProperties, assetMeasurementQuery.AssetProperties) {
		// a non-positive seriesLimit means unlimited
		if seriesLimit > 0 && len(measurementUUIDs) >= seriesLimit {
			if _, ok := measurementUUIDs[assetProperty.MeasurementUUID.String()]; !ok {
				break
			}
		}

		measurementUUIDs[assetProperty.MeasurementUUID.String()] = struct{}{}
		measurementIndexToPropertyMap = append(measurementIndexToPropertyMap, assetProperty)
	}

	if len(measurementUUIDs) == 0 {
		return nil, nil
	}

	measurementQuery := schemas.MeasurementQuery{
		Measurements: slices.AppendSeq(make([]string, 0, len(measurementUUIDs)), maps.Keys(measurementUUIDs)),
		Options:      assetMeasurementQuery.Options,
	}

	historianQuery := historianQuery(measurementQuery, timeRange, interval)
	historianQuery.Start = event.StartTime
	historianQuery.End = event.StopTime

	if queryType == "simple" {
		stopTime := time.Now()
		if event.StopTime != nil {
			stopTime = *event.StopTime
		}
		interval := stopTime.Sub(event.StartTime)
		historianQuery.Aggregation.Period = interval.String()
		// The event table shows the first row, whatever the order option is.
		historianQuery.Desc = false
	}

	frames, err := ds.handleQuery(ctx, historianQuery, measurementQuery.Options)
	if err != nil {
		return nil, err
	}

	return sortByStatus(setAssetFrameNames(frames, assets, measurementIndexToPropertyMap, measurementQuery.Options, "")), nil
}

// selectedEventTypeProperties resolves the selected property names or UUIDs to the properties
// of the given event types.
func (ds *HistorianDataSource) selectedEventTypeProperties(ctx context.Context, eventTypes map[uuid.UUID]schemas.EventType, selected []string) ([]schemas.EventTypeProperty, error) {
	query := url.Values{}
	util.AddSortedIndexedUUIDs(query, "EventTypeUUIDs", eventTypes)
	properties, err := ds.API.GetEventTypePropertiesCached(ctx, query.Encode())
	if err != nil {
		return nil, err
	}

	selectedProperties := []schemas.EventTypeProperty{}
	for _, property := range properties {
		if slices.Contains(selected, property.Name) || slices.Contains(selected, property.UUID.String()) {
			selectedProperties = append(selectedProperties, property)
		}
	}
	return selectedProperties, nil
}

func getAssetPropertyFieldTypes(eventAssetPropertyFrames map[uuid.UUID]data.Frames, includeAssetPath bool) map[string]data.FieldType {
	assetPropertyFieldTypes := map[string]data.FieldType{}
	for _, frames := range eventAssetPropertyFrames {
		for _, frame := range frames {
			name, ok := getAssetPropertyFieldName(frame, includeAssetPath)
			if !ok {
				continue
			}

			valueField, idx := frame.FieldByName(valueFieldName)
			if idx == -1 || !isAssetPropertyValueType(valueField.Type()) {
				continue
			}

			fieldType, ok := assetPropertyFieldTypes[name]
			if !ok {
				assetPropertyFieldTypes[name] = valueField.Type()
				continue
			}

			if fieldType != valueField.Type() {
				assetPropertyFieldTypes[name] = data.FieldTypeNullableString
			}
		}
	}
	return assetPropertyFieldTypes
}

func getAssetPropertyFieldName(frame *data.Frame, includeAssetPath bool) (string, bool) {
	if frame == nil || frame.Meta == nil {
		return "", false
	}

	custom, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return "", false
	}

	name, ok := custom["AssetProperty"].(string)
	if !ok {
		return "", false
	}

	if !includeAssetPath {
		return name, true
	}

	assetPath, ok := custom["AssetPath"].(string)
	if !ok {
		return "", false
	}

	return fmt.Sprintf("%s.%s", assetPath, name), true
}
