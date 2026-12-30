# Changelog

> ⚠️ **Minimum supported Factry Historian version: v7.3.0.**
> Versions of this plugin from v4.0.0 onwards no longer ship compatibility code for Historian instances older than v7.3.0. Earlier Historian versions are not supported, so upgrade your Historian before updating this plugin.

## v4.3.0

### Changes

- **"Include last known point" and "Fill empty initial intervals" are faster on Historian v8.4.0 and later.** Historian adds the last known point to the query result itself. The plugin no longer sends an extra query per series that searches the full history, which could overload InfluxDB on large databases. Older Historians, `count` aggregations and queries on datatypes that Historian cannot combine with a last known point keep the extra queries. Existing panels can change in these ways:
  - A last known point more than 365 days before the time range is no longer found.
  - The extra `{status: Good}` series no longer shows up next to the series of a query without a tag filter. A series without points in the time range loses that label too, so check panel overrides that match on it. Its last known point can now have any status.

### Bug fixes

- Fixed "Include last known point" and "Fill empty initial intervals" in queries ordered by descending time. The last known point showed up before the newest point instead of after the oldest one, and the newest empty intervals were filled instead of the initial ones.
- Fixed "Fill empty initial intervals" filling intervals of a series without a last known point. A series with data in one interval got that value in every interval of the time range, and an empty interval after the first value was filled too.
- Fixed "Fill empty initial intervals" ignoring the limit for a series with only a last known point.
- Fixed "Fill empty initial intervals" skipping asset properties of a running event when another property has only a last known point.
- Fixed "Changes only" in queries ordered by descending time showing the last point of a run of equal values instead of the point where the value changed.

## v4.2.0

### Features

- **Event queries can include events that are only partly inside the time range.** A new Match mode on the Events tab picks which events a query returns: Contained (start and stop in the range), Starts in range, Ends in range, or Overlapping (active at any time in the range, running events included). New event queries and annotations default to Overlapping, so an event that started before the dashboard range still shows up. Existing panels, and panels created against an older Historian, keep Contained and return the same events as before, also after the Historian is upgraded. Requires Historian v8.4.0 or newer, and the option is hidden on older Historians.
- **Event names in event queries.** Simple event queries return an `EventName` column with the name of each event, normally its batch ID, and `Parent_EventName` when parent info is included. Periodic queries add `EventName` and `Parent_EventName` labels. The WHERE filter offers `event_name` and `parent:event_name` to filter events on their own name or their parent's, for example all phases of batch `B-042`. Requires Historian v8.3.0 or newer: on older Historians the column stays empty and the filter keys are hidden. An event property named `EventName` now shows as `EventName (property)`, as a column and as a label.

### Bug fixes

- Fixed `${__field.name}` and `${__field.labels}` staying as literal text in the datasource display name template. They now render the same as in a panel Display name when "Add metadata as labels" is on.

## v4.1.0

### Features

- **Lookup tables in the query editor.** A new tab reads a lookup table into a table panel. Pick the table and its columns, and filter the rows with conditions combined by AND and OR, nested in groups. Filter values take dashboard variables. A query returns at most 1000 rows by default: move through the rest with the page field or a `$page` variable, or set the limit to 0 to read every row. Requires Historian v8.3.0 or newer.
- **Lookup table values variable.** Lists the values of one lookup table column, optionally showing another column as the label. A row filter lets one variable depend on another, for example only the machines on `$line`. Requires Historian v8.3.0 or newer.
- **Default display name per tab.** The datasource settings take an optional display name template for the Assets tab and one for the Measurements tab, for example `${__field.labels["AssetProperty"]}` to show only the property name instead of the full asset path. It applies to every query of that tab, also in existing panels, so one naming convention covers all dashboards. A Display name set on a panel still takes precedence, and an empty template keeps the current names.
- **Queries can be named to tell their series apart.** A Query name under Advanced options is put in front of the name of every series the query returns, so two queries on the same measurement with different aggregations no longer give series with the same name. Display name templates can use it as `${__field.labels.QueryName}`, and the aggregation function as `${__field.labels.Aggregation}`. Queries without a name keep their current series names.

### Bug fixes

