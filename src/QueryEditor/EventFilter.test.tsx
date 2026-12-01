import React from 'react'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { EventFilter } from './EventFilter'
import { QueryTag } from 'components/TagsSection/TagsSection'
import { DataSource } from 'datasource'
import { EventQuery, EventType, EventTypeProperty, PropertyDatatype, PropertyType } from 'types'

const mockPublish = jest.fn()
jest.mock('@grafana/runtime', () => ({
  getTemplateSrv: () => ({ getVariables: () => [] }),
  getAppEvents: () => ({ publish: mockPublish }),
  config: { featureToggles: {} },
}))

jest.mock('@grafana/ui', () => ({
  InlineField: ({ label, children }: { label: string; children: React.ReactNode }) => (
    <div>
      <label>{label}</label>
      {children}
    </div>
  ),
  InlineFieldRow: ({ children }: { children: React.ReactNode }) => <div>{children}</div>,
  Select: () => null,
  MultiSelect: () => null,
}))

// Cascader test double: surface initialLabel as an input value so we can assert
// on the label EventFilter passes down.
jest.mock('components/Cascader/Cascader', () => ({
  __esModule: true,
  default: ({ initialLabel, onOpen }: { initialLabel: string; onOpen?: () => void }) => (
    <input data-testid="assets" readOnly value={initialLabel} onFocus={onOpen} />
  ),
}))

// TagsSection test double: keeps a handle on the props EventFilter passes down
// so tests can drive the WHERE section without rendering the real editor.
let mockTagsSectionOnChange: ((tags: QueryTag[]) => void) | undefined
let mockTagsSectionGetTagKeyOptions: (() => Promise<string[]>) | undefined
jest.mock('components/TagsSection/TagsSection', () => ({
  TagsSection: ({
    onChange,
    getTagKeyOptions,
  }: {
    onChange: (tags: QueryTag[]) => void
    getTagKeyOptions: () => Promise<string[]>
  }) => {
    mockTagsSectionOnChange = onChange
    mockTagsSectionGetTagKeyOptions = getTagKeyOptions
    return null
  },
}))

const createMockDatasource = (overrides: Partial<Record<keyof DataSource, unknown>> = {}) =>
  ({
    getAssets: jest.fn().mockResolvedValue([]),
    getEventTypes: jest.fn().mockResolvedValue([]),
    getEventTypeProperties: jest.fn().mockResolvedValue([]),
    getEventConfigurations: jest.fn().mockResolvedValue([]),
    multiSelectReplace: (value: string) => [value],
    containsTemplate: () => false,
    historianInfo: { Version: '' },
    ...overrides,
  } as unknown as DataSource)

const renderComponent = (assets: string[], datasource: DataSource = createMockDatasource()) => {
  const query: EventQuery = {
    Assets: assets,
    EventTypes: [],
    Properties: [],
    Statuses: [],
    PropertyFilter: [],
  } as unknown as EventQuery

  return render(<EventFilter query={query} datasource={datasource} onChangeQuery={jest.fn()} />)
}

const versionedDatasource = (version: string) =>
  createMockDatasource({ historianInfo: { Version: version }, resolveAssets: jest.fn().mockResolvedValue([]) })

