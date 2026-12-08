# AGENTS.md — Factry Historian Datasource

This file provides guidance for AI assistants working on the **Factry Historian Datasource** — a Grafana datasource plugin for Factry Historian (an industrial time-series data platform).

---

## Keeping This File Updated

When making changes that affect how future agents should operate in this repo, update this file as part of that task. This includes:

- New tools, scripts, or commands being added or changed
- Changes to project structure or conventions
- Updated workflows or deployment procedures
- New environment variables or configuration requirements

Treat `AGENTS.md` as living documentation — leave it better than you found it.

---

## Project Overview

This is a **hybrid Go/TypeScript Grafana datasource plugin** that connects Grafana to Factry Historian. It supports:

- Querying time-series data by asset tree or measurement
- Querying industrial events (batches, CIP cycles, etc.)
- Raw database queries
- Dashboard variable support (assets, measurements, events, databases, properties)
- Annotations using event data
- Alerting

**Grafana requirement:** >=11.6.0
**Plugin ID:** `factry-historian-datasource`
**Plugin executable:** `gpx_factry-historian-datasource`

---

## Repository Structure

```
factry-historian-datasource/
├── src/                        # Frontend (TypeScript/React)
│   ├── plugin.json             # Grafana plugin metadata (uses %VERSION%, %TODAY% templates)
│   ├── module.ts               # Plugin entry point — exports DataSourcePlugin
│   ├── datasource.ts           # DataSource class (extends DataSourceWithBackend)
│   ├── types.ts                # All TypeScript interfaces and enums
│   ├── QueryEditor.tsx         # Top-level query editor (tabs into sub-editors)
│   ├── ConfigEditor.tsx        # Datasource configuration UI
│   ├── variable_support.ts     # VariableSupport class for dashboard variables
│   ├── AnnotationsQueryEditor/ # Annotations feature
│   ├── CustomVariableEditor/   # Per-variable-type editors (Asset, Measurement, Event, etc.)
│   ├── QueryEditor/            # Query sub-editors: Assets.tsx, Measurements.tsx, Events.tsx, etc.
│   ├── components/             # Reusable UI components (Autocomplete, Cascader, MultiComboBox, etc.)
│   └── util/                   # Frontend utilities (util.ts, eventFilter.ts, migration.ts, semver.ts)
├── pkg/                        # Backend (Go)
│   ├── main.go                 # Plugin entry point
│   ├── datasource/             # Core plugin logic
│   ├── api/                    # Historian REST API client
│   ├── schemas/                # Go data structures for API responses
│   ├── util/                   # Go utilities (semver, periodic properties)
│   └── proto/                  # Protocol buffers (Arrow format)
├── .config/                    # Build tooling configuration 
├── .github/                    # CID workflows and GitHub Actions
├── provisioning/               # Grafana provisioning configs for local dev
├── dist/                       # Build output (gitignored, created by build commands)
├── Makefile                    # Primary developer interface for all tasks
├── Magefile.go                 # Mage build config for Go backend
├── docker-compose.yaml         # Local dev: Grafana on :3001, Delve debugger on :2345
├── package.json                # Frontend deps (pnpm, Node >=20)
├── go.mod                      # Go module
├── SCHEMA.md                   # Documents query JSON structures and response formats
└── .bra.toml                   # BRA file watcher config for Go hot-reload in dev
```

---

## Architecture

### Query Types (TabIndex enum)

The plugin supports five query modes, selected via tabs in the Query Editor:

| Tab | TypeScript type | Description |
|-----|----------------|-------------|
| `TabIndex.Assets` (0) | `AssetMeasurementQuery` | Query by asset path and asset properties |
| `TabIndex.Measurements` (1) | `MeasurementQuery` | Query by database and measurement name (supports regex) |
| `TabIndex.Events` (2) | `EventQuery` | Query event data with property filtering |
| `TabIndex.RawQuery` (3) | `RawQuery` | Raw query string against a specific database |
| `TabIndex.LookupTables` (4) | `LookupTableQuery` | Rows of a lookup table as a table frame, gated on historian v8.3.0 |

