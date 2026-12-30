package datasource

import (
	"fmt"
	"maps"
	"math"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/data"
)

// fieldLabelsFromMeta are the field labels that are extracted from the metadata
var fieldLabelsFromMeta = []string{"MeasurementUUID", "MeasurementName", "DatabaseUUID", "DatabaseName", "AssetProperty", "AssetPropertyUUID", "AssetUUID", "AssetPath", "AssetName", "Description"}

// valueFieldName is the historian's value column name in returned frames.
const valueFieldName = "value"

// Field names produced by the SSE long-format converter; finalizeFlatFrames mirrors them
// so SQL expressions can reference the same columns regardless of the Auto/Table frame format.
const (
	sseValueFieldName       = "__value__"
	sseMetricNameFieldName  = "__metric_name__"
	sseDisplayNameFieldName = "__display_name__"
)

// getLabelsFromFrame returns the tag from a frame
func getLabelsFromFrame(frame *data.Frame) map[string]interface{} {
	if frame == nil || frame.Meta == nil {
		return nil
	}

	meta, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return nil
	}

	labels, ok := meta["Labels"].(map[string]interface{})
	if !ok {
		return nil
	}

	return labels
}

// mergeFrames merges 2 set of frames based on the metadata and name of each
// frame. It also returns the set of frame IDs that ended up with a last-known
// row at row 0, so the caller can trim exactly those frames when the last-known
// point must not be shown. A frame is reported only when a last-known row was
// actually prepended: frames kept because of a field-count mismatch, or result
// frames with no last-known counterpart, start with a real sample at row 0 and
// are excluded.
func mergeFrames(lastKnown data.Frames, result data.Frames) (merged data.Frames, prepended map[string]struct{}) {
	prepended = map[string]struct{}{}
	if len(lastKnown) == 0 {
		return result, prepended
	}

	// Every non-empty last-known frame contributes a last-known row at row 0.
	// This holds for standalone last-known frames and for successful merges; the
	// merge loop below removes any ID whose last-known frame is discarded.
	for _, aFrame := range lastKnown {
		if aFrame.Rows() > 0 {
			prepended[getFrameID(aFrame)] = struct{}{}
		}
	}

	if len(result) == 0 {
		return lastKnown, prepended
	}

	frameMap := make(map[string]*data.Frame)
	for _, aFrame := range lastKnown {
		frameMap[getFrameID(aFrame)] = aFrame
	}

	for _, bFrame := range result {
		bFrameID := getFrameID(bFrame)
		aFrame, ok := frameMap[bFrameID]
		if !ok {
			frameMap[bFrameID] = bFrame
		} else {
			if len(aFrame.Fields) != len(bFrame.Fields) {
				// Shape mismatch: keep the fresh result frame instead of the
				// stale last-known frame so real query data is never dropped.
				// Row 0 is now a real sample, not a last-known point, so this
				// frame must not be trimmed.
				frameMap[bFrameID] = bFrame
				delete(prepended, bFrameID)
				continue
			}

			for i := 0; i < len(aFrame.Fields); i++ {
				if aFrame.Fields[i].Type() != bFrame.Fields[i].Type() {
					aFrame.Fields[i] = convertFieldType(aFrame.Fields[i], bFrame.Fields[i].Type())
				}
			}

			for i := 0; i < bFrame.Rows(); i++ {
				aFrame.AppendRow(bFrame.RowCopy(i)...)
			}

			if aFrame.Meta != nil && bFrame.Meta != nil {
				aFrame.Meta.ExecutedQueryString = fmt.Sprintf("%s; %s", aFrame.Meta.ExecutedQueryString, bFrame.Meta.ExecutedQueryString)
			}
		}
	}

	return slices.AppendSeq(make([]*data.Frame, 0, len(frameMap)), maps.Values(frameMap)), prepended
}

