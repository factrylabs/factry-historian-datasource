package datasource

import (
	"context"
	"testing"
	"time"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/schemas"
	"github.com/google/uuid"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func displayNameOf(t *testing.T, frame *data.Frame) string {
	t.Helper()
	field, _ := frame.FieldByName(valueFieldName)
	require.NotNil(t, field)
	require.NotNil(t, field.Config)
	return field.Config.DisplayNameFromDS
}

func makeMeasurementFrame(t *testing.T, labels map[string]interface{}) *data.Frame {
	t.Helper()
	frame := makeFrame(t, data.NewField(valueFieldName, nil, []*float64{nil}), "")
	custom, ok := frame.Meta.Custom.(map[string]interface{})
	require.True(t, ok)
	custom["Description"] = "Oven temperature"
	custom["Labels"] = labels
	return frame
}

func TestSetMeasurementFrameNames_EmptyTemplateKeepsBuiltInName(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good", "site": "Ghent"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{DisplayDatabaseName: true, DisplayDescription: true}, "")

	assert.Equal(t, "temperature {site: Ghent, status: Good, Description: Oven temperature, Database: factory}", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateReplacesLabelPlaceholders(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good", "site": "Ghent"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{}, `${__field.labels["MeasurementName"]} @ ${__field.labels.site} (${__field.labels["DatabaseName"]}, ${__field.labels.Description})`)

	assert.Equal(t, "temperature @ Ghent (factory, Oven temperature)", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateIgnoresDisplayOptions(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{DisplayDatabaseName: true, DisplayDescription: true}, `${__field.labels.MeasurementName}`)

	assert.Equal(t, "temperature", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_UnknownLabelRendersEmpty(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{}, `${__field.labels.MeasurementName}[${__field.labels["missing"]}]`)

	assert.Equal(t, "temperature[]", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_KeepsOtherText(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{}, `$__interval ${__field.displayName} ${__field.labels.status}`)

	assert.Equal(t, "$__interval ${__field.displayName} Good", displayNameOf(t, frame))
}

func makeAssetQueryInput(t *testing.T) (data.Frames, map[uuid.UUID]schemas.Asset, []schemas.AssetProperty) {
	t.Helper()
	measurementUUID := uuid.New()
	assetUUID := uuid.New()
	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})
	custom, ok := frame.Meta.Custom.(map[string]interface{})
	require.True(t, ok)
	custom["MeasurementUUID"] = measurementUUID.String()

	assets := map[uuid.UUID]schemas.Asset{
		assetUUID: {BaseModel: schemas.BaseModel{UUID: assetUUID, Name: "Line 1"}, AssetPath: `Plant\Line 1`},
	}
	properties := []schemas.AssetProperty{
		{BaseModel: schemas.BaseModel{UUID: uuid.New(), Name: "Speed"}, AssetUUID: assetUUID, MeasurementUUID: measurementUUID},
	}
	return data.Frames{frame}, assets, properties
}

func TestSetAssetFrameNames_EmptyTemplateKeepsBuiltInName(t *testing.T) {
	t.Parallel()

	frames, assets, properties := makeAssetQueryInput(t)

	frames = setAssetFrameNames(frames, assets, properties, schemas.MeasurementQueryOptions{}, "")

	require.Len(t, frames, 1)
	assert.Equal(t, `Plant\Line 1\\Speed {status: Good}`, displayNameOf(t, frames[0]))
}

func TestSetAssetFrameNames_TemplateReplacesLabelPlaceholders(t *testing.T) {
	t.Parallel()

	frames, assets, properties := makeAssetQueryInput(t)

	frames = setAssetFrameNames(frames, assets, properties, schemas.MeasurementQueryOptions{}, `${__field.labels["AssetName"]} - ${__field.labels["AssetProperty"]}`)

	require.Len(t, frames, 1)
	assert.Equal(t, "Line 1 - Speed", displayNameOf(t, frames[0]))
}

func TestAssetMeasurementQueryUsesDatasourceDisplayName(t *testing.T) {
	t.Parallel()

	assetUUID := uuid.New()
	ds := assetQueryFixture(t, assetUUID, []schemas.AssetProperty{{
		BaseModel:       schemas.BaseModel{UUID: uuid.New(), Name: "temperature"},
		AssetUUID:       assetUUID,
		MeasurementUUID: uuid.New(),
	}})
	ds.displayNameAssets = `${__field.labels.AssetProperty} (${__field.labels.DatabaseName})`

	timeRange := backend.TimeRange{From: time.Unix(0, 0).UTC(), To: time.Unix(3600, 0).UTC()}
	frames, err := ds.handleAssetMeasurementQuery(context.Background(), schemas.AssetMeasurementQuery{
		Assets: []string{"plant"},
	}, timeRange, time.Minute, 50, &schemas.HistorianInfo{Version: "v7.0.0"})

	require.NoError(t, err)
	require.Len(t, frames, 1)
	assert.Equal(t, "temperature (factory)", displayNameOf(t, frames[0]))
}

func TestLoadSettingsDisplayNameTemplates(t *testing.T) {
	t.Parallel()

	settings, err := LoadSettings(backend.DataSourceInstanceSettings{
		JSONData:                []byte(`{"url":"http://historian:8000","organization":"org","displayNameAssets":"  ","displayNameMeasurements":" ${__field.labels.MeasurementName} "}`),
		DecryptedSecureJSONData: map[string]string{"token": "tok"},
	})
	require.NoError(t, err)
	assert.Empty(t, settings.DisplayNameAssets, "a blank template keeps the built-in name")
	assert.Equal(t, "${__field.labels.MeasurementName}", settings.DisplayNameMeasurements)
}

func TestSetMeasurementFrameNames_QueryNamePrefixesBuiltInName(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{QueryName: "Mean 5m"}, "")

	assert.Equal(t, "Mean 5m temperature {status: Good}", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateReplacesQueryNameAndAggregation(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})
	options := schemas.MeasurementQueryOptions{
		QueryName:   "Hourly",
		Aggregation: &schemas.Aggregation{Name: schemas.Mean, Period: "1h"},
	}

	setMeasurementFrameNames(data.Frames{frame}, options, `${__field.labels.MeasurementName} ${__field.labels.Aggregation} (${__field.labels.QueryName})`)

	assert.Equal(t, "temperature mean (Hourly)", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateWithoutQueryNameOrAggregationRendersEmpty(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{}, `${__field.labels.MeasurementName}[${__field.labels.Aggregation}${__field.labels.QueryName}]`)

	assert.Equal(t, "temperature[]", displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateKeepsTagsNamedQueryNameAndAggregation(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"QueryName": "tag query", "Aggregation": "tag aggregation"})
	options := schemas.MeasurementQueryOptions{Aggregation: &schemas.Aggregation{Name: schemas.Mean, Period: "1h"}}

	setMeasurementFrameNames(data.Frames{frame}, options, `${__field.labels.QueryName} ${__field.labels.Aggregation}`)

	assert.Equal(t, "tag query tag aggregation", displayNameOf(t, frame))
}

func TestSetAssetFrameNames_QueryNamePrefixesBuiltInName(t *testing.T) {
	t.Parallel()

	frames, assets, properties := makeAssetQueryInput(t)

	frames = setAssetFrameNames(frames, assets, properties, schemas.MeasurementQueryOptions{QueryName: "Max"}, "")

	require.Len(t, frames, 1)
	assert.Equal(t, `Max Plant\Line 1\\Speed {status: Good}`, displayNameOf(t, frames[0]))
}

func TestSetAssetFrameNames_TemplateReplacesAggregation(t *testing.T) {
	t.Parallel()

	frames, assets, properties := makeAssetQueryInput(t)
	options := schemas.MeasurementQueryOptions{Aggregation: &schemas.Aggregation{Name: schemas.Max, Period: "5m"}}

	frames = setAssetFrameNames(frames, assets, properties, options, `${__field.labels.AssetProperty} ${__field.labels.Aggregation}`)

	require.Len(t, frames, 1)
	assert.Equal(t, "Speed max", displayNameOf(t, frames[0]))
}

func TestSetFieldLabels_AddsQueryNameAndAggregation(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})
	options := schemas.MeasurementQueryOptions{QueryName: "Hourly", Aggregation: &schemas.Aggregation{Name: schemas.Mean}}

	setFieldLabels(data.Frames{frame}, options)

	field, _ := frame.FieldByName(valueFieldName)
	require.NotNil(t, field)
	assert.Equal(t, "Hourly", field.Labels["QueryName"])
	assert.Equal(t, "mean", field.Labels["Aggregation"])
}

func TestSetFieldLabels_KeepsTagsNamedQueryNameAndAggregation(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"QueryName": "tag query", "Aggregation": "tag aggregation"})
	options := schemas.MeasurementQueryOptions{QueryName: "Hourly", Aggregation: &schemas.Aggregation{Name: schemas.Mean}}

	setFieldLabels(data.Frames{frame}, options)

	field, _ := frame.FieldByName(valueFieldName)
	require.NotNil(t, field)
	assert.Equal(t, "tag query", field.Labels["QueryName"])
	assert.Equal(t, "tag aggregation", field.Labels["Aggregation"])
}