`TabIndex` is persisted in saved dashboards as `tabIndex`, and the tab array in `QueryEditor.tsx` is indexed by it. New members are appended, never inserted, and a tab hidden by a version gate stays in the array with `available: false` so the positions do not shift.

### Variable Query Types (VariableQueryType enum)

- `MeasurementQuery` — list measurements
- `AssetQuery` — list assets
- `EventTypeQuery` — list event types
- `DatabaseQuery` — list databases
- `EventTypePropertyQuery` — list event type properties
- `AssetPropertyQuery` — list asset properties
- `PropertyValuesQuery` — list property values for filtering
- `LookupTableValuesQuery` — list the values of a lookup table column, with an optional separate display column

---

## Development Setup

### Prerequisites

- **Go**: the version in the `go` line of `go.mod`
- **Mage**: Go build tool (`go install github.com/magefile/mage@latest`)
- **Node.js**: the version in `.nvmrc`
- **pnpm**: run `corepack enable`, then the `packageManager` field in `package.json` pins the version
- **Docker**: for running a local Grafana instance

### Local Development

**Debug mode (hot-reload for both frontend and backend):**

```bash
make clean && make run_debug
```

- Grafana available at http://localhost:3001
- Delve Go debugger available at :2345
- Frontend changes hot-reload via webpack watch
- Backend changes hot-reload via BRA watcher → Mage rebuild

**Production mode:**

```bash
make clean && make build_all && make run_server
```

---

## Build Commands

All primary tasks go through `make`. Run `make help` to see all targets.

| Command | Description |
|---------|-------------|
| `make build_all` | Build frontend (webpack) + backend (mage buildAll) |
| `make build_web` | Frontend only: `pnpm install && pnpm run build` |
| `make build_web_dev` | Frontend dev build (no minification) |
| `make run_server` | Run production Grafana via docker-compose |
| `make run_debug` | Run dev Grafana with hot-reload (builds dev frontend first) |
| `make clean` | Remove dist/, stop containers, remove images/volumes |
| `make validate` | Run `@grafana/plugin-validator` against built zip |
| `make package` | Build zip + sign plugin (requires GRAFANA_API_KEY) |
| `make gen_proto` | Regenerate `pkg/proto/arrow.pb.go` from `arrow.proto` |
| `make version` | Print current version (e.g. `v3.0.0`) |
| `make version_<part>_bump set_frontend_version` | Bump the major, minor or patch version in `Makefile` and `package.json`. No commit, no tag |

### Frontend-only scripts (via pnpm)

```bash
pnpm run build        # Production webpack build → dist/
pnpm run dev          # Webpack watch mode
pnpm run test         # Jest (watch mode)
pnpm run test:ci      # Jest (CI mode, 4 workers)
pnpm run typecheck    # TypeScript type checking (no emit)
pnpm run lint         # ESLint with cache
pnpm run lint:fix     # ESLint with auto-fix
pnpm run e2e          # Playwright end-to-end tests
```

### Backend-only commands (via mage)

```bash
mage buildAll         # Build for all platforms (linux/amd64, linux/arm64, etc.)
mage build:debug      # Debug build
mage coverage         # Run Go tests with coverage
mage clean            # Clean Go build artifacts
```

---

## Testing

### Frontend Tests

- **Framework:** Jest with jsdom environment
- **Transpiler:** @swc/jest
- **Test location:** `src/**/__tests__/` or files matching `*.{spec,test,jest}.{ts,tsx}`
- **Time zone:** Tests run with `TZ=UTC` (set in `jest-setup.js`)

```bash
pnpm run test:ci     # Run all tests (CI mode)
pnpm run test        # Watch mode for development
```

### Backend Tests

- **Framework:** Go's `testing` package + `stretchr/testify`
- **Command:** `mage coverage`
- **Test files:** `pkg/**/*_test.go`

```bash
mage coverage        # Run tests with coverage report
go test ./...        # Run tests without coverage
```

### E2E Tests

Playwright specs live in `tests/*.spec.ts` and run against Grafana plus a Go mock of the Historian API (`tests/mockhistorian`), started with `pnpm server:e2e`. CI runs them once per Grafana version, in the `playwright-tests` job. `tests/README.md` has the local steps and the fixture dataset.