// convertLastKnownFramesForAggregation rewrites the value field of last-known
// frames so they merge cleanly into a result frame produced by the given
// aggregation. The historian's "last" aggregation preserves the measurement's
// natural type, but result frames driven by a numeric aggregation (mean, sum,
// …) are always numeric — so the last-known value field has to be coerced to
// match before mergeFrames runs.
func convertLastKnownFramesForAggregation(frames data.Frames, aggregation schemas.AggregationType) data.Frames {
	for _, frame := range frames {
		for i, field := range frame.Fields {
			if field.Name != valueFieldName {
				continue
			}
			frame.Fields[i] = convertFieldForAggregation(field, aggregation)
		}
	}
	return frames
}

// convertFieldForAggregation returns the value field rewritten to the type the
// given aggregation produces:
//   - count: every row becomes 1 so the last-known point contributes a single
//     observation when merged into a count series.
//   - other numeric aggregations (integral, mean, median, spread, stddev, sum,
//     twa): coerced to nullable float64 via convertFieldType.
//   - first / last / max / min / mode: returned as-is — these preserve the
//     source measurement's type, so the last-known field already matches.
func convertFieldForAggregation(field *data.Field, aggregation schemas.AggregationType) *data.Field {
	switch aggregation {
	case schemas.Count:
		countField := data.NewFieldFromFieldType(data.FieldTypeNullableFloat64, field.Len())
		countField.Name = field.Name
		countField.Labels = field.Labels
		countField.Config = field.Config
		for i := 0; i < field.Len(); i++ {
			countField.Set(i, new(1.0))
		}
		return countField
	case schemas.Integral, schemas.Mean, schemas.Median, schemas.Spread, schemas.Stddev, schemas.Sum, schemas.TWA:
		return convertFieldType(field, data.FieldTypeNullableFloat64)
	default:
		return field
	}
}

// convertFieldType returns a new field with src's name, labels and config but with
// the given target type. Values whose concrete Go type differs from the target
// (e.g. a numeric last-known point against a string result series) are dropped to
// the zero/nil value of the target type so the merge can proceed; values that share
// the target's underlying type — including the common nullable ↔ non-nullable case —
// are preserved.
func convertFieldType(src *data.Field, targetType data.FieldType) *data.Field {
	dst := data.NewFieldFromFieldType(targetType, src.Len())
	dst.Name = src.Name
	dst.Labels = src.Labels
	dst.Config = src.Config
	for i := 0; i < src.Len(); i++ {
		v, ok := src.ConcreteAt(i)
		if !ok {
			continue
		}
		switch targetType {
		case data.FieldTypeFloat64:
			if f, ok := toFloat64(v); ok {
				dst.Set(i, f)
			}
		case data.FieldTypeNullableFloat64:
			if f, ok := toFloat64(v); ok {
				dst.Set(i, &f)
			}
		case data.FieldTypeString:
			if s, ok := toString(v); ok {
				dst.Set(i, s)
			}
		case data.FieldTypeNullableString:
			if s, ok := toString(v); ok {
				dst.Set(i, &s)
			}
		case data.FieldTypeBool:
			if b, ok := toBool(v); ok {
				dst.Set(i, b)
			}
		case data.FieldTypeNullableBool:
			if b, ok := toBool(v); ok {
				dst.Set(i, &b)
			}
		default:
			// other field types (ints, time, json, …) are not produced by the
			// historian for value fields; leave dst's pre-allocated zero/nil row
			// in place so callers see a typed-but-empty value.
		}
	}
	return dst
}

