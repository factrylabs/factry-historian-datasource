package datasource

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/api"
	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/factrylabs/factry-historian-datasource.git/pkg/util"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/grafana/grafana-plugin-sdk-go/experimental/concurrent"
)

// QueryTypes are a list of query types
const (
	QueryTypeQuery = "MeasurementQuery"
	QueryTypeAsset = "AssetMeasurementQuery"
	QueryTypeRaw   = "RawQuery"
	QueryTypeEvent = "EventQuery"
	// QueryTypeLookupTable reads the rows of a lookup table as a table frame. It has no
	// time field: a lookup table is reference data that does not move with the dashboard's
	// time range.
	QueryTypeLookupTable = "LookupTableQuery"
)

// Query is a struct which holds the query
type Query struct {
	Query       json.RawMessage `json:"query"`
	SeriesLimit int             `json:"seriesLimit"`
}

// QueryData handles incoming backend queries
func (ds *HistorianDataSource) QueryData(ctx context.Context, req *backend.QueryDataRequest) (*backend.QueryDataResponse, error) {
	return concurrent.QueryData(ctx, req, func(ctx context.Context, query concurrent.Query) (res backend.DataResponse) {
		return attributeError(ds.queryData(ctx, query.DataQuery))
	}, 10)
}

// attributeError forwards the status code of a failed historian request to
// Grafana. Without it the response only carries the error message, and Grafana
// reports every failure as a 500 caused by the plugin instead of surfacing the
// historian as the source of e.g. a 429 (admission queue full) or a 504 (query
// exceeded timeout).
func attributeError(response backend.DataResponse) backend.DataResponse {
	var httpError *api.HTTPError
	if errors.As(response.Error, &httpError) {
		response.Status = backend.Status(httpError.StatusCode)
		response.ErrorSource = backend.ErrorSourceFromHTTPStatus(httpError.StatusCode)
	}

	return response
}

func (ds *HistorianDataSource) queryData(ctx context.Context, backendQuery backend.DataQuery) backend.DataResponse {
	response := backend.DataResponse{}
	query := Query{}
	if err := json.Unmarshal(backendQuery.JSON, &query); err != nil {
		response.Error = err
		return response
	}

	switch backendQuery.QueryType {
	case QueryTypeAsset:
		assetMeasurementQuery := schemas.AssetMeasurementQuery{}
		if err := json.Unmarshal(query.Query, &assetMeasurementQuery); err != nil {
			return backend.DataResponse{
				Error: err,
			}
		}

		historianInfo, err := ds.API.GetInfoCached(ctx)
		if err != nil {
			response.Error = err
			return response
		}

		response.Frames, response.Error = ds.handleAssetMeasurementQuery(ctx, assetMeasurementQuery, backendQuery.TimeRange, backendQuery.Interval, query.SeriesLimit, &historianInfo)
	case QueryTypeQuery:
		measurementQuery := schemas.MeasurementQuery{}
		if err := json.Unmarshal(query.Query, &measurementQuery); err != nil {
			return backend.DataResponse{
				Error: err,
			}
		}

		measurements, err := ds.getMeasurements(ctx, measurementQuery, query.SeriesLimit)
		if err != nil {
			return backend.DataResponse{
				Error: err,
			}
		}

		measurementQuery.Measurements = measurements
		response.Frames, response.Error = ds.handleMeasurementQuery(ctx, measurementQuery, backendQuery.TimeRange, backendQuery.Interval)
	case QueryTypeLookupTable:
		lookupTableQuery := schemas.LookupTableQuery{}
		if err := json.Unmarshal(query.Query, &lookupTableQuery); err != nil {
			return backend.DataResponse{
				Error: err,
			}
		}

		response.Frames, response.Error = ds.handleLookupTableQuery(ctx, lookupTableQuery)
	case QueryTypeRaw:
		rawQuery := schemas.RawQuery{}
		if err := json.Unmarshal(query.Query, &rawQuery); err != nil {
			return backend.DataResponse{
				Error: err,
			}
		}

		response.Frames, response.Error = ds.handleRawQuery(ctx, rawQuery, backendQuery.TimeRange, backendQuery.Interval)
	case QueryTypeEvent:
		eventQuery := schemas.EventQuery{}
		if err := json.Unmarshal(query.Query, &eventQuery); err != nil {
			return backend.DataResponse{
				Error: err,
			}
		}

		historianInfo, err := ds.API.GetInfoCached(ctx)
		if err != nil {
			response.Error = err
			return response
		}

		response.Frames, response.Error = ds.handleEventQuery(ctx, eventQuery, backendQuery.TimeRange, backendQuery.Interval, query.SeriesLimit, &historianInfo)
	default:
		response.Error = fmt.Errorf("unsupported query type %s", backendQuery.QueryType)
		return response
	}

	// Sort frames in order:
	// * first all frames that have a DisplayNameFromDS set, in alphabetical order
	// * then all frames that don't have one set, in alphabetical order according to the frame name
	slices.SortStableFunc(response.Frames, func(frameI, frameJ *data.Frame) int {
		// Fields in a frame aren't provided in a specific order, so the DisplayNameFromDS can be in any of the fields
		nameI := findDisplayNameFromDS(frameI)
		nameJ := findDisplayNameFromDS(frameJ)

		hasDisplayNameI := nameI != ""
		hasDisplayNameJ := nameJ != ""

		// Compare display names if they both have one set
		if hasDisplayNameI && hasDisplayNameJ {
			return cmp.Compare(nameI, nameJ)
		}

		// Compare frame names if none have a display name set
		if !hasDisplayNameI && !hasDisplayNameJ {
			return cmp.Compare(frameI.Name, frameJ.Name)
		}

		// frames with DisplayNameFromDS are considered greater
		if hasDisplayNameI {
			return 1
		}

		return -1
	})

	return response
}