- Fixed the event property values variable query failing or ignoring its property filters when a filter uses `EXISTS`, `NOT EXISTS`, `IS NULL` or `IS NOT NULL`.
- Fixed the event property values variable query ignoring parent property filters and filters on a boolean property set to `true`.
- Fixed event property filters whose template variable resolves to nothing being sent as `NaN` or an empty value instead of being skipped, and variables in property filters of older saved queries not being resolved.
- Fixed `IN` and `NOT IN` event property filters on a number or boolean property sending their values as strings, so filtering on a multi-value variable did not apply.
- Fixed the search suggestions of the asset picker staying open after clicking outside it. They now also close on Escape.
- Fixed event queries failing with "frame has different field lengths" when the event type has a property named like a built-in column, such as `Duration` or `StartTime`. Such a property now shows as its own column with a ` (property)` suffix.
- Fixed a series limit returning a different set of series on every refresh. A query that hits the limit now keeps the first series, sorted by asset path and property name.
- Fixed the asset properties dropdown offering nothing to pick when the asset path is a regex spanning several tree levels, or a variable holding an asset path, while the query itself returned data. The editor now resolves assets the same way the query does.
- Fixed the event filter staying on its loading view, and the asset pickers opening empty, when Historian failed to load the assets.
- Fixed event queries in saved panels failing after Historian was downgraded below v8.2. The plugin now uses the version Historian reports, not the one saved with the panel.

### Changes

- **Event queries use the event query endpoint of Historian v8.2 and later.** Event queries are sent as one `POST /api/events/query` request. A simple event query that selects some properties now returns only those. On Historian v8.3.0 and later, Historian leaves out the other properties itself, which makes responses for event types with many properties smaller. Periodic event queries still read every property.
- **All resource lookups are now served from the backend resolution cache.** Measurements, collectors, event types, event type properties and event configurations join the assets, asset properties and databases cached in v4.0.0, under the same `resolutionCacheTTL` setting. Live data is never cached: tag keys and values, event property values, and the measurement and event queries themselves always reach Historian.

## v4.0.1

released: 08/09/2026

### Misc

- Updated dependencies to close known security issues.
- The test coverage tooling is no longer part of the released plugin.

## v4.0.0

released: 31/08/2026

### ⚠️ Breaking changes

- Factry Historian v7.3.0 is now the minimum supported version. Upgrade your Historian before updating the plugin.
- All filtering of assets, event types and asset properties is done by Historian. The plugin no longer falls back to fetching everything and filtering it itself, which only older Historian versions needed.
- Features that were hidden on older Historian versions are now always available: datatype filters, value filters, the regex, `IN`, `IS NULL` and duration event property filters, periodic-with-dimension property types, the time-weighted average aggregation, the event property values variable query and the asset property keyword and datatype variable filters.

### Bug fixes

- Fixed asset, event type and event configuration filters not being applied to event queries and to the event property values variable query on Historian v8.2 and later.

### Changes

- **Resolved asset and measurement metadata is now cached.** An asset-measurement query used to resolve its assets and properties against Historian on every panel of every dashboard refresh. The plugin now reuses the resolution for 60 seconds by default, and collapses concurrent lookups for the same assets into a single request, so a cold dashboard load resolves once instead of once per panel.

  - The lifetime is set with the `resolutionCacheTTL` datasource setting: a number of seconds, `"0"` to disable. It is a provisioning setting like `timeout` and `queryTimeout`, so it is set in the datasource YAML rather than in the UI:

    ```yaml
    datasources:
      - name: 'Factry Historian'
        type: 'factry-historian-datasource'
        jsonData:
          resolutionCacheTTL: '60'
    ```

  - The TTL is also the bound on staleness: after an asset is reconfigured, dashboards keep showing the previous resolution for at most that long. Lower it if your assets are reconfigured while operators watch the result, and set it to `"0"` if no staleness is acceptable at all.
  - The connection test is never served from the cache.

- **Assets addressed by path resolve in one request.** A query listing several asset paths issued one request per path, and Historian rebuilds its whole asset-path tree for each one. The paths now go out as a single filter, in batches sized to keep the request URL within proxy limits.

## v3.3.0

released: 11/08/2026

### Changes

- The asset tree cascader loads nodes on demand instead of fetching the whole tree up front, which keeps the asset pickers responsive on large trees. Requires Historian v8.2.0 or later; earlier versions keep loading the tree eagerly.
- Requests to the Historian API identify themselves with a `User-Agent` of `factry-historian-datasource/<version>`.
- Historian failures are reported to Grafana as downstream errors carrying their original status code, so a 429 or a 504 is no longer attributed to the plugin.

### Bug fixes