// getFrameSuffix returns the frame name for a given frame
func getFrameSuffix(frame *data.Frame, includeDatabaseName, includeDescription bool) string {
	if frame == nil || frame.Meta == nil {
		return ""
	}

	meta, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return ""
	}

	labels, ok := meta["Labels"].(map[string]interface{})
	if !ok {
		return ""
	}

	labelPairs := []string{}
	for key, value := range labels {
		labelPairs = append(labelPairs, fmt.Sprintf("%s: %s", key, value))
	}

	slices.Sort(labelPairs)

	if includeDescription && meta["Description"] != nil {
		if description, ok := meta["Description"].(string); ok && description != "" {
			labelPairs = append(labelPairs, "Description: "+description)
		}
	}

	if includeDatabaseName && meta["DatabaseName"] != nil {
		labelPairs = append(labelPairs, fmt.Sprintf("Database: %s", meta["DatabaseName"]))
	}

	if len(labelPairs) == 0 {
		return ""
	}

	return fmt.Sprintf(" {%s}", strings.Join(labelPairs, ", "))
}

// getMeasurementFrameName returns the frame name for a given frame based on the measurement
func getMeasurementFrameName(frame *data.Frame, includeDatabaseName, includeDescription bool) string {
	return getMetaValueFromFrame(frame, "MeasurementName") + getFrameSuffix(frame, includeDatabaseName, includeDescription)
}

// displayNamePattern matches the Grafana placeholders ${__field.name},
// ${__field.labels}, ${__field.labels["key"]} and ${__field.labels.key}.
var displayNamePattern = regexp.MustCompile(`\$\{__field\.(?:name|labels(?:\["([^"]*)"\]|\.([A-Za-z0-9_]+))?)\}`)

// renderDisplayName fills the field placeholders of a display name template
// like Grafana does for a panel display name. A label the frame lacks renders
// empty, other text is kept as is. QueryName and Aggregation come from the
// query options. They are not field labels, so alert rules and SQL expressions
// keep their label sets, and ${__field.labels} leaves them out. A frame label
// with the same key wins.
func renderDisplayName(template string, frame *data.Frame, options schemas.MeasurementQueryOptions) string {
	frameLabels := mergedLabelsFromMeta(frame)
	labels := map[string]string{"QueryName": options.QueryName}
	if options.Aggregation != nil {
		labels["Aggregation"] = string(options.Aggregation.Name)
	}
	maps.Copy(labels, frameLabels)
	return displayNamePattern.ReplaceAllStringFunc(template, func(placeholder string) string {
		switch placeholder {
		case "${__field.name}":
			return valueFieldName
		case "${__field.labels}":
			return formatLabels(frameLabels)
		}
		match := displayNamePattern.FindStringSubmatch(placeholder)
		return labels[match[1]+match[2]]
	})
}

// formatLabels mirrors Grafana's ${__field.labels}: key="value" pairs sorted
// by key, without braces.
func formatLabels(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(labels))
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		pairs = append(pairs, key+`="`+labels[key]+`"`)
	}
	return strings.Join(pairs, ", ")
}

// mergedLabelsFromMeta returns the per-frame label set: the optional Custom["Labels"] map
// (groupby / tag values) merged with the well-known metadata fields listed in fieldLabelsFromMeta.
// Returns nil when the frame has no metadata map.
func mergedLabelsFromMeta(frame *data.Frame) map[string]string {
	if frame == nil || frame.Meta == nil {
		return nil
	}
	meta, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return nil
	}

	labels := map[string]string{}
	if metaLabels, ok := meta["Labels"].(map[string]interface{}); ok {
		for k, v := range metaLabels {
			labels[k] = fmt.Sprintf("%v", v)
		}
	}
	for _, key := range fieldLabelsFromMeta {
		if value, ok := meta[key].(string); ok {
			labels[key] = value
		}
	}
	return labels
}

// setFieldLabels sets the labels for a given field
func setFieldLabels(frames data.Frames) {
	for _, frame := range frames {
		labels := mergedLabelsFromMeta(frame)
		if labels == nil {
			continue
		}
		for _, field := range frame.Fields {
			if field.Name == "time" {
				continue
			}
			if field.Labels == nil {
				field.Labels = make(map[string]string)
			}
			maps.Copy(field.Labels, labels)
		}
	}
}

