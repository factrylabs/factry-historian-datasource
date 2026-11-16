import React, { Component } from 'react'
import { RadioButtonGroup, InlineField, InlineFieldRow } from '@grafana/ui'
import { CoreApp, dateTime, QueryEditorProps } from '@grafana/data'
import { getTemplateSrv } from '@grafana/runtime'
import { Assets } from 'QueryEditor/Assets'
import { Events } from 'QueryEditor/Events'
import { RawQueryEditor } from 'QueryEditor/RawQueryEditor'
import { LookupTables } from 'QueryEditor/LookupTables'
import { Measurements } from 'QueryEditor/Measurements'
import {
  defaultQueryOptions,
  isLookupTablesEnabled,
  isMatchModeEnabled,
  migrateMeasurementQuery,
} from 'QueryEditor/util'
import { DataSource } from './datasource'
import {
  HistorianDataSourceOptions,
  MeasurementQuery,
  Query,
  RawQuery,
  QueryEditorState,
  EventQuery,
  AssetMeasurementQuery,
  TabIndex,
  PropertyType,
  EventPropertyFilter,
  TimeRange,
  LookupTableQuery,
} from './types'

type Props = QueryEditorProps<DataSource, Query, HistorianDataSourceOptions>

export class QueryEditor extends Component<Props, QueryEditorState> {
  constructor(props: QueryEditorProps<DataSource, Query, HistorianDataSourceOptions>) {
    super(props)
    this.onChangeRawQuery = this.onChangeRawQuery.bind(this)
    this.onChangeMeasurementQuery = this.onChangeMeasurementQuery.bind(this)
    this.onChangeAssetMeasurementQuery = this.onChangeAssetMeasurementQuery.bind(this)
    this.onChangeEventQuery = this.onChangeEventQuery.bind(this)
    this.onChangeLookupTableQuery = this.onChangeLookupTableQuery.bind(this)
    this.onChangeSeriesLimit = this.onChangeSeriesLimit.bind(this)
  }

  mountFinished = false
  eventQueryShown = false
  appIsAlertingType = this.props.app === CoreApp.CloudAlerting || this.props.app === CoreApp.UnifiedAlerting
  state = {
    tabIndex: this.props.datasource.defaultTab,
    assetMeasurementQuery: {
      AssetProperties: [] as string[],
      Assets: [] as string[],
      Options: defaultQueryOptions(this.appIsAlertingType),
    },
    measurementQuery: {
      Databases: [] as string[],
      Measurements: [] as string[],
      IsRegex: false,
      Options: defaultQueryOptions(this.appIsAlertingType),
    },
    eventQuery: {
      Type: PropertyType.Simple,
      Assets: [] as string[],
      Statuses: [] as string[],
      PropertyFilter: [] as EventPropertyFilter[],
      EventTypes: [] as string[],
      Properties: [] as string[],
      QueryAssetProperties: false,
      OverrideAssets: [] as string[],
      Limit: 1000,
      OverrideTimeRange: false,
      TimeRange: {
        from: dateTime(this.props.range?.from).toISOString(),
        to: dateTime(this.props.range?.to).toISOString(),
      } as TimeRange,
    },
    rawQuery: {
      Query: '',
    },
    lookupTableQuery: {
      LookupTable: '',
      Columns: [] as string[],
      Limit: 1000,
    },
  } as QueryEditorState

  templateVariables = getTemplateSrv()
    .getVariables()
    .map((e) => {
      return { label: `$${e.name}`, value: `$${e.name}` }
    })

  async componentDidMount(): Promise<void> {
    const { query } = this.props
    // The default event query depends on the historian version, so load it first.
    try {
      await this.props.datasource.getInfo()
    } catch (_) {}
    this.mountFinished = true
    this.setTabIndex(query.tabIndex ?? this.state.tabIndex)
  }