- Fixed regex input disappearing in every field that accepts a regex.
- Fixed the event property pickers offering parent properties that cannot match when the event type is selected through a template variable, and fixed the parent property datatype falling back to number in that case, which made the query fail.
- Fixed template variables not being interpolated in event query options, event filter statuses and asset properties.
- Fixed a template variable that resolves to an empty value being sent as an empty query parameter, which Historian v8.2 and later reject. The filter is left out of the request instead, matching the behaviour before v8.2 tightened validation.
- Fixed a chained variable listing every measurement, asset property or event type property when its parent variable resolved to an empty value, instead of listing nothing.
- Fixed asset property value parsing, and derived the asset property column type from the named value field.
- Fixed asset property values being appended twice when a query returned multiple frames.
- Fixed an event with a parent reference but no parent data failing the query.
- Fixed `Parent_StopTime` being written to the event labels instead of the periodic column labels.
- Fixed unknown event property datatypes failing instead of falling back to a nullable string column.
- Fixed duplicate asset properties in measurement selection.
- Fixed the prepended last-known point being removed from frames that never received one.
- Fixed a `seriesLimit` of zero or less being applied as a limit instead of meaning unlimited.
- Fixed the Timeout, Query timeout and Skip TLS verify settings not being applied to the Historian client.
- Fixed percent-escaped path segments being decoded when the Historian URL contains a path prefix.
- Fixed the organization field in the datasource configuration reusing the URL field's name attribute.
- Fixed tag queries using a regex operator the API does not support.
- Fixed feature detection treating an unknown Historian version as supported, and corrected pre-release version comparison.
- Hardened variable queries against unknown query types, legacy migrated property filters and filters modified in place.
- Hardened query and frame handling against empty frames, missing aggregations, a zero query interval, out-of-range periodic values and frame merges with differing field counts.

### Misc

- Added an end-to-end testing framework
- Updated dependencies

## v3.2.1

released: 11/05/2026

### Bug fixes

- Replace limit number inputs with text inputs again
- Fix max values default being set to a low value
- Prevent datasource from trying to use unsupported asset API features when connecting to older Historian versions

## v3.2.0

released: 05/05/2026

### Changes

- Added a frame format option to control the shape of frames returned by queries.
- Changed the default event annotation query to ascending order, which better handles events without a stop time.
- Batched UUID asset lookups into a single request to reduce backend load.

### Bug fixes

- Fixed the last-known point being dropped when its type differed from the result series.
- Fixed parent event asset name and path resolution when including parent info in event queries.
- Fixed asset measurement queries returning only one result when multiple properties linked to the same measurement.
- Fixed asset property names containing commas being split into separate properties, and ensured Grafana's legacy `[[var]]` multi-value syntax expands correctly.
- Fixed limit field defaults not being initialised in explore views, which caused invalid queries.
- Fixed `No parent` no longer being displayed when reloading the Asset Variable editor.

## v3.1.0

released: 22/04/2026

### Changes

- Add support for using variables in all free-form text inputs
- Change limit number inputs to combobox
- Sort frames in a query result by name to ensure consistent ordering in the frontend

### Bug fixes

- Fixed using variables in SQL expressions.

### Misc

- Updated dependencies to address security vulnerabilities.
- Added frontend unit tests and configured jest.

## v3.0.1

released: 06/03/2026

### Bug fixes

- Fixed an issue escaping special characters when calling the historian API
- Fixed the asset selection cascader only showing root level assets

## v3.0.0

released: 05/03/2026

### ⚠️ Breaking changes

- Dropped support for Grafana versions earlier than **11.0**

### Changes

- Improve handling of dimension event properties in event queries when also querying asset properties
- Added options to order time series and events queries by both ascending and descending time
- Performance improvements when editing panels with multiple queries

### Bug fixes

- Fixed regex selection for measurements not always working correctly
- Filter out UUIDs from other datasources in query displays
- Fixed possible panic in the event query
- Sort labels to ensure consistent ordering of series in the frontend

## v2.4.0

released: 17/12/2025

### Changes

- Added option to align the start of an aggregation to the start of the query interval or to the truncated aggregation interval.
- Added option to override limit filter for measurement queries in dashboard variables.
- Updated the max measurements setting for measurement queries to be unlimited if set to 0.

### Bug fixes

- Avoid duplicate columns when a parent event has the same periodic property as the child event in event queries.

## v2.3.2

released: 21/10/2025

### Bug fixes

- Fixed an issue where dashboard variables of type Event Property Values could break if the configured Event Type was also a variable.

## v2.3.1

