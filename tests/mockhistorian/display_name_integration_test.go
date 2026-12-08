package main

import (
	"context"
	"encoding/json"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/factrylabs/factry-historian-datasource.git/pkg/datasource"
	"github.com/grafana/grafana-plugin-sdk-go/backend"
	"github.com/grafana/grafana-plugin-sdk-go/data"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A datasource-wide display name template must render like the same template
// set as a panel display name. Grafana fills the panel one in from the field
// name and field labels, so those are the expected values here.

func newDisplayNameDataSource(t *testing.T, displayNameMeasurements string) *datasource.HistorianDataSource {
	t.Helper()

	server := httptest.NewServer(newMux())
	t.Cleanup(server.Close)

	jsonData, err := json.Marshal(map[string]string{
		"url":                     server.URL,
		"organization":            "00000000-0000-0000-0000-000000000000",
		"displayNameMeasurements": displayNameMeasurements,
	})
	require.NoError(t, err)

	instance, err := datasource.NewDataSource(context.Background(), backend.DataSourceInstanceSettings{
		JSONData:                jsonData,
		DecryptedSecureJSONData: map[string]string{"token": "e2e-mock-token"},
	})
	require.NoError(t, err)
	ds, ok := instance.(*datasource.HistorianDataSource)
	require.True(t, ok)
	return ds
}

// grafanaFormatLabels mirrors formatLabels in @grafana/data without braces,
// which Grafana uses for ${__field.labels} without a key.
func grafanaFormatLabels(labels data.Labels) string {
	if len(labels) == 0 {
		return ""
	}
	pairs := make([]string, 0, len(labels))
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		pairs = append(pairs, key+`="`+labels[key]+`"`)
	}
	return strings.Join(pairs, ", ")
}

func TestDataSourceDisplayNameTemplateRendersLikeGrafana(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		template string
		want     func(field *data.Field) string
	}{
		{
			name:     "label by key",
			template: "${__field.labels.MeasurementName}",
			want:     func(*data.Field) string { return "e2e.motor.speed" },
		},
		{
			name:     "label by quoted key",
			template: `${__field.labels["status"]}`,
			want:     func(*data.Field) string { return "Good" },
		},
		{
			name:     "query name",
			template: "${__field.labels.QueryName}",
			want:     func(*data.Field) string { return "Line speed" },
		},
		{
			name:     "aggregation",
			template: "${__field.labels.Aggregation}",
			want:     func(*data.Field) string { return "mean" },
		},
		{
			name:     "field name",
			template: "${__field.name}",
			want:     func(field *data.Field) string { return field.Name },
		},
		{
			name:     "all labels",
			template: "${__field.labels}",
			want:     func(field *data.Field) string { return grafanaFormatLabels(field.Labels) },
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			response := runQuery(t, newDisplayNameDataSource(t, tt.template), "MeasurementQuery", `{
				"Databases": ["historian"],
				"Measurements": ["e2e.motor.speed"],
				"IsRegex": false,
				"Options": {
					"Aggregation": { "Name": "mean", "Period": "$__interval" },
					"GroupBy": [], "Tags": {},
					"MetadataAsLabels": true,
					"QueryName": "Line speed"
				}
			}`)
			require.NoError(t, response.Error)
			require.Len(t, response.Frames, 1)

			valueField, idx := response.Frames[0].FieldByName("value")
			require.NotEqual(t, -1, idx)
			require.NotNil(t, valueField.Config)
			assert.Equal(t, tt.want(valueField), valueField.Config.DisplayNameFromDS)
		})
	}
}