  setTabIndex(index: number): void {
    this.setState(
      (prevState) => {
        return { ...prevState, tabIndex: index }
      },
      () => {
        switch (index) {
          case TabIndex.Assets: {
            const query =
              this.props.query.queryType === 'AssetMeasurementQuery'
                ? (this.props.query.query as AssetMeasurementQuery)
                : undefined
            this.onChangeAssetMeasurementQuery(query ?? this.state.assetMeasurementQuery)
            break
          }
          case TabIndex.Measurements: {
            const query =
              this.props.query.queryType === 'MeasurementQuery'
                ? migrateMeasurementQuery(this.props.query.query as MeasurementQuery)
                : undefined
            this.onChangeMeasurementQuery(query ?? this.state.measurementQuery)
            break
          }
          case TabIndex.Events: {
            const query =
              this.props.query.queryType === 'EventQuery' ? (this.props.query.query as EventQuery) : undefined
            this.onChangeEventQuery(query ?? this.newEventQuery())
            break
          }
          case TabIndex.RawQuery: {
            const query = this.props.query.queryType === 'RawQuery' ? (this.props.query.query as RawQuery) : undefined
            this.onChangeRawQuery(query ?? this.state.rawQuery)
            break
          }
          case TabIndex.LookupTables: {
            const query =
              this.props.query.queryType === 'LookupTableQuery'
                ? (this.props.query.query as LookupTableQuery)
                : undefined
            this.onChangeLookupTableQuery(query ?? this.state.lookupTableQuery)
            break
          }
        }
      }
    )
  }

  // Below 8.4 the mode is hidden and ignored. A stored mode would apply after a Historian
  // upgrade and change what the panel returns, so it is only set when the historian has it.
  // Once an event query was shown, the cached one comes back unchanged, so a saved query
  // without a mode keeps the legacy filter after a tab switch.
  newEventQuery(): EventQuery {
    const eventQuery = this.state.eventQuery
    if (this.eventQueryShown || !isMatchModeEnabled(this.props.datasource.historianInfo?.Version)) {
      return eventQuery
    }
    return { ...eventQuery, MatchMode: 'overlapping' }
  }

  onChangeAssetMeasurementQuery(assetMeasurementQuery: AssetMeasurementQuery): void {
    const { onChange, query } = this.props
    const updatedQuery = JSON.parse(JSON.stringify(query)) as Query
    updatedQuery.queryType = 'AssetMeasurementQuery'
    updatedQuery.query = assetMeasurementQuery
    updatedQuery.tabIndex = TabIndex.Assets
    updatedQuery.historianInfo = this.props.datasource.historianInfo
    onChange(updatedQuery)
    this.onRunQuery(this.props)
    this.setState({
      ...this.state,
      assetMeasurementQuery: assetMeasurementQuery,
    } as QueryEditorState)
  }

  onChangeMeasurementQuery(measurementQuery: MeasurementQuery): void {
    const { onChange, query } = this.props
    const updatedQuery = JSON.parse(JSON.stringify(query)) as Query
    updatedQuery.queryType = 'MeasurementQuery'
    updatedQuery.query = measurementQuery
    updatedQuery.tabIndex = TabIndex.Measurements
    updatedQuery.historianInfo = this.props.datasource.historianInfo
    onChange(updatedQuery)
    this.onRunQuery(this.props)
    this.setState({
      ...this.state,
      measurementQuery: measurementQuery,
    } as QueryEditorState)
  }

  onChangeRawQuery(rawQuery: RawQuery): void {
    const { onChange, query } = this.props
    const updatedQuery = JSON.parse(JSON.stringify(query)) as Query
    updatedQuery.queryType = 'RawQuery'
    updatedQuery.query = rawQuery
    updatedQuery.tabIndex = TabIndex.RawQuery
    updatedQuery.historianInfo = this.props.datasource.historianInfo
    onChange(updatedQuery)
    this.onRunQuery(this.props)
    this.setState({
      ...this.state,
      rawQuery: rawQuery,
    } as QueryEditorState)
  }

  onChangeEventQuery(eventQuery: EventQuery): void {
    const { onChange, query } = this.props
    const updatedQuery = JSON.parse(JSON.stringify(query)) as Query
    updatedQuery.queryType = 'EventQuery'
    updatedQuery.query = eventQuery
    updatedQuery.tabIndex = TabIndex.Events
    updatedQuery.historianInfo = this.props.datasource.historianInfo

    updatedQuery.query = {
      ...eventQuery,
    }

    onChange(updatedQuery)
    this.onRunQuery(this.props)
    this.eventQueryShown = true
    this.setState({
      ...this.state,
      eventQuery: eventQuery,
    } as QueryEditorState)
  }

  onChangeLookupTableQuery(lookupTableQuery: LookupTableQuery): void {
    const { onChange, query } = this.props
    const updatedQuery = JSON.parse(JSON.stringify(query)) as Query
    updatedQuery.queryType = 'LookupTableQuery'
    updatedQuery.query = lookupTableQuery
    updatedQuery.tabIndex = TabIndex.LookupTables
    updatedQuery.historianInfo = this.props.datasource.historianInfo
    onChange(updatedQuery)
    this.onRunQuery(this.props)
    this.setState({
      ...this.state,
      lookupTableQuery: lookupTableQuery,
    } as QueryEditorState)
  }