// getMetaValueFromFrame returns the value of a given meta key from a frame
func getMetaValueFromFrame(frame *data.Frame, key string) string {
	if frame == nil {
		return ""
	}

	if frame.Meta == nil {
		return ""
	}

	meta, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return ""
	}

	value, ok := meta[key].(string)
	if !ok {
		return ""
	}

	return value
}

// getMeasurementUUIDFromFrame returns the measurement UUID for a given frame
func getMeasurementUUIDFromFrame(frame *data.Frame) string {
	return getMetaValueFromFrame(frame, "MeasurementUUID")
}

// getFrameID returns the frame ID for a given frame
func getFrameID(frame *data.Frame) string {
	measurementUUID := getMeasurementUUIDFromFrame(frame)
	return fmt.Sprintf("%s%s", measurementUUID, getFrameSuffix(frame, false, false))
}

// getAssetName returns the asset name for a given asset
func getAssetName(uuidToAssetMap map[uuid.UUID]schemas.Asset, assetUUID uuid.UUID) string {
	asset, ok := uuidToAssetMap[assetUUID]
	if !ok {
		return ""
	}

	return asset.Name
}

// getAssetPath returns the asset path for a given asset
func getAssetPath(uuidToAssetMap map[uuid.UUID]schemas.Asset, assetUUID uuid.UUID) string {
	asset, ok := uuidToAssetMap[assetUUID]
	if !ok {
		return ""
	}

	return asset.AssetPath
}

// queryNamePrefix returns the query name followed by a space, or nothing when
// the query has no name, so the built-in names of existing panels stay the same.
func queryNamePrefix(options schemas.MeasurementQueryOptions) string {
	if options.QueryName == "" {
		return ""
	}
	return options.QueryName + " "
}

// setMeasurementFrameNames sets the name of each frame to the display name
// template, or to the measurement name when the template is empty
func setMeasurementFrameNames(frames data.Frames, options schemas.MeasurementQueryOptions, displayNameTemplate string) {
	for _, frame := range frames {
		if frame.Meta == nil {
			continue
		}

		if field, _ := frame.FieldByName(valueFieldName); field != nil {
			if field.Config == nil {
				field.Config = &data.FieldConfig{}
			}
			if displayNameTemplate != "" {
				field.Config.DisplayNameFromDS = renderDisplayName(displayNameTemplate, frame, options)
			} else {
				field.Config.DisplayNameFromDS = queryNamePrefix(options) + getMeasurementFrameName(frame, options.DisplayDatabaseName, options.DisplayDescription)
			}
		}
	}
}

// setMeasurementFrameNames sets the name of each frame to the measurement name
func setRawFrameNames(frames data.Frames) {
	for _, frame := range frames {
		for _, field := range frame.Fields {
			if field.Name == "time" {
				continue
			}

			if field.Config == nil {
				field.Config = &data.FieldConfig{}
			}

			labelPairs := []string{}
			for key, value := range field.Labels {
				labelPairs = append(labelPairs, fmt.Sprintf("%s: %s", key, value))
			}

			suffix := ""
			if len(labelPairs) > 0 {
				suffix = fmt.Sprintf(" {%s}", strings.Join(labelPairs, ", "))
			}

			displayName := field.Name + suffix
			if frame.Name != "" {
				displayName = frame.Name + displayName
			}
			field.Config.DisplayNameFromDS = displayName
		}
	}
}

func copyFrame(frame *data.Frame) (*data.Frame, error) {
	bytes, err := frame.MarshalArrow()
	if err != nil {
		return nil, err
	}

	frameCopy, err := data.UnmarshalArrowFrame(bytes)
	if err != nil {
		return nil, err
	}

	return frameCopy, nil
}