The mock Historian (`tests/mockhistorian`) reports v8.3.0. Set `MOCK_HISTORIAN_VERSION` (for example `8.2.0`) in the shell that starts the mock and runs `pnpm run e2e` to cover the plugin's paths for an older Historian. See `tests/README.md`.

---

## Git Commit Conventions

This project uses **Conventional Commits** for all commit messages.

### Format

```
<type>(<scope>): <description>

[optional body]

[optional footer(s)]
```

### Types

| Type | When to use |
|------|-------------|
| `feat` | A new feature |
| `fix` | A bug fix |
| `docs` | Documentation changes only |
| `style` | Formatting, missing semicolons, etc. (no logic change) |
| `refactor` | Code change that neither fixes a bug nor adds a feature |
| `test` | Adding or updating tests |
| `chore` | Build process, dependency updates, tooling changes |
| `perf` | Performance improvements |
| `ci` | CI/CD configuration changes |
| `revert` | Reverts a previous commit |

### Scopes (optional but encouraged)

Use scopes to indicate the area of the codebase affected:

- `frontend` — TypeScript/React changes in `src/`
- `backend` — Go changes in `pkg/`
- `api` — Historian API client (`pkg/api/`)
- `query` — Query handling logic
- `events` — Event query handling
- `config` — Configuration/settings
- `deps` — Dependency updates
- `ci` — CI/CD workflows

### Examples

```
feat(frontend): add multi-select support to asset picker
fix(backend): handle empty measurement list in query handler
docs: update SCHEMA.md with new event query fields
chore(deps): bump grafana/grafana-plugin-sdk-go to v0.250.0
refactor(api): extract pagination logic into helper function
test(backend): add unit tests for event property filtering
ci: add Go security scan step to CI workflow
```

### Breaking Changes

For breaking changes, add `!` after the type/scope and include a `BREAKING CHANGE:` footer:

```
feat(backend)!: remove deprecated OldEventTypePropertiesValuesFilter

BREAKING CHANGE: OldEventTypePropertiesValuesFilter has been removed.
Use EventTypePropertiesValuesFilter instead.
```

---

## Code Conventions

### TypeScript / React

- **No semicolons** — Prettier is configured with `semi: false`
- **JSX transform:** Modern React 18 (no `import React` needed in JSX files)
- **Linting:** `@grafana/eslint-config` base; `react/react-in-jsx-scope` is disabled
- **Naming:** PascalCase for components and interfaces; camelCase for functions/variables
- **Types:** All shared types live in `src/types.ts`; keep it as the single source of truth
- **Interfaces use PascalCase fields** (e.g., `Measurement.UUID`, `Asset.Name`) to match the Go API response casing

### Go

- **Module:** `github.com/factrylabs/factry-historian-datasource.git`
- **Linting:** golangci-lint, with the config in `.golangci.yml` and the version pinned in `.github/workflows/ci.yml`
- **Error handling:** Use `github.com/pkg/errors` for wrapping errors with context
- **Testing:** Use `github.com/stretchr/testify` assertions
- **Generated files:** `pkg/proto/arrow.pb.go` is generated — never edit manually; regenerate with `make gen_proto`

### Plugin Metadata Templates

`src/plugin.json` uses template strings replaced during webpack build:
- `%VERSION%` → version from `package.json`
- `%TODAY%` → build date
- `%PLUGIN_ID%` → `factry-historian-datasource`

### Version Management