  onChangeSeriesLimit(value: number | string): void {
    const { onChange, query } = this.props
    if (query.seriesLimit === value) {
      return
    }
    const updatedQuery = JSON.parse(JSON.stringify(query)) as Query
    updatedQuery.seriesLimit = value
    updatedQuery.historianInfo = this.props.datasource.historianInfo
    onChange(updatedQuery)
    this.onRunQuery(this.props)
  }

  onRunQuery(
    props: Readonly<Props> &
      Readonly<{
        children?: React.ReactNode
      }>
  ) {
    if (!this.mountFinished) {
      return
    }

    if (!this.props.query.queryType) {
      return
    }

    this.props.onRunQuery()
  }

  render() {
    const tabs = [
      {
        title: 'Assets',
        content: this.props.query.queryType === 'AssetMeasurementQuery' && (
          <Assets
            query={this.props.query.query as AssetMeasurementQuery}
            seriesLimit={this.props.query.seriesLimit}
            datasource={this.props.datasource}
            appIsAlertingType={this.appIsAlertingType}
            templateVariables={this.templateVariables}
            onChangeAssetMeasurementQuery={this.onChangeAssetMeasurementQuery}
            onChangeSeriesLimit={this.onChangeSeriesLimit}
          />
        ),
      },
      {
        title: 'Measurements',
        content: this.props.query.queryType === 'MeasurementQuery' && (
          <Measurements
            query={this.props.query.query as MeasurementQuery}
            seriesLimit={this.props.query.seriesLimit}
            appIsAlertingType={this.appIsAlertingType}
            datasource={this.props.datasource}
            templateVariables={this.templateVariables}
            onChangeMeasurementQuery={this.onChangeMeasurementQuery}
            onChangeSeriesLimit={this.onChangeSeriesLimit}
          />
        ),
      },
      {
        title: 'Events',
        content: this.props.query.queryType === 'EventQuery' && (
          <Events
            range={this.props.range}
            query={this.props.query.query as EventQuery}
            seriesLimit={this.props.query.seriesLimit}
            datasource={this.props.datasource}
            appIsAlertingType={this.appIsAlertingType}
            onChangeEventQuery={this.onChangeEventQuery}
            onChangeSeriesLimit={this.onChangeSeriesLimit}
          />
        ),
      },
      {
        title: 'Raw',
        content: this.props.query.queryType === 'RawQuery' && (
          <RawQueryEditor
            query={this.props.query.query as RawQuery}
            datasource={this.props.datasource}
            onChangeRawQuery={this.onChangeRawQuery}
          />
        ),
      },
      {
        title: 'Lookup tables',
        // Hidden on a historian without the lookup table endpoints, but kept in the array:
        // the tab index is the position here and is persisted in saved dashboards.
        //
        // A panel already saved as a lookup table query keeps its tab whatever the historian
        // says, because the tab index is persisted too: hiding it would leave the panel on a
        // tab that is not in the list, showing its editor with nothing selected above it. The
        // editor then reports for itself that the tables cannot be read, which beats silently
        // moving the panel to another tab and rewriting the query it holds.
        available:
          isLookupTablesEnabled(this.props.datasource.historianInfo?.Version) ||
          this.props.query.queryType === 'LookupTableQuery',
        content: this.props.query.queryType === 'LookupTableQuery' && (
          <LookupTables
            query={this.props.query.query as LookupTableQuery}
            datasource={this.props.datasource}
            result={this.props.data?.series.find((frame) => frame.refId === this.props.query.refId)}
            onChangeLookupTableQuery={this.onChangeLookupTableQuery}
          />
        ),
      },
    ]

    return (
      <>
        <InlineFieldRow>
          <InlineField>
            <RadioButtonGroup
              onChange={(e) => this.setTabIndex(e ?? 0)}
              value={this.state.tabIndex}
              options={tabs
                .map((tab, idx) => ({ label: tab.title, value: idx, available: tab.available ?? true }))
                .filter((tab) => tab.available)}
            />
          </InlineField>
        </InlineFieldRow>
        {this.mountFinished && this.props.query.query && tabs[this.state.tabIndex].content}
      </>
    )
  }
}