// setAssetFrameNames sets the name of each frame to the display name template,
// or to the asset path and property name when the template is empty
func setAssetFrameNames(frames data.Frames, assets map[uuid.UUID]schemas.Asset, assetProperties []schemas.AssetProperty, options schemas.MeasurementQueryOptions, displayNameTemplate string) data.Frames {
	measurementUUIDToPropertyMap := make(map[uuid.UUID][]schemas.AssetProperty)
	for _, property := range assetProperties {
		measurementUUIDToPropertyMap[property.MeasurementUUID] = append(measurementUUIDToPropertyMap[property.MeasurementUUID], property)
	}

	additionalFrames := make([]*data.Frame, 0)

	for _, frame := range frames {
		if frame.Meta == nil {
			continue
		}

		measurementUUIDString := getMeasurementUUIDFromFrame(frame)
		measurementUUID, err := uuid.Parse(measurementUUIDString)
		if err != nil {
			continue
		}
		properties := measurementUUIDToPropertyMap[measurementUUID]

		for i, property := range properties {
			if i > 0 {
				frameCopy, err := copyFrame(frame)
				if err != nil {
					continue
				}

				frame = frameCopy
				additionalFrames = append(additionalFrames, frame)
			}

			assetPath := getAssetPath(assets, property.AssetUUID)
			asstName := getAssetName(assets, property.AssetUUID)
			custom, ok := frame.Meta.Custom.(map[string]interface{})
			if !ok {
				continue
			}
			custom["AssetProperty"] = property.Name
			custom["AssetPropertyUUID"] = property.UUID
			custom["AssetUUID"] = property.AssetUUID
			custom["AssetPath"] = assetPath
			custom["AssetName"] = asstName
			if field, _ := frame.FieldByName(valueFieldName); field != nil {
				if field.Config == nil {
					field.Config = &data.FieldConfig{}
				}

				if displayNameTemplate != "" {
					field.Config.DisplayNameFromDS = renderDisplayName(displayNameTemplate, frame, options)
				} else {
					field.Config.DisplayNameFromDS = queryNamePrefix(options) + assetPath + "\\\\" + property.Name + getFrameSuffix(frame, options.DisplayDatabaseName, options.DisplayDescription)
				}
			}
		}
	}

	return append(frames, additionalFrames...)
}

// fillInitialEmptyIntervals gives the empty intervals before the first real
// value the value of the last known point. A frame whose first row is not older
// than the query start has no last known point and stays as it is.
func fillInitialEmptyIntervals(frames data.Frames, query schemas.Query) data.Frames {
	for _, frame := range frames {
		if !startsBefore(frame, query.Start) {
			continue
		}

		// The limit of a descending query cuts off the oldest intervals, so a frame
		// with that many rows besides the last known point may lack the initial ones.
		if query.Desc && query.Limit > 0 && frame.Rows() > query.Limit {
			continue
		}

		valueField, _ := frame.FieldByName(valueFieldName)
		if valueField == nil || valueField.Len() == 0 {
			continue
		}

		// Concrete at returns ok = false when the value is nil for pointer types
		if _, ok := valueField.ConcreteAt(0); !ok {
			continue
		}

		initialValue := valueField.At(0)
		if valueField.Len() > 1 {
			for i := 1; i < valueField.Len(); i++ {
				if _, ok := valueField.ConcreteAt(i); ok {
					break
				}
				valueField.Set(i, initialValue)
			}
		} else {
			timeField, _ := frame.FieldByName("time")
			if timeField == nil {
				continue
			}
			if query.End == nil {
				continue
			}
			if query.Aggregation == nil {
				continue
			}
			duration, err := time.ParseDuration(query.Aggregation.Period)
			if err != nil {
				continue
			}
			timestamps := []time.Time{}
			for timestamp := query.Start; timestamp.Before(*query.End); timestamp = timestamp.Add(duration) {
				timestamps = append(timestamps, timestamp)
			}
			if query.Limit > 0 && len(timestamps) > query.Limit {
				if query.Desc {
					timestamps = timestamps[len(timestamps)-query.Limit:]
				} else {
					timestamps = timestamps[:query.Limit]
				}
			}
			for _, timestamp := range timestamps {
				valueField.Append(initialValue)
				timeField.Append(timestamp)
			}
		}
	}

	return frames
}