func TestSetFieldLabels_LeavesOutUnsetQueryNameAndAggregation(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setFieldLabels(data.Frames{frame}, schemas.MeasurementQueryOptions{})

	field, _ := frame.FieldByName(valueFieldName)
	require.NotNil(t, field)
	assert.NotContains(t, field.Labels, "QueryName")
	assert.NotContains(t, field.Labels, "Aggregation")
}

func TestSetMeasurementFrameNames_TemplateReplacesFieldName(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{}, `${__field.name}`)

	assert.Equal(t, valueFieldName, displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateReplacesAllLabels(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, map[string]interface{}{"status": "Good"})
	options := schemas.MeasurementQueryOptions{QueryName: "Hourly", Aggregation: &schemas.Aggregation{Name: schemas.Mean}}

	setMeasurementFrameNames(data.Frames{frame}, options, `${__field.labels}`)

	assert.Equal(t, `Aggregation="mean", DatabaseName="factory", Description="Oven temperature", MeasurementName="temperature", MeasurementUUID="uuid-123", QueryName="Hourly", status="Good"`, displayNameOf(t, frame))
}

func TestSetMeasurementFrameNames_TemplateReplacesQueryNameWithoutMetadata(t *testing.T) {
	t.Parallel()

	frame := makeMeasurementFrame(t, nil)
	frame.Meta.Custom = nil

	setMeasurementFrameNames(data.Frames{frame}, schemas.MeasurementQueryOptions{QueryName: "Hourly"}, `${__field.labels.QueryName}`)

	assert.Equal(t, "Hourly", displayNameOf(t, frame))
}