// selectAssetProperties returns the properties of the given assets that match
// the filter by name or UUID. An empty filter matches all properties. The result
// is sorted by asset path, property name and UUID, so a series limit keeps the
// same series on every query.
func selectAssetProperties(assets map[uuid.UUID]schemas.Asset, assetProperties []schemas.AssetProperty, filter []string) []schemas.AssetProperty {
	selected := make([]schemas.AssetProperty, 0, len(assetProperties))
	for _, assetProperty := range assetProperties {
		if _, ok := assets[assetProperty.AssetUUID]; !ok {
			continue
		}

		assetPropertyUUIDStr := assetProperty.UUID.String()
		if len(filter) == 0 || slices.ContainsFunc(filter, func(s string) bool {
			return s == assetProperty.Name || s == assetPropertyUUIDStr
		}) {
			selected = append(selected, assetProperty)
		}
	}

	slices.SortFunc(selected, func(a, b schemas.AssetProperty) int {
		return cmp.Or(
			cmp.Compare(assets[a.AssetUUID].AssetPath, assets[b.AssetUUID].AssetPath),
			cmp.Compare(a.Name, b.Name),
			cmp.Compare(a.UUID.String(), b.UUID.String()),
		)
	})
	return selected
}

// Return the first non-empty DisplayNameFromDS value found in one of the fields
func findDisplayNameFromDS(frame *data.Frame) string {
	for i := range frame.Fields {
		if frame.Fields[i].Config != nil && frame.Fields[i].Config.DisplayNameFromDS != "" {
			return frame.Fields[i].Config.DisplayNameFromDS
		}
	}

	return ""
}

func (ds *HistorianDataSource) handleAssetMeasurementQuery(ctx context.Context, assetMeasurementQuery schemas.AssetMeasurementQuery, timeRange backend.TimeRange, interval time.Duration, seriesLimit int, historianInfo *schemas.HistorianInfo) (data.Frames, error) {
	assets, err := ds.API.GetFilteredAssets(ctx, assetMeasurementQuery.Assets, historianInfo)
	if err != nil {
		return nil, err
	}

	if len(assets) == 0 {
		return nil, nil
	}

	assetPropertyQuery := url.Values{}

	// Map iteration order is random and the query doubles as the resolution
	// cache key, so the UUIDs go in sorted.
	util.AddSortedIndexedUUIDs(assetPropertyQuery, "AssetUUIDs", assets)

	for i, datatype := range assetMeasurementQuery.Options.Datatypes {
		assetPropertyQuery.Add(fmt.Sprintf("Datatypes[%d]", i), datatype)
	}

	assetProperties, err := ds.API.GetAssetPropertiesCached(ctx, assetPropertyQuery.Encode())
	if err != nil {
		return nil, err
	}

	measurementUUIDs := map[string]struct{}{}
	measurementIndexToPropertyMap := make([]schemas.AssetProperty, 0)

	for _, assetProperty := range selectAssetProperties(assets, assetProperties, assetMeasurementQuery.AssetProperties) {
		measurementUUIDs[assetProperty.MeasurementUUID.String()] = struct{}{}
		measurementIndexToPropertyMap = append(measurementIndexToPropertyMap, assetProperty)
		// a non-positive seriesLimit means unlimited
		if seriesLimit > 0 && len(measurementUUIDs) >= seriesLimit {
			break
		}
	}

	if len(measurementUUIDs) == 0 {
		return nil, nil
	}

	measurementQuery := schemas.MeasurementQuery{
		Measurements: slices.Collect(maps.Keys(measurementUUIDs)),
		Options:      assetMeasurementQuery.Options,
	}

	frames, err := ds.handleQuery(ctx, historianQuery(measurementQuery, timeRange, interval), measurementQuery.Options)
	if err != nil {
		return nil, err
	}

	frames = setAssetFrameNames(frames, assets, measurementIndexToPropertyMap, measurementQuery.Options, ds.displayNameAssets)
	if measurementQuery.Options.MetadataAsLabels {
		setFieldLabels(frames)
	}
	return applyFrameFormat(sortByStatus(frames), measurementQuery.Options.FrameFormat), nil
}

