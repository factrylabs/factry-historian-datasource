import React from 'react'
import { render, screen, act, waitFor, fireEvent } from '@testing-library/react'
import { QueryEditor } from './QueryEditor'
import { DataSource } from './datasource'
import { Query, TabIndex } from './types'
import { dateTime } from '@grafana/data'

// Mock @grafana/runtime before importing QueryEditor
jest.mock('@grafana/runtime', () => ({
  getTemplateSrv: () => ({ getVariables: () => [] }),
  config: { featureToggles: {} },
}))

// Mock heavy sub-editors to isolate QueryEditor rendering logic
jest.mock('QueryEditor/Assets', () => ({
  Assets: () => <div data-testid="assets-editor">Assets</div>,
}))
jest.mock('QueryEditor/Measurements', () => ({
  Measurements: () => <div data-testid="measurements-editor">Measurements</div>,
}))
jest.mock('QueryEditor/Events', () => ({
  Events: () => <div data-testid="events-editor">Events</div>,
}))
jest.mock('QueryEditor/RawQueryEditor', () => ({
  RawQueryEditor: () => <div data-testid="raw-query-editor">Raw</div>,
}))
jest.mock('QueryEditor/LookupTables', () => ({
  LookupTables: () => <div data-testid="lookup-tables-editor">Lookup tables</div>,
}))

const mockDatasource = {
  getInfo: jest.fn().mockResolvedValue({}),
  defaultTab: TabIndex.Measurements,
  historianInfo: undefined,
} as unknown as DataSource

function makeQuery(overrides: Partial<Query> = {}): Query {
  return {
    refId: 'A',
    tabIndex: TabIndex.Measurements,
    seriesLimit: 0,
    query: {} as any,
    queryType: 'MeasurementQuery',
    ...overrides,
  }
}

const defaultProps = {
  datasource: mockDatasource,
  query: makeQuery(),
  onChange: jest.fn(),
  onRunQuery: jest.fn(),
  range: {
    from: dateTime('2024-01-01'),
    to: dateTime('2024-01-02'),
    raw: { from: 'now-1d', to: 'now' },
  },
}