describe('EventFilter', () => {
  it('displays a regex asset instead of clearing it', async () => {
    renderComponent(['/pump.*/'])

    await waitFor(() => {
      expect(screen.getByTestId('assets')).toHaveValue('/pump.*/')
    })
  })

  it('displays a template variable asset', async () => {
    renderComponent(['$myVar'])

    await waitFor(() => {
      expect(screen.getByTestId('assets')).toHaveValue('$myVar')
    })
  })

  it('resolves the datatype of a parent property when the event types are a template variable', async () => {
    const eventTypes: EventType[] = [
      { Name: 'Batch', UUID: 'batch-uuid', Description: '' },
      { Name: 'Phase', UUID: 'phase-uuid', Description: '', ParentUUID: 'batch-uuid' },
    ]
    const eventTypeProperties: EventTypeProperty[] = [
      {
        Name: 'Batch number',
        UUID: 'prop-1',
        EventTypeUUID: 'batch-uuid',
        Datatype: PropertyDatatype.String,
        Type: PropertyType.Simple,
      },
    ]
    const datasource = createMockDatasource({
      getEventTypes: jest.fn().mockResolvedValue(eventTypes),
      getEventTypeProperties: jest.fn().mockResolvedValue(eventTypeProperties),
      multiSelectReplace: (value: string) => (value === '$EventTypes' ? ['phase-uuid'] : [value]),
      containsTemplate: (value: string) => value.startsWith('$'),
    })
    const onChangeQuery = jest.fn()
    const query = {
      Assets: [],
      EventTypes: ['$EventTypes'],
      Properties: [],
      Statuses: [],
      PropertyFilter: [],
      IncludeParentInfo: true,
    } as unknown as EventQuery

    render(<EventFilter query={query} datasource={datasource} onChangeQuery={onChangeQuery} />)
    await waitFor(() => {
      expect(mockTagsSectionOnChange).toBeDefined()
    })

    act(() => {
      mockTagsSectionOnChange!([{ key: 'parent:Batch number', value: '$BatchNumber', operator: 'IN', condition: '' }])
    })

    expect(onChangeQuery).toHaveBeenCalledWith(
      expect.objectContaining({
        PropertyFilter: [
          expect.objectContaining({
            Property: 'parent:Batch number',
            Datatype: PropertyDatatype.String,
            Parent: true,
          }),
        ],
      })
    )
  })

  it('only offers parent keys that exist on the parent event type', async () => {
    const eventTypes: EventType[] = [
      { Name: 'Batch', UUID: 'batch-uuid', Description: '' },
      { Name: 'Phase', UUID: 'phase-uuid', Description: '', ParentUUID: 'batch-uuid' },
    ]
    const simple = (name: string, uuid: string, eventTypeUUID: string): EventTypeProperty => ({
      Name: name,
      UUID: uuid,
      EventTypeUUID: eventTypeUUID,
      Datatype: PropertyDatatype.String,
      Type: PropertyType.Simple,
    })
    const datasource = createMockDatasource({
      getEventTypes: jest.fn().mockResolvedValue(eventTypes),
      getEventTypeProperties: jest
        .fn()
        .mockResolvedValue([
          simple('Batch number', 'prop-1', 'batch-uuid'),
          simple('Phase step', 'prop-2', 'phase-uuid'),
        ]),
      multiSelectReplace: (value: string) => (value === '$EventTypes' ? ['phase-uuid'] : [value]),
      containsTemplate: (value: string) => value.startsWith('$'),
    })
    const query = {
      Assets: [],
      EventTypes: ['$EventTypes'],
      Properties: [],
      Statuses: [],
      PropertyFilter: [],
      IncludeParentInfo: true,
    } as unknown as EventQuery

    render(<EventFilter query={query} datasource={datasource} onChangeQuery={jest.fn()} />)
    await waitFor(() => {
      expect(mockTagsSectionGetTagKeyOptions).toBeDefined()
    })

    const keys = await mockTagsSectionGetTagKeyOptions!()

    expect(keys).toContain('Phase step')
    expect(keys).toContain('parent:Batch number')
    // 'Phase step' exists on the child only, so it is not a parent key, and
    // 'Batch number' exists on the parent only, so it is not an own key.
    expect(keys).not.toContain('parent:Phase step')
    expect(keys).not.toContain('Batch number')
  })

  it('offers the event name as a filter key from historian v8.3.0', async () => {
    mockTagsSectionGetTagKeyOptions = undefined
    renderComponent([], versionedDatasource('v8.3.0'))
    await waitFor(() => {
      expect(mockTagsSectionGetTagKeyOptions).toBeDefined()
    })

    const keys = await mockTagsSectionGetTagKeyOptions!()

    expect(keys).toContain('event_name')
    expect(keys).toContain('parent:event_name')
  })

  it('does not offer the event name as a filter key before historian v8.3.0', async () => {
    mockTagsSectionGetTagKeyOptions = undefined
    renderComponent([], versionedDatasource('v8.2.0'))
    await waitFor(() => {
      expect(mockTagsSectionGetTagKeyOptions).toBeDefined()
    })

    const keys = await mockTagsSectionGetTagKeyOptions!()

    expect(keys).not.toContain('event_name')
    expect(keys).not.toContain('parent:event_name')
  })

  it('filters on the event name as a string', async () => {
    const onChangeQuery = jest.fn()
    const datasource = versionedDatasource('v8.3.0')
    const query = {
      Assets: [],
      EventTypes: [],
      Properties: [],
      Statuses: [],
      PropertyFilter: [],
    } as unknown as EventQuery

    render(<EventFilter query={query} datasource={datasource} onChangeQuery={onChangeQuery} />)
    await waitFor(() => {
      expect(mockTagsSectionOnChange).toBeDefined()
    })

    act(() => {
      mockTagsSectionOnChange!([{ key: 'parent:event_name', value: 'B-001', operator: '=', condition: '' }])
    })

    expect(onChangeQuery).toHaveBeenCalledWith(
      expect.objectContaining({
        PropertyFilter: [
          expect.objectContaining({
            Property: 'parent:event_name',
            Datatype: PropertyDatatype.String,
            Parent: true,
            Value: 'B-001',
          }),
        ],
      })
    )
  })

  // Before v8.3.0 event_name is an ordinary property, so its own datatype wins.
  it.each([
    ['v8.2.0', PropertyDatatype.Number],
    ['v8.3.0', PropertyDatatype.String],
  ])('resolves the datatype of an event_name filter on historian %s', async (version, datatype) => {
    const onChangeQuery = jest.fn()
    const datasource = createMockDatasource({
      historianInfo: { Version: version },
      resolveAssets: jest.fn().mockResolvedValue([]),
      getEventTypes: jest.fn().mockResolvedValue([{ Name: 'Batch', UUID: 'batch-uuid', Description: '' }]),
      getEventTypeProperties: jest.fn().mockResolvedValue([
        {
          Name: 'event_name',
          UUID: 'prop-1',
          EventTypeUUID: 'batch-uuid',
          Datatype: PropertyDatatype.Number,
          Type: PropertyType.Simple,
        },
      ]),
    })
    const query = {
      Assets: [],
      EventTypes: ['batch-uuid'],
      Properties: [],
      Statuses: [],
      PropertyFilter: [],
    } as unknown as EventQuery

    mockTagsSectionOnChange = undefined
    render(<EventFilter query={query} datasource={datasource} onChangeQuery={onChangeQuery} />)
    await waitFor(() => {
      expect(mockTagsSectionOnChange).toBeDefined()
    })

    act(() => {
      mockTagsSectionOnChange!([{ key: 'event_name', value: '5', operator: '=', condition: '' }])
    })

    expect(onChangeQuery).toHaveBeenCalledWith(
      expect.objectContaining({
        PropertyFilter: [expect.objectContaining({ Property: 'event_name', Datatype: datatype })],
      })
    )
  })

  it('still renders the editor when resolving the saved assets fails', async () => {
    jest.spyOn(console, 'error').mockImplementation(() => {})
    const datasource = createMockDatasource({
      historianInfo: { Version: 'v8.2.0' },
      resolveAssets: jest.fn().mockRejectedValue(new Error('historian down')),
    })
    renderComponent(['/pump.*/'], datasource)

    await waitFor(() => {
      expect(screen.getByTestId('assets')).toHaveValue('/pump.*/')
    })
  })

  it('reports a failed asset load when the asset picker opens', async () => {
    jest.spyOn(console, 'error').mockImplementation(() => {})
    const datasource = createMockDatasource({
      historianInfo: { Version: 'v8.2.0' },
      getAssets: jest.fn().mockRejectedValue(new Error('historian down')),
    })
    renderComponent([], datasource)

    const input = await screen.findByTestId('assets')
    mockPublish.mockClear()
    fireEvent.focus(input)

    await waitFor(() => {
      expect(mockPublish).toHaveBeenCalled()
    })
  })
})