func (ds *HistorianDataSource) getMeasurements(ctx context.Context, measurementQuery schemas.MeasurementQuery, seriesLimit int) ([]string, error) {
	parsedMeasurements := []string{}
	var measurements []string
	if measurementQuery.IsRegex {
		measurements = []string{fmt.Sprintf("/%s/", measurementQuery.Regex)}
	} else {
		measurements = measurementQuery.Measurements
		if measurementQuery.Measurement != "" {
			measurements = append(measurements, measurementQuery.Measurement)
		}
	}
	databases, err := ds.API.GetTimeseriesDatabasesCached(ctx, "")
	if err != nil {
		return nil, err
	}

	for _, measurement := range measurements {
		databaseUUIDs := []string{}
		for _, databaseString := range measurementQuery.Databases {
			if _, err := uuid.Parse(databaseString); err != nil {
				for _, database := range databases {
					if database.Name == databaseString {
						databaseUUIDs = append(databaseUUIDs, database.UUID.String())
					}
				}
			} else {
				databaseUUIDs = append(databaseUUIDs, databaseString)
			}
		}

		// A requested database filter that resolves to nothing must yield no
		// measurements. Searching without the constraint would match every
		// database, e.g. while the cached database list does not yet hold a
		// just-created database.
		if len(measurementQuery.Databases) > 0 && len(databaseUUIDs) == 0 {
			continue
		}

		measurementsQuery := url.Values{}
		measurementsQuery.Set("Keyword", measurement)
		// a non-positive seriesLimit means unlimited, don't ask the API to truncate
		if seriesLimit > 0 {
			measurementsQuery.Set("Limit", strconv.Itoa(seriesLimit))
		}
		for i, databaseUUID := range databaseUUIDs {
			measurementsQuery.Set(fmt.Sprintf("DatabaseUUIDs[%v]", i), databaseUUID)
		}
		for i, datatype := range measurementQuery.Options.Datatypes {
			measurementsQuery.Set(fmt.Sprintf("Datatypes[%v]", i), datatype)
		}
		res, err := ds.API.GetMeasurementsCached(ctx, measurementsQuery.Encode())
		if err != nil {
			return nil, err
		}

		for i := range res {
			parsedMeasurements = append(parsedMeasurements, res[i].UUID.String())
		}
	}
	return parsedMeasurements, nil
}

func (ds *HistorianDataSource) handleMeasurementQuery(ctx context.Context, measurementQuery schemas.MeasurementQuery, timeRange backend.TimeRange, interval time.Duration) (data.Frames, error) {
	frames, err := ds.handleQuery(ctx, historianQuery(measurementQuery, timeRange, interval), measurementQuery.Options)
	if err != nil {
		return nil, err
	}

	setMeasurementFrameNames(frames, measurementQuery.Options, ds.displayNameMeasurements)
	if measurementQuery.Options.MetadataAsLabels {
		setFieldLabels(frames)
	}
	return applyFrameFormat(sortByStatus(frames), measurementQuery.Options.FrameFormat), nil
}