describe('QueryEditor', () => {
  beforeEach(() => {
    jest.clearAllMocks()
  })

  it('renders the tab buttons', async () => {
    render(<QueryEditor {...defaultProps} />)

    await waitFor(() => {
      expect(screen.getByText('Assets')).toBeInTheDocument()
      expect(screen.getByText('Measurements')).toBeInTheDocument()
      expect(screen.getByText('Events')).toBeInTheDocument()
      expect(screen.getByText('Raw')).toBeInTheDocument()
    })
  })

  // The tab is offered on a historian that has the endpoints, and hidden on one that does
  // not, since a query from it could only 404.
  describe('the Lookup tables tab', () => {
    const on = (version: string | undefined) =>
      ({ ...mockDatasource, historianInfo: version ? { Version: version } : undefined } as unknown as DataSource)

    it('is offered on a historian that supports it', async () => {
      render(<QueryEditor {...defaultProps} datasource={on('v8.3.0')} />)

      await waitFor(() => expect(screen.getByText('Lookup tables')).toBeInTheDocument())
    })

    it('is hidden on a historian that does not', async () => {
      render(<QueryEditor {...defaultProps} datasource={on('v8.2.0')} />)

      await waitFor(() => expect(screen.getByText('Measurements')).toBeInTheDocument())
      expect(screen.queryByText('Lookup tables')).not.toBeInTheDocument()
    })

    // A panel saved on this tab keeps it even there: the tab index is persisted, so hiding the
    // tab would leave the panel showing the editor with no tab selected above it. Moving it
    // elsewhere would rewrite the query the panel holds.
    it('is kept for a panel already saved as a lookup table query', async () => {
      const query = makeQuery({ queryType: 'LookupTableQuery', tabIndex: TabIndex.LookupTables })
      render(<QueryEditor {...defaultProps} datasource={on('v8.2.0')} query={query} />)

      await waitFor(() => expect(screen.getByText('Lookup tables')).toBeInTheDocument())
      expect(screen.getByTestId('lookup-tables-editor')).toBeInTheDocument()
    })

    // A table can hold far more rows than a panel should load at once.
    it('starts a new query with a row limit', async () => {
      const onChange = jest.fn()
      render(<QueryEditor {...defaultProps} datasource={on('v8.3.0')} onChange={onChange} />)
      await waitFor(() => expect(screen.getByText('Lookup tables')).toBeInTheDocument())

      await act(async () => {
        fireEvent.click(screen.getByText('Lookup tables'))
      })

      const lastCall = onChange.mock.calls[onChange.mock.calls.length - 1][0]
      expect(lastCall.queryType).toBe('LookupTableQuery')
      expect(lastCall.query).toEqual({ LookupTable: '', Columns: [], Limit: 1000 })
    })
  })

  it('calls datasource.getInfo on mount', async () => {
    render(<QueryEditor {...defaultProps} />)

    await waitFor(() => {
      expect(mockDatasource.getInfo).toHaveBeenCalledTimes(1)
    })
  })

  it('renders Measurements editor when queryType is MeasurementQuery', async () => {
    const query = makeQuery({ queryType: 'MeasurementQuery', tabIndex: TabIndex.Measurements })
    render(<QueryEditor {...defaultProps} query={query} />)

    await waitFor(() => {
      expect(screen.getByTestId('measurements-editor')).toBeInTheDocument()
    })
  })

  it('renders Assets editor when queryType is AssetMeasurementQuery', async () => {
    const query = makeQuery({ queryType: 'AssetMeasurementQuery', tabIndex: TabIndex.Assets })
    render(<QueryEditor {...defaultProps} query={query} />)

    await waitFor(() => {
      expect(screen.getByTestId('assets-editor')).toBeInTheDocument()
    })
  })

  it('renders Events editor when queryType is EventQuery', async () => {
    const query = makeQuery({ queryType: 'EventQuery', tabIndex: TabIndex.Events })
    render(<QueryEditor {...defaultProps} query={query} />)

    await waitFor(() => {
      expect(screen.getByTestId('events-editor')).toBeInTheDocument()
    })
  })

  it('renders Raw editor when queryType is RawQuery', async () => {
    const query = makeQuery({ queryType: 'RawQuery', tabIndex: TabIndex.RawQuery })
    render(<QueryEditor {...defaultProps} query={query} />)

    await waitFor(() => {
      expect(screen.getByTestId('raw-query-editor')).toBeInTheDocument()
    })
  })

  it('calls onChange when tab is switched', async () => {
    const onChange = jest.fn()
    const query = makeQuery({ queryType: 'MeasurementQuery', tabIndex: TabIndex.Measurements })
    render(<QueryEditor {...defaultProps} query={query} onChange={onChange} />)

    // Wait for mount to finish
    await waitFor(() => {
      expect(screen.getByTestId('measurements-editor')).toBeInTheDocument()
    })

    // Click the "Assets" tab button
    await act(async () => {
      fireEvent.click(screen.getByText('Assets'))
    })

    expect(onChange).toHaveBeenCalled()
    const lastCall = onChange.mock.calls[onChange.mock.calls.length - 1][0]
    expect(lastCall.queryType).toBe('AssetMeasurementQuery')
    expect(lastCall.tabIndex).toBe(TabIndex.Assets)
  })

  describe('the event query match mode', () => {
    // historianInfo is only known once getInfo resolves, as on a first panel load.
    const loadsInfo = (version: string, defaultTab = TabIndex.Measurements) =>
      ({
        ...mockDatasource,
        defaultTab,
        historianInfo: undefined,
        getInfo: jest.fn(async function (this: DataSource) {
          this.historianInfo = { Version: version } as DataSource['historianInfo']
        }),
      } as unknown as DataSource)

    const switchToEvents = async (query: Query, onChange: jest.Mock, datasource = loadsInfo('v8.4.0')) => {
      render(<QueryEditor {...defaultProps} datasource={datasource} query={query} onChange={onChange} />)
      await waitFor(() => {
        expect(screen.getByText('Events')).toBeInTheDocument()
      })
      await act(async () => {
        fireEvent.click(screen.getByText('Events'))
      })
      return onChange.mock.calls[onChange.mock.calls.length - 1][0]
    }

    it('defaults to overlapping for a new event query', async () => {
      const last = await switchToEvents(makeQuery(), jest.fn())

      expect(last.query.MatchMode).toBe('overlapping')
    })

    // The editor hides the mode below 8.4, so a stored mode would only apply after a Historian
    // upgrade and change what the panel returns without anyone editing it.
    it('is left unset for a new event query on a historian without match modes', async () => {
      const last = await switchToEvents(makeQuery(), jest.fn(), loadsInfo('v8.3.0'))

      expect(last.query.MatchMode).toBeUndefined()
    })

    it('defaults to overlapping for a new event query opened before the historian info loads', async () => {
      const onChange = jest.fn()
      const datasource = loadsInfo('v8.4.0', TabIndex.Events)
      render(
        <QueryEditor
          {...defaultProps}
          datasource={datasource}
          query={makeQuery({ tabIndex: undefined, queryType: undefined })}
          onChange={onChange}
        />
      )
      await waitFor(() => expect(datasource.getInfo).toHaveBeenCalled())
      await act(async () => {})

      expect(onChange.mock.calls[onChange.mock.calls.length - 1][0].queryType).toBe('EventQuery')
      expect(onChange.mock.calls[onChange.mock.calls.length - 1][0].query.MatchMode).toBe('overlapping')
    })

    // No mode keeps the historian's legacy filter, so saved panels return the same events.
    it('is left unset for a saved event query', async () => {
      const saved = makeQuery({
        queryType: 'EventQuery',
        tabIndex: TabIndex.Events,
        query: { Type: 'simple', Assets: [], PropertyFilter: [] } as any,
      })
      const onChange = jest.fn()
      render(<QueryEditor {...defaultProps} query={saved} onChange={onChange} />)
      await waitFor(() => {
        expect(screen.getByTestId('events-editor')).toBeInTheDocument()
      })

      expect(onChange).toHaveBeenCalled()
      expect(onChange.mock.calls[onChange.mock.calls.length - 1][0].query.MatchMode).toBeUndefined()
    })

    it('is left unset for a saved event query after switching to another tab and back', async () => {
      const saved = makeQuery({
        queryType: 'EventQuery',
        tabIndex: TabIndex.Events,
        query: { Type: 'simple', Assets: [], PropertyFilter: [] } as any,
      })
      const onChange = jest.fn()
      const datasource = loadsInfo('v8.4.0')
      // Grafana passes every onChange back in as the new query prop.
      const Panel = () => {
        const [query, setQuery] = React.useState(saved)
        return (
          <QueryEditor
            {...defaultProps}
            datasource={datasource}
            query={query}
            onChange={(q: Query) => {
              onChange(q)
              setQuery(q)
            }}
          />
        )
      }
      render(<Panel />)
      await waitFor(() => expect(screen.getByTestId('events-editor')).toBeInTheDocument())

      await act(async () => {
        fireEvent.click(screen.getByRole('radio', { name: 'Assets' }))
      })
      await act(async () => {
        fireEvent.click(screen.getByRole('radio', { name: 'Events' }))
      })

      const last = onChange.mock.calls[onChange.mock.calls.length - 1][0]
      expect(last.queryType).toBe('EventQuery')
      expect(last.query.MatchMode).toBeUndefined()
    })
  })

  it('does not show sub-editor content before mount finishes', () => {
    // Before componentDidMount resolves, mountFinished is false
    render(<QueryEditor {...defaultProps} />)

    // Sub-editors should NOT be present yet (mountFinished=false)
    expect(screen.queryByTestId('measurements-editor')).not.toBeInTheDocument()
  })
})