// deleteFirstRow removes the first row of every frame whose ID is in
// lastKnownFrameIDs, i.e. frames that had a last-known row prepended by
// mergeFrames. Other frames keep their first real sample.
func deleteFirstRow(frames data.Frames, lastKnownFrameIDs map[string]struct{}) data.Frames {
	for _, frame := range frames {
		if _, ok := lastKnownFrameIDs[getFrameID(frame)]; !ok {
			continue
		}
		if frame.Rows() > 0 {
			frame.DeleteRow(0)
		}
	}
	return frames
}

// startsBefore reports whether the first row of the frame is older than start.
func startsBefore(frame *data.Frame, start time.Time) bool {
	timeField, _ := frame.FieldByName("time")
	if timeField == nil || timeField.Len() == 0 {
		return false
	}
	first, ok := timeField.ConcreteAt(0)
	if !ok {
		return false
	}
	timestamp, ok := first.(time.Time)
	return ok && timestamp.Before(start)
}

// deleteFirstRowBefore removes the first row of every frame where that row is
// older than start.
func deleteFirstRowBefore(frames data.Frames, start time.Time) {
	for _, frame := range frames {
		if startsBefore(frame, start) {
			frame.DeleteRow(0)
		}
	}
}

// rowsByTime sorts the rows of a frame by time.
type rowsByTime struct {
	times  []time.Time
	fields []*data.Field
}

func (r rowsByTime) Len() int           { return len(r.times) }
func (r rowsByTime) Less(i, j int) bool { return r.times[i].Before(r.times[j]) }
func (r rowsByTime) Swap(i, j int) {
	r.times[i], r.times[j] = r.times[j], r.times[i]
	for _, field := range r.fields {
		first, last := field.At(i), field.At(j)
		field.Set(i, last)
		field.Set(j, first)
	}
}

// sortOldestFirst puts the oldest row of every frame of a descending query
// first. Historian ignores the order for twa on some timeseries databases, so
// the rows are not always descending.
func sortOldestFirst(frames data.Frames) {
	for _, frame := range frames {
		timeField, _ := frame.FieldByName("time")
		if timeField == nil {
			continue
		}

		rows := rowsByTime{times: make([]time.Time, timeField.Len()), fields: frame.Fields}
		for i := range rows.times {
			if value, ok := timeField.ConcreteAt(i); ok {
				rows.times[i], _ = value.(time.Time)
			}
		}

		if sort.IsSorted(sort.Reverse(rows)) {
			reverseRows(data.Frames{frame})
		} else {
			sort.Stable(rows)
		}
	}
}

// reverseRows reverses the row order of every frame that has a time field.
func reverseRows(frames data.Frames) {
	for _, frame := range frames {
		if timeField, _ := frame.FieldByName("time"); timeField == nil {
			continue
		}
		for _, field := range frame.Fields {
			for i, j := 0, field.Len()-1; i < j; i, j = i+1, j-1 {
				first, last := field.At(i), field.At(j)
				field.Set(i, last)
				field.Set(j, first)
			}
		}
	}
}

// addMetaData applies the per-frame field config derived from measurement metadata.
// Frame-type assignment is done separately in applyFrameFormat so it can be driven by
// the per-query FrameFormat option and the SSE-detection signal.
func addMetaData(frames data.Frames, useEngineeringSpecs bool) data.Frames {
	for _, frame := range frames {
		setFieldConfig(frame, useEngineeringSpecs)
	}
	return frames
}