func (ds *HistorianDataSource) handleQuery(ctx context.Context, query schemas.Query, options schemas.MeasurementQueryOptions) (data.Frames, error) {
	// Remove empty tags
	for key, value := range query.Tags {
		if value == "" {
			delete(query.Tags, key)
		}
	}

	var result data.Frames
	var err error
	if options.IncludeLastKnownPoint || options.FillInitialEmptyValues {
		result, err = ds.queryWithLastKnownPoint(ctx, query, options)
	} else {
		result, err = ds.API.MeasurementQuery(ctx, query)
	}
	if err != nil {
		return nil, err
	}

	if options.ChangesOnly {
		// The point where a value changed is the oldest of its run.
		if query.Desc {
			sortOldestFirst(result)
		}
		for _, frame := range result {
			valueField, _ := frame.FieldByName(valueFieldName)
			if valueField == nil {
				continue
			}

			var previousValue interface{}
			rowsToDelete := []int{}
			for i := 0; i < valueField.Len(); i++ {
				value, ok := valueField.ConcreteAt(i)
				if !ok {
					continue
				}

				if previousValue == nil || value != previousValue {
					previousValue = value
					continue
				}

				rowsToDelete = append(rowsToDelete, i)
			}
			for i := len(rowsToDelete) - 1; i >= 0; i-- {
				frame.DeleteRow(rowsToDelete[i])
			}
		}
		if query.Desc {
			reverseRows(result)
		}
	}

	return addMetaData(result, options.UseEngineeringSpecs), nil
}

// queryWithLastKnownPoint runs the query with the last point before the time
// range added to each series, and applies the options that need that point.
func (ds *HistorianDataSource) queryWithLastKnownPoint(ctx context.Context, query schemas.Query, options schemas.MeasurementQueryOptions) (data.Frames, error) {
	historianInfo, err := ds.API.GetInfoCached(ctx)
	if err != nil {
		return nil, err
	}

	// Historian returns times in whole milliseconds. A point in the millisecond of
	// a more precise start, such as that of an event, would not be older than it.
	query.Start = query.Start.Truncate(time.Millisecond)

	// A boundary point is a raw value, which does not fit in a series of counts.
	isCount := query.Aggregation != nil && query.Aggregation.Name == schemas.Count
	if isCount || !util.CheckMinimumVersion(&historianInfo, "8.4.0", true) {
		return ds.queryLastKnownPointSeparately(ctx, query, options)
	}

	boundaryQuery := query
	boundaryQuery.BoundaryType = schemas.BoundaryBefore
	result, err := ds.API.MeasurementQuery(ctx, boundaryQuery)
	if err != nil {
		// The historian rejects the whole query when the datatype of one
		// measurement does not support a boundary point.
		var httpError *api.HTTPError
		if errors.As(err, &httpError) && httpError.StatusCode == http.StatusUnprocessableEntity {
			return ds.queryLastKnownPointSeparately(ctx, query, options)
		}
		return nil, err
	}

	// Filling starts at the oldest row. Sorting also moves a last known point that
	// follows ascending rows to its place.
	if query.Desc {
		sortOldestFirst(result)
	}
	if options.FillInitialEmptyValues {
		result = fillInitialEmptyIntervals(result, query)
		if !options.IncludeLastKnownPoint {
			deleteFirstRowBefore(result, query.Start)
		}
	}
	if query.Desc {
		reverseRows(result)
	}

	return result, nil
}

// queryLastKnownPointSeparately finds the last known points with extra queries
// that have no lower time bound.
func (ds *HistorianDataSource) queryLastKnownPointSeparately(ctx context.Context, query schemas.Query, options schemas.MeasurementQueryOptions) (data.Frames, error) {
	result, err := ds.API.MeasurementQuery(ctx, query)
	if err != nil {
		return nil, err
	}

	lastPointQuery := query
	start := query.Start
	lastPointQuery.End = &start
	lastPointQuery.Start = time.Time{}.Add(time.Millisecond)
	lastPointQuery.Aggregation = &schemas.Aggregation{
		Name: "last",
	}

	lastKnowPointResults := data.Frames{}

	if len(lastPointQuery.Tags) == 0 {
		lastPointQuery.Tags = make(map[string]string)
		lastPointQuery.Tags["status"] = "Good"

		// If unfiltered query last point for each resulting data frame
		for _, frame := range result {
			getLastQueryForFrame := getLastQueryForFrame(frame, query)
			lastResult, err := ds.API.MeasurementQuery(ctx, getLastQueryForFrame)
			if err != nil {
				return nil, err
			}

			lastKnowPointResults = append(lastKnowPointResults, lastResult...)
		}
	}

	// OtherFrames
	lastResult, err := ds.API.MeasurementQuery(ctx, lastPointQuery)
	if err != nil {
		return nil, err
	}
	lastKnowPointResults = append(lastKnowPointResults, lastResult...)

	if options.Aggregation != nil {
		lastKnowPointResults = convertLastKnownFramesForAggregation(lastKnowPointResults, options.Aggregation.Name)
	}

	// mergeFrames puts the last known point in row 0 and filling starts there,
	// so both need the oldest row first.
	if query.Desc {
		sortOldestFirst(result)
	}

	// mergeFrames reports which frames actually received a last-known row at
	// row 0, so deleteFirstRow trims only those and never a frame's first
	// real sample.
	var framesWithLastKnownPoint map[string]struct{}
	result, framesWithLastKnownPoint = mergeFrames(lastKnowPointResults, result)
	if options.FillInitialEmptyValues {
		result = fillInitialEmptyIntervals(result, query)
	}

	if !options.IncludeLastKnownPoint {
		result = deleteFirstRow(result, framesWithLastKnownPoint)
	}

	if query.Desc {
		reverseRows(result)
	}

	return result, nil
}