released: 11/08/2025

### Bug fixes

- Fixed dashboard variables of type `Event Property Values` not being migrated correctly and breaking dashboards

## v2.3.0

released: 27/06/2025

:::hint{type="warning"}
Migrating from an older version to v2.3.0 has the possibility to break dashboards that have variables of type `Event Property Values`. To mitigate, upgrade to v2.3.1 or later.
:::

### Changes

- Changed minimum Grafana version to 10.4.0
- Added support for time weighted average aggregation for historian version v7.3.0 and later.
- If no asset properties are selected in the assets query editor or in the events query editor, the query will now return data for all asset properties instead of no asset properties
- Changed default unit for event duration column to use `dtdhms` format
- Refresh data from Factry Historian when opening a selection field instead of only on dashboard load
- Added keyword and datatype filter for asset property variable query editor
- Debounce keyword searches in variable query editors to reduce query load
- Show asset path in asset property variable query editor to help distinguish between properties on assets with the same name but different paths
- Added a configurable limit to the events query editor to limit the amount of events returned, default is 1000, 0 means no limit
- Allow to select which parent event properties to include in the result and allow to filter on them
- Added event duration filter to the event query editor, also works with parent events
- Allow use of dashboard variables in measurement regex queries
- Moved settings related to aggregations and grouped them together
- Added filtering on datatypes for measurement, asset property and event type property queries
- Added an `Override time range` option to the event query editor
- Enabled support for sql expressions
- Filter out selected event types and asset properties when changing the selected assets
- Add the option to override assets to select asset properties on in the event query editor

### Bug fixes

- Fixed multi value filter for the event property values query
- Updating the selected databases in a measurement query will now correctly update the available measurements
- Fixed the display name for raw queries
- Fixed an issue when selecting parent event properties in the event query editor
- Don't show an error if the query returns no results
- Fixed UoM not being set for asset properties in event queries
- Fixed the use of dashboard variables in event property values variable queries
- Fixed a potential panicy race condition in the query handler that could be triggered by executing multiple queries.

## v2.2.0

released: 22/02/2025

### Changes

- Introduced the ability to include parent event information in event queries.
- Implemented support for event property value filters compatible with v7.2.0.
- Added an option to only return changed values in measurement queries.
- Added support for event properties with dimensions in event queries.
- Description of measurements and or asset properties are now available as labels in query results.

### Bug Fixes

- Checked the validity of regular expressions before sending them to the historian.
- Fixed issues with custom interval selection in the event query.
- Fixed an issue where modifying a duplicated panel could impact the original panel.

## v2.1.0

released: 18/11/2024

### Bug Fixes

- Resolved issue where only one result was returned when multiple assets were queried in the asset property query.
- Corrected results for asset property queries using a regular expression.
- Ensured re-rendering after mount completion in the query editor.
- Fixed saving of Grafana variables in annotation queries.
- Addressed issue where aggregation reset to 'last' instead of clearing.

### Changes

- Enabled aggregation over the entire time period of a dashboard.
- Added variable query for distinct event property values (requires historian > v7.2.0).
- Introduced support for value filters in time series queries (requires historian > v7.1.0).

## v2.0.4

released: 26/09/2024

### Changes

- Fixed logo in the README.
- The datasource now detects the running version of the historian and adapts to the available features.
- Error messages are now more descriptive.
- Enhanced units for event duration.

### Bug Fixes

- Resolved styling issue with the dropdown cascader in the asset property query editor.
- Resolved an issue where the repeat by variable feature was malfunctioning.

## v2.0.3

released: 02/08/2024

### Changes

- Fixed filtering of event types in the event query when using a regular expression for the assets
- Fixed event queries when filtering on multiple statuses

## v2.0.2

released: 04/07/2024

### Changes

- Added 'first', 'last' and 'count' as aggregation options for array datatypes
- Fixed event property type selection
- Fixed broken link in the README
- Reworked introduction in the README

## v2.0.1

### Changes

- Pass datasource request context to the historian client
- Automatic instance management for data source
- Removed pprof code

## v2.0.0

### Changes

- Enabled annotations for events
- Added dashboard variable query editors for: measurement, databases, assets, asset properties, event types and event type properties
- Improved support for dashboard variables
  - Can use everywhere where it makes sense
  - Multi-value supported
- Reworked measurement selection, using a regular expression is now a toggle
- Fetch tag keys/values from the historian
- Support periodic values in the event query
- Optionally query asset properties in the event query
- Improved error handling