// applyFrameFormat assigns frame.Meta.Type per the requested FrameFormat. The default is
// FrameTypeTimeSeriesMulti (panel-friendly; SSE auto-converts numeric frames via its long
// converter, which silently drops non-numeric value fields). Table switches to
// FrameTypeUnknown + a flat column layout to make SQL expressions work on string and bool
// measurements: SSE has a single-frame bypass — if the response has exactly one frame and
// no field labels, SSE hands it to the SQL engine as-is regardless of declared type. Only
// single-series queries are supported in Table mode; multi-frame responses surface SSE's
// "more than one dataframe" error (acceptable, documented in the UI).
func applyFrameFormat(frames data.Frames, format schemas.FrameFormat) data.Frames {
	flatten := format == schemas.FrameFormatTable
	frameType := data.FrameTypeTimeSeriesMulti
	if flatten {
		frameType = data.FrameTypeUnknown
	}
	for _, frame := range frames {
		if frame.Meta == nil {
			frame.Meta = &data.FrameMeta{}
		}
		frame.Meta.Type = frameType
	}
	if flatten {
		finalizeFlatFrames(frames)
	}
	return frames
}

// finalizeFlatFrames rewrites frames typed as FrameTypeUnknown into a flat column layout that
// SSE's single-frame bypass passes through to SQL unchanged. Mirrors what SSE produces from
// numeric TimeSeriesMulti via its long converter so SQL expressions reference the same columns
// regardless of measurement datatype:
//
//	time | __value__ | __metric_name__ | __display_name__ | <merged labels alphabetically>
//
// SSE's bypass requires no field labels, so all field labels are cleared and the label data is
// re-emitted as plain string columns (which SSE's bypass passes through as SQL columns).
// Must run after setFieldLabels / setAssetFrameNames since those write labels and DisplayNameFromDS.
func finalizeFlatFrames(frames data.Frames) data.Frames {
	for _, frame := range frames {
		if frame.Meta == nil || frame.Meta.Type != data.FrameTypeUnknown {
			continue
		}
		valueField, _ := frame.FieldByName(valueFieldName)
		if valueField == nil {
			continue
		}

		labels := mergedLabelsFromMeta(frame)

		for _, field := range frame.Fields {
			field.Labels = nil
		}

		// SSE uses field Name (not DisplayNameFromDS) as the SQL column name for flat frames.
		var displayName string
		if valueField.Config != nil {
			displayName = valueField.Config.DisplayNameFromDS
			valueField.Config.DisplayNameFromDS = ""
		}
		valueField.Name = sseValueFieldName

		rows := frame.Rows()
		frame.Fields = append(frame.Fields,
			data.NewField(sseMetricNameFieldName, nil, slices.Repeat([]string{valueFieldName}, rows)),
			data.NewField(sseDisplayNameFieldName, nil, repeatStringPtr(displayName, rows)),
		)

		for _, key := range slices.Sorted(maps.Keys(labels)) {
			frame.Fields = append(frame.Fields, data.NewField(key, nil, slices.Repeat([]string{labels[key]}, rows)))
		}
	}
	return frames
}

// repeatStringPtr returns n pointers all referencing the same string. Returns all-nil for
// empty input so SSE's __display_name__ column reads as null when no display name is set.
func repeatStringPtr(value string, n int) []*string {
	out := make([]*string, n)
	if value == "" {
		return out
	}
	v := value
	for i := range out {
		out[i] = &v
	}
	return out
}