The canonical version is defined in `Makefile` (`major`, `minor`, `patch` variables). The `package.json` version is kept in sync via `make set_frontend_version`. Update versions with `make version_<part>_bump set_frontend_version`, not by hand. Tags go on the merged commit: see [Release Process](#release-process).

---

## Caching

There are two independent caches. They serve different call paths, so both are needed.

### Backend resolution cache (`pkg/api/cache.go`)

`resolutionCache[T]` fronts every resource endpoint: assets, asset properties, timeseries databases, measurements (list and by UUID), collectors, event types, event type properties, event configurations, lookup tables and the historian info. The info cache has a fixed 5-minute TTL (`infoCacheTTL`) instead of the resolution TTL: the info changes on a historian upgrade, and `"0"` must not turn every query into an info request. Live data stays uncached: tag keys and values, event property values, lookup table rows, and the measurement and event queries themselves. Lookup table rows are the query payload and the historian already answers them from its own snapshot of the table; only the table list is cached here, because the query path needs its column definitions to build the frame. The cache is what keeps a dashboard refresh from re-resolving resources, and it is the only cache on the query path: `QueryData` never goes through the frontend, so alerting and recording rules depend on this one.

- TTL comes from the `resolutionCacheTTL` datasource setting (string of seconds, default `60`, `0` disables). It is provisioning-only, like `timeout` and `queryTimeout`.
- Concurrent misses on one key share a request through `golang.org/x/sync/singleflight`. The shared fetch runs on `context.WithoutCancel`, so a cancelled panel query cannot fail the callers waiting on it; the HTTP client timeout still bounds it. A waiter whose own context is cancelled returns immediately with that error while the fetch keeps running.
- A cache belongs to one `api.API`, which is built per datasource instance, so its contents are already scoped to that instance's token and organization. Never make one package-level.
- Cache keys are encoded query strings, so any code building an indexed parameter from a map must use `util.AddSortedIndexedUUIDs` (or `util.AddSortedIndexedParams` for strings); `url.Values.Encode` sorts by key name only, never by value.
- Callers opt in through the `*Cached` variants (`GetAssetsCached`, `GetMeasurementsCached`, ...). The plain methods stay uncached; `CheckHealth` uses one on purpose.
- Errors are not cached. Entries are bounded at `resolutionCacheMaxEntries` and evicted on write, so there is no janitor goroutine to dispose.

### Frontend metadata cache (`src/datasource.ts`)

A 5-second TTL in-memory cache for `getResource` metadata requests, which saves a Grafana proxy hop during rapid query-editor interaction. It never sees the query path.

- `metadataCache: Map<string, {data, timestamp, timeoutId}>` — stores responses
- `cacheTTL = 5000` — cache lifetime in milliseconds
- `pendingRequests: Map<string, Promise<unknown>>` — in-flight request deduplication

---

## CI/CD Pipeline

### CI (`.github/workflows/ci.yml`)

Runs on push to `main` and `release/v*`, on PRs into them, weekly on `main` (Monday 06:17 UTC), and as a called workflow from `release.yml`:

1. **Frontend checks:** typecheck → lint → test:ci → build
2. **Go lint:** golangci-lint
3. **Go security:** gosec
4. **Go tests:** `mage coverage`
5. **Go build:** `mage buildAll`
6. **Plugin validation:** `@grafana/plugin-validator`
7. **Sign plugin** (if `GRAFANA_ACCESS_POLICY_TOKEN` is set)
8. Package and archive
9. **E2E:** Playwright against the mock Historian, once per Grafana version. `grafana/plugin-actions/e2e-version` resolves the version list at run time. The nightly entry never blocks, the weekly run included, so a failed Monday run means a released Grafana version broke. The backend is rebuilt with `-cover` to measure e2e coverage.

`is-compatible.yml` runs `@grafana/levitate is-compatible` against the latest `@grafana/*` packages, on PRs and on the same weekly schedule.

A failed scheduled run is mailed only to whoever last edited that workflow's `cron:` line, so edit the line to move the alerts to someone else. GitHub disables scheduled workflows in a public repository after 60 days without repository activity.

`ci.yml` asks for `contents: read` at the top level. As a called workflow it can only request what the calling job grants, so keep any new permission in step with the `ci` job in `release.yml`.

### Release (`.github/workflows/release.yml`)

Triggered by tags matching `v*`:

1. `check-branch`: a `vX.Y.Z` tag must be on `release/vX.Y`, or nothing is built or uploaded. The job runs from the tagged commit, so it catches mistakes; a tag on a commit without it is not checked. A tag with a suffix (`v4.1.1-rc.1`) skips the check: it builds, signs and uploads from any branch. The tag must equal `v` plus the `package.json` version, so it uploads that suffixed version.
2. Run the full CI suite on the tagged commit (`ci` job, calls `ci.yml`). Nothing below starts until it and `check-branch` pass.
3. Build + sign + package plugin
4. Upload to Factry Portal (uses `FACTRY_PORTAL_PRODUCT_UPDATES_JWT_TOKEN` and `FACTRY_PORTAL_PRODUCT_UPDATES_URL` secrets)
5. Create GitHub draft release
6. Sync the changelog to Archbee (`archbee-sync` job), once both the release and the CI suite passed

### Archbee changelog sync

The `archbee-sync` job publishes the released version to the docs site. It extracts the `## <tag>` section from `CHANGELOG.md` and inserts it above the newest version heading in `docs/factry_historian_datasource_for_grafana.md` on the `spaces/changelog` branch of `factrylabs/archbee`, then opens a PR. Everything already on that page (title, compatibility matrix, previous entries) is left untouched.

- `CHANGELOG.md` is the source of truth and must stay in the same shape as the published page: a `## vX.Y.Z` heading, a `released: DD/MM/YYYY` line, then `###` subsections. The job fills in `released:` with the run date if the section does not have one.
- The job appends a `### Compatibility` subsection with the minimum Grafana version from `src/plugin.json` and the released Grafana versions the release run's e2e jobs passed on. `scripts/tested-grafana-versions.sh <run-id>` reads those from the run, and fails when an e2e job on a released Grafana version did not pass. A `### Compatibility` subsection written in `CHANGELOG.md` is kept instead.
- Archbee-specific markup (for example `:::hint{type="warning"}` blocks) belongs in the `CHANGELOG.md` section so it is carried over. It renders as literal text on GitHub.
- Requires the `ARCHBEE_GITHUB_TOKEN` secret, with contents and pull request write access on `factrylabs/archbee`.
- The job is idempotent: if the page already has a `## <tag>` heading it does nothing.

### Branches

The datasource uses the release-branch model of historian-server.

- `main` holds the next minor. PRs for unreleased work target `main`.
- `release/vX.Y` holds one minor: its patches and its tags. It is cut from `main` when the minor is feature-ready. Then `main` is bumped to the next minor.
- Release tags go only on `release/vX.Y`.
- The release line is where the Grafana catalog review happens. Review fixes land on `release/vX.Y` and the tag moves onto them, while `main` keeps taking new work.
- Only the line whose version is newest on grafana.com can ship patches. The plugin validator in the release workflow fails a version that is not above the latest one on grafana.com.
- A fix for a released bug targets that line's `release/vX.Y`, on a `fix/<ADO id>-<desc>` branch. Then it is merged forward to `main`.
- Dependency and CVE fixes follow the same rule. Dependabot security PRs only target `main`, so start the fix on the release line yourself. The plugin validator fails a release on any high or critical vulnerability in `pnpm-lock.yaml`.
- CodeQL (default setup) does not run on PRs into `release/v*`, only on PRs into `main`. A fix on the release line is scanned in its merge-forward PR.
- Never force-push or rebase `main` or `release/*`. Never merge `main` into a release branch, or a newer line into an older one.

Merge forward on a `merge/` branch cut from the target:

```bash
git fetch origin
git switch -c merge/v4.1-into-main origin/main
git merge --no-ff origin/release/v4.1
git push -u origin merge/v4.1-into-main   # PR into main
```

- Merge these PRs with **Create a merge commit**. "Rebase and merge" gives the commits new SHAs and drops the merge commit. All other PRs use "Rebase and merge".
- `Makefile`, `package.json` and `CHANGELOG.md` conflict on most merges forward. Keep `main`'s version numbers. `CHANGELOG.md` lists the newest version first, and the draft release takes its first `## ` section, so put the release's entry below any newer `## vX.Y.Z` section on `main`.

### Release Process

A release is one PR with one commit `chore: release vX.Y.Z` into `release/vX.Y`, then a tag on that commit after it merges.

```bash
git fetch --tags origin
git switch -c chore/<ADO id>-release-vX.Y.Z origin/release/vX.Y
make version_patch_bump set_frontend_version   # a minor is already bumped on main
# Add the "## vX.Y.Z" section with "released: DD/MM/YYYY" to CHANGELOG.md
git commit -am "chore: release vX.Y.Z"           # PR into release/vX.Y
```

CI reports an unbumped version only as a warning, so check by hand that `Makefile` and `package.json` say vX.Y.Z. A missed bump fails the release workflow before the upload; fix it in a PR and move the tag.

Wait for the CI run on `release/vX.Y` to pass before you tag. The release workflow runs the full suite again on the tagged commit, so this avoids two runs on a commit that is about to fail.

"Rebase and merge" gives the release commit a new SHA, so tag the merged commit, never a local one:

```bash
git fetch origin
git log -1 origin/release/vX.Y                   # must be the release commit
git tag -a vX.Y.Z origin/release/vX.Y -m vX.Y.Z
git push origin vX.Y.Z
```

Then merge `release/vX.Y` forward into `main`.

A new minor: `git push origin origin/main:refs/heads/release/vX.Y`, release it as above without the bump, then bump `main` with `make version_minor_bump set_frontend_version` in a PR.

---

## Docker Development Environment

`docker-compose.yaml` runs a Grafana OSS container with:

- **Port 3001** → Grafana web UI
- **Port 2345** → Delve remote debugger
- **Volumes:**
  - `./dist/` → Grafana plugin directory
  - `./provisioning/` → Grafana provisioning
- **Environment:** unsigned plugins allowed, development logging, SQL expressions feature flag

### Provisioning and the demo Historian

`provisioning/` points Grafana at the public demo Historian (`grafana.demo.factry.dev:8000`) with a read-only token. Plugin reviewers test against it, so keep it working.

- `datasources/datasources.yml`: "Factry Historian", plus "Factry Historian (display names)" with a display name template for the Feature tour dashboard. Grafana expands `$VAR` and `${VAR}` in provisioning files, so a literal `$` is written `$$`.
- `dashboards/examples/`: the example dashboards (folder "Examples"). They name demo objects by UUID (assets, measurements, event types, lookup tables), so a rebuilt demo means updating them.
- `alerting/rules.yaml`: an example alert rule. It refers to the datasource by the uid Grafana derives from its name (`P7D5EEA62BBEAE2D7`). Do not add a `uid` to that datasource: Grafana then stops at startup on any install that already has it.
- Asset paths on the demo, as everywhere in Historian, separate levels with two backslashes (`MyFactory\\ProductionLine1`).

The dev Docker image (`.config/Dockerfile`) includes:
- Go for in-container compilation (`GO_VERSION` in the Dockerfile)
- Delve debugger
- Mage build tool
- BRA file watcher (`.bra.toml`) for Go hot-reload
- Supervisord to manage Grafana + BRA processes
- Livereload for frontend

---

## Protocol Buffers

The backend uses Apache Arrow format (via protobuf) for efficient data frame serialization between the Historian API and Grafana.

- **Definition:** `pkg/proto/arrow.proto`
- **Generated:** `pkg/proto/arrow.pb.go` (do not edit)
- **Regenerate:** `make gen_proto` (requires `protoc` with Go plugins installed)

---

## Common Pitfalls

- **pnpm only:** `packageManager` in `package.json` pins the version. Do not use npm or yarn.
- **Dependency overrides live in `pnpm-workspace.yaml`,** not in a `pnpm` field in `package.json`: pnpm 11 stopped reading that field. The same file's `allowBuilds` lists the dependencies permitted to run install scripts, which pnpm 11 blocks by default.
- **Node:** use the version in `.nvmrc`.
- **dist/ is gitignored:** Always build before running `make run_server`. The `run_debug` target builds automatically.
- **plugin.json templates:** If you need the actual version string in plugin.json, look at `dist/plugin.json` (after build), not `src/plugin.json`.
- **Go field casing:** API response structs use PascalCase (e.g., `Measurement.UUID`). TypeScript interfaces mirror this convention intentionally.
- **`OldEventTypePropertiesValuesFilter`** is `@deprecated` — use `EventTypePropertiesValuesFilter` instead.
- **proto file changes:** After modifying `arrow.proto`, always run `make gen_proto` to regenerate `arrow.pb.go`.

---

## Documentation

- `README.md` — User-facing setup and feature overview
- `SCHEMA.md` — Detailed JSON schema for all query types and response data frame formats
- `src/util/README.md` — Notes on frontend utility functions