func getLastQueryForFrame(frame *data.Frame, q schemas.Query) schemas.Query {
	lastQuery := q
	start := q.Start
	lastQuery.MeasurementUUIDs = []string{getMeasurementUUIDFromFrame(frame)}
	lastQuery.Measurements = nil
	lastQuery.End = &start
	lastQuery.Start = time.Time{}.Add(time.Millisecond)
	lastQuery.Aggregation = &schemas.Aggregation{
		Name: "last",
	}

	lastQuery.Tags = make(map[string]string)
	labels := getLabelsFromFrame(frame)

	for label, value := range labels {
		lastQuery.Tags[label] = fmt.Sprintf("%v", value)
	}

	return lastQuery
}

func (ds *HistorianDataSource) handleRawQuery(ctx context.Context, rawQuery schemas.RawQuery, timeRange backend.TimeRange, interval time.Duration) (data.Frames, error) {
	if rawQuery.Query == "" || rawQuery.TimeseriesDatabase == "" {
		return nil, nil
	}

	rawQuery.Query = fillQueryVariables(rawQuery.Query, "Influx", timeRange, interval)

	result, err := ds.API.RawQuery(ctx, rawQuery.TimeseriesDatabase, schemas.RawQuery{Query: rawQuery.Query, Format: schemas.ArrowFormat})
	if err != nil {
		return nil, err
	}

	setRawFrameNames(result)
	return result, nil
}

func fillQueryVariables(query string, databaseType string, timeRange backend.TimeRange, interval time.Duration) string {
	timeFilter := ""
	intervalStr := ""

	if databaseType == "Influx" {
		timeFilter = fmt.Sprintf("time >= %vns AND time < %vns", timeRange.From.UnixNano(), timeRange.To.UnixNano())
		// Callers that omit intervalMs (direct API queries, some alerting payloads)
		// have a zero interval; guard the modulo to avoid a divide-by-zero panic.
		if intervalNano := interval.Nanoseconds(); intervalNano > 0 {
			intervalStr = fmt.Sprintf("TIME(%vns, %vns)", intervalNano, timeRange.From.UnixNano()%intervalNano)
		}
	}

	query = strings.ReplaceAll(query, "$timeFilter", timeFilter)
	query = strings.ReplaceAll(query, "$__interval", intervalStr)
	return query
}

func historianQuery(query schemas.MeasurementQuery, timeRange backend.TimeRange, interval time.Duration) schemas.Query {
	end := timeRange.To.Truncate(time.Second)
	historianQuery := schemas.Query{
		MeasurementUUIDs: query.Measurements,
		Start:            timeRange.From.Truncate(time.Second),
		End:              &end,
		Tags:             query.Options.Tags,
		ValueFilters:     query.Options.ValueFilters,
		GroupBy:          query.Options.GroupBy,
		Format:           schemas.ArrowFormat,
		Desc:             query.Options.Desc,
	}

	if query.Options.Aggregation != nil {
		historianQuery.Aggregation = query.Options.Aggregation
		if query.Options.Aggregation.Period == "$__interval" {
			historianQuery.Aggregation.Period = interval.String()
		}
	}

	if query.Options.TruncateInterval && historianQuery.Aggregation != nil {
		if parsedInterval, err := time.ParseDuration(historianQuery.Aggregation.Period); err == nil {
			historianQuery.Start = timeRange.From.Truncate(parsedInterval)
		}
	}

	if query.Options.Limit != nil {
		historianQuery.Limit = *query.Options.Limit
	}

	return historianQuery
}