func setFieldConfig(frame *data.Frame, useEngineeringSpecs bool) {
	field, _ := frame.FieldByName(valueFieldName)
	if field == nil {
		return
	}

	if frame.Meta == nil || frame.Meta.Custom == nil {
		return
	}

	meta, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return
	}

	custom := schemas.Attributes(meta)
	attributes, err := custom.GetAttributes("Attributes")
	if err != nil {
		return
	}

	config, err := attributes.GetAttributes("Config")
	if err != nil || !useEngineeringSpecs {
		return
	}

	if field.Config == nil {
		field.Config = &data.FieldConfig{
			Unit: "none",
		}
	}

	if uom := config.GetString("UoM"); uom != "" {
		field.Config.Unit = uom
	}
	if valueMin, err := config.GetFloat64("ValueMin"); err == nil {
		field.Config.SetMin(valueMin)
	}
	if valueMax, err := config.GetFloat64("ValueMax"); err == nil {
		field.Config.SetMax(valueMax)
	}

	thresholdConfig := &data.ThresholdsConfig{
		Mode: data.ThresholdsModeAbsolute,
		Steps: []data.Threshold{
			{
				Value: data.ConfFloat64(math.NaN()),
				Color: "red",
			},
		},
	}

	if limitLo, err := config.GetFloat64("LimitLo"); err == nil {
		threshold := data.Threshold{
			Value: data.ConfFloat64(limitLo),
			Color: "green",
		}
		thresholdConfig.Steps = append(thresholdConfig.Steps, threshold)
	}
	if limitHi, err := config.GetFloat64("LimitHi"); err == nil {
		threshold := data.Threshold{
			Value: data.ConfFloat64(limitHi),
			Color: "red",
		}
		thresholdConfig.Steps = append(thresholdConfig.Steps, threshold)
	}
	if len(thresholdConfig.Steps) > 1 {
		field.Config.Thresholds = thresholdConfig
	}
}

func isGoodFrame(frame *data.Frame) bool {
	if frame == nil || frame.Meta == nil {
		return false
	}

	custom, ok := frame.Meta.Custom.(map[string]interface{})
	if !ok {
		return false
	}

	labels, ok := custom["Labels"].(map[string]interface{})
	if !ok {
		return false
	}

	status, ok := labels["status"]
	if !ok {
		return false
	}

	return status == "Good"
}

func sortByStatus(frames data.Frames) data.Frames {
	sort.SliceStable(frames, func(i, j int) bool {
		return isGoodFrame(frames[i]) && !isGoodFrame(frames[j])
	})
	return frames
}

// add value to field
func addValueToField(field *data.Field, value interface{}) {
	if value == nil && field.Nullable() {
		field.Append(nil)
		return
	}

	switch field.Type() {
	case data.FieldTypeNullableBool:
		switch v := value.(type) {
		case bool:
			field.Append(&v)
		case *bool:
			field.Append(v)
		default:
			field.Append(nil)
		}
		return
	case data.FieldTypeNullableFloat64:
		switch v := value.(type) {
		case float64:
			field.Append(&v)
		case *float64:
			field.Append(v)
		default:
			field.Append(nil)
		}
		return
	case data.FieldTypeNullableString:
		switch v := value.(type) {
		case string:
			field.Append(&v)
		case *string:
			field.Append(v)
		default:
			field.Append(nil)
		}
		return
	case data.FieldTypeNullableTime:
		switch v := value.(type) {
		case time.Time:
			field.Append(&v)
		case *time.Time:
			field.Append(v)
		default:
			field.Append(nil)
		}
		return
	}

	if value == nil && !field.Nullable() {
		switch field.Type() {
		case data.FieldTypeBool:
			field.Append(false)
		case data.FieldTypeFloat64:
			field.Append(0.0)
		case data.FieldTypeString:
			field.Append("")
		case data.FieldTypeTime:
			field.Append(time.Time{})
		}
		return
	}

	switch field.Type() {
	case data.FieldTypeBool:
		switch v := value.(type) {
		case bool:
			field.Append(v)
		case *bool:
			field.Append(*v)
		}
		return
	case data.FieldTypeFloat64:
		switch v := value.(type) {
		case float64:
			field.Append(v)
		case *float64:
			field.Append(*v)
		}
		return
	case data.FieldTypeString:
		switch v := value.(type) {
		case string:
			field.Append(v)
		case *string:
			field.Append(*v)
		}
		return
	case data.FieldTypeTime:
		switch v := value.(type) {
		case time.Time:
			field.Append(v)
		case *time.Time:
			field.Append(*v)
		}
		return
	}
}
