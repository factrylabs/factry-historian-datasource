import React, { ChangeEvent, PureComponent } from 'react'
import { FieldSet, InlineField, InlineFieldRow, Input, SecretInput, Select } from '@grafana/ui'
import { DataSourcePluginOptionsEditorProps, SelectableValue } from '@grafana/data'
import { HistorianDataSourceOptions, HistorianSecureJsonData, TabIndex } from './types'

const displayNameTooltip =
  'Default series display name for queries of this tab. Use ${__field.labels["<label>"]} to insert a label, ${__field.labels} for all labels or ${__field.name} for the field name. ' +
  'Leave empty to keep the built-in name, which also lists tags such as status. A display name set on a panel still takes precedence.'

interface Props extends DataSourcePluginOptionsEditorProps<HistorianDataSourceOptions> {}

interface State {}

export class ConfigEditor extends PureComponent<Props, State> {
  tabOptions: Array<SelectableValue<TabIndex>> = [
    {
      label: 'Assets',
      value: TabIndex.Assets,
    },
    {
      label: 'Measurements',
      value: TabIndex.Measurements,
    },
    {
      label: 'Events',
      value: TabIndex.Events,
    },
    {
      label: 'Raw query',
      value: TabIndex.RawQuery,
    },
  ]
  onSettingChange = (prop: string) => (event: ChangeEvent<HTMLInputElement>) => {
    const { onOptionsChange, options } = this.props
    const jsonData = {
      ...options.jsonData,
      [prop]: event.target.value,
    }
    onOptionsChange({ ...options, jsonData })
  }

  onDefaultTabChange = (value: SelectableValue<TabIndex>) => {
    const { onOptionsChange, options } = this.props
    const jsonData = {
      ...options.jsonData,
      defaultTab: value.value,
    }
    onOptionsChange({ ...options, jsonData })
  }

  onSecureSettingChange = (prop: string) => (event: ChangeEvent<HTMLInputElement>) => {
    const { onOptionsChange, options } = this.props
    onOptionsChange({
      ...options,
      secureJsonData: {
        [prop]: event.target.value,
      },
    })
  }

  onSecureSettingReset = (prop: string) => () => {
    const { onOptionsChange, options } = this.props
    onOptionsChange({
      ...options,
      secureJsonFields: {
        ...options.secureJsonFields,
        [prop]: false,
      },
      secureJsonData: {
        ...options.secureJsonData,
        [prop]: '',
      },
    })
  }

  render() {
    const { options } = this.props
    const { jsonData, secureJsonFields } = options
    const secureJsonData = (options.secureJsonData || {}) as HistorianSecureJsonData

    return (
      <div className="gf-form-group">
        <FieldSet label="Connection settings">
          <InlineFieldRow>
            <InlineField label="URL" labelWidth={20} tooltip="Specify the URL on which to contact the rest API">
              <Input
                width={61}
                name="url"
                onChange={this.onSettingChange('url')}
                value={jsonData.url || ''}
                placeholder="http://127.0.0.1:8000"
              />
            </InlineField>
          </InlineFieldRow>
          <InlineFieldRow>
            <InlineField label="Token" labelWidth={20}>
              <SecretInput
                name="token"
                isConfigured={(secureJsonFields && secureJsonFields.token) as boolean}
                value={secureJsonData.token || ''}
                placeholder="token"
                width={61}
                onReset={this.onSecureSettingReset('token')}
                onChange={this.onSecureSettingChange('token')}
              />
            </InlineField>
          </InlineFieldRow>
          <InlineFieldRow>
            <InlineField
              label="Organization"
              labelWidth={20}
              tooltip="Specify the organization UUID, this can be found in the Factry Historian under Configuration > Organizations."
            >
              <Input
                width={61}
                name="organization"
                onChange={this.onSettingChange('organization')}
                value={jsonData.organization || ''}
              />
            </InlineField>
          </InlineFieldRow>
          <InlineFieldRow>
            <InlineField
              label="Default tab"
              labelWidth={20}
              tooltip="The default selected tab when opening a new query"
            >
              <Select
                options={this.tabOptions}
                value={jsonData.defaultTab ?? TabIndex.Assets}
                onChange={this.onDefaultTabChange}
              />
            </InlineField>
          </InlineFieldRow>
        </FieldSet>
        <FieldSet label="Display names">
          <InlineFieldRow>
            <InlineField
              label="Assets"
              labelWidth={20}
              tooltip={`${displayNameTooltip} Labels: AssetPath, AssetName, AssetProperty, MeasurementName, DatabaseName, Description, QueryName, Aggregation, status and any tag.`}
            >
              <Input
                width={61}
                name="displayNameAssets"
                onChange={this.onSettingChange('displayNameAssets')}
                value={jsonData.displayNameAssets || ''}
                placeholder={'${__field.labels["AssetPath"]}\\\\${__field.labels["AssetProperty"]}'}
              />
            </InlineField>
          </InlineFieldRow>
          <InlineFieldRow>
            <InlineField
              label="Measurements"
              labelWidth={20}
              tooltip={`${displayNameTooltip} Labels: MeasurementName, DatabaseName, Description, QueryName, Aggregation, status and any tag.`}
            >
              <Input
                width={61}
                name="displayNameMeasurements"
                onChange={this.onSettingChange('displayNameMeasurements')}
                value={jsonData.displayNameMeasurements || ''}
                placeholder={'${__field.labels["MeasurementName"]}'}
              />
            </InlineField>
          </InlineFieldRow>
        </FieldSet>
      </div>
    )
  }
}
