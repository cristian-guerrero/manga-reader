# Manga Visor Agent Guide

## Stack
Wails v2 (Go 1.25 backend, React 18 + TypeScript + Vite frontend). State: Zustand. Styling: Tailwind CSS. i18n: react-i18next (EN/ES).

## Developer Commands
- **Setup**: `cd frontend && npm install`
- **Dev (full)**: `wails dev` — Go backend + Vite hot-reload
- **Dev (frontend only)**: `cd frontend && npm run dev`
- **Build**: `wails build -platform windows/amd64` (Linux: uses `build-appimage.sh`)
- **Lint**: `cd frontend && npm run lint`
- **Typecheck**: `cd frontend && npm run type-check`
- **Go tests**: `go test ./...`
- **Frontend tests**: `cd frontend && npm run test` (Vitest)
- **Frontend tests (watch)**: `cd frontend && npm run test:watch`
- **Frontend coverage**: `cd frontend && npm run test:coverage`

## Optimization Patterns
- **Granular Zustand selectors**: Always use `useStore((s) => s.specificField)` instead of `useStore()` to prevent cascading re-renders. For object values, use `useShallow` from `zustand/react/shallow`.
- **Immer middleware**: `tabStore` uses `zustand/middleware/immer` for mutation-friendly updates that avoid full array `.map()` on every tab update. When adding immer to a store, use `create<T>()(immer((set, get) => ({ ... })))`.
- **Ref-stable callbacks**: Keyboard nav and scroll handlers use `useRef` + `useCallback(() => ..., [])` pattern to keep hotkey registrations stable regardless of changing dependencies like `images.length`.
- **Debounced DOM mutation watchers**: `MutationObserver` callbacks are debounced (150ms) to avoid re-attaching scroll listeners on every image load.
- **React.memo on sortable items**: Sortable grid items (`SortableEntryTile`, `PinnedSortableTile`) are wrapped in `React.memo` to prevent unnecessary re-renders from `@dnd-kit` parent re-evaluations.

## Architecture
- **Entrypoints**: `main.go` → `app.go` (Wails app struct with bound methods)
- **Go backend**: `internal/` with `services/` (DI container), `database/` (SQLite repositories), `persistence/` (shared model types only), `utils/` (shared utility functions, e.g. natural sort), `modules/` (colorizer, downloader, explorer, library, librarymanager, series, history), `fileloader/` (image server, network server, asset extraction, API bridge), `thumbnails/`, `archiver/`, `avifbin/` (native AVIF DLL management), `webpbin/` (native WebP DLL management), `updater/` (auto-update via GitHub releases), `version/` (build-time version injection via ldflags)
- **Frontend**: Vite config at `frontend/vite.config.ts` with path aliases (`@app`, `@features`, `@shared`, `@services`, `@stores`, `@hooks`, `@components`, `@types`, `@utils`, `@constants`, `@themes`, `@i18n`, `@contexts`)
- **API bridge**: Go methods in `app.go` exposed to frontend via Wails binding; frontend calls via `services/api/*`
- **Colorizer**: Python/Flask server for image processing; managed by `internal/modules/colorizer/`
- **Go is single source of truth**: No localStorage, no IndexedDB, no frontend defaults. All state lives in Go SQLite, exposed through Wails-bound methods. Frontend calls backend for **every** preference (sort, view mode, tabs, viewer state). Backend always returns defaults when nothing saved. Frontend Zustand stores are ephemeral UI state only — never pre-seed defaults, never persist to IndexedDB/localStorage. If a value needs to survive restart, add a backend repository method.

## Data Storage
`~/.manga-visor/` (Windows: `%USERPROFILE%\.manga-visor\`). Each library is a fully self-contained SQLite database. A JSON file (`libraries.json`) serves as the library registry.

```
~/.manga-visor/
├── libraries.json          ← Registry: list of libraries + active library ID
├── manga-visor.db          ← Default library
├── library__<name>.db      ← Additional libraries
├── update-log.txt          ← Update history (timestamp | version | channel)
├── web/                    ← Extracted frontend assets for network server (auto-generated)
├── cache/
│   └── thumbnails.db      ← bbolt thumbnail cache (single file, invisible)
├── downloads/
└── temp/
```

### Database (`internal/database/`)
- **Engine**: `modernc.org/sqlite` (pure Go, no CGo)
- **Each `.db`** has a `fullSchema` with all tables: `settings`, `ui_preferences`, `explorer_folders`, `library_entries`, `series_entries`, `series_chapters`, `history`, `download_jobs`, `tabs`, `image_orders`, `folder_orders`, `folder_view_modes`, `folder_grid_sizes`, `viewer_states`, `schema_version`
- **Migration**: Auto-migrates from legacy JSON files on first startup (only in default library)
- **Each entity** has a dedicated repository file (e.g., `settings_repo.go`, `history_repo.go`) with `sync.RWMutex` + in-memory cache + write-through to SQLite
- **All repos have `SetDB()`** — when switching libraries, the container calls `SetDB()` + `Load()` on every repository to point to the new library's database
- **Settings and UI prefs are per-library**, so each library can have its own theme, sidebar visibility, viewer mode, etc.
- **Library registry** (`internal/modules/librarymanager/`) manages `libraries.json` — no `libraries` SQLite table

### Library Manager (`internal/modules/librarymanager/`)
- Manages `libraries.json` with the list of registered libraries and the active library ID
- `EnsureDefault()` — creates default entry if JSON doesn't exist (uses legacy `manga-visor.db` if found)
- `Create(name, currentDB)` — creates a new `.db`, copies settings/ui_preferences from current DB
- `Delete(id)` — removes from JSON registry only (`.db` file preserved)
- `OpenLibrary(path)` — copies an external `.db` into the data directory and registers it
- `GetActiveID()` / `SetActiveID()` — get/set the active library ID in JSON

### Folder Order (Custom & Auto Explorer Sorting)
- Stored in `folder_orders` SQLite table via `internal/database/folder_orders_repo.go`
- Custom mode applied in `internal/modules/explorer/explorer.go` `ListDirectoryWithSort` via `applyNamedOrder()`.
- Auto mode: folders promoted to front on click via `PromoteToFront()`, falls back to newest-first date sort.
- Frontend: `useExplorerDragAndDrop` hook + `SortableEntryTile` + `DirectoryView` components using `@dnd-kit`.

### Folder Navigation Bar (Leaf Image Folders)
- When inside a folder with only images (no subdirectories), a bottom navigation bar appears showing prev/next sibling folders.
- Uses `GetFolderNavigationWithSort()` backend method to find siblings respecting current sort preferences.
- Component: `FolderNavigationBar.tsx` (grid layout `1fr auto 1fr` to keep position indicator centered).
- Integrated in `ExplorerPage.tsx` via `useEffect` that fetches `FolderNavigation` on path/sort change.

### Explorer Search (Recursive)
- **Backend**: `SearchRecursive()` in `internal/modules/explorer/explorer.go` walks the filesystem via `filepath.WalkDir`, filters by name case-insensitively, returns up to 200 results with thumbnails.
- **Frontend**: `useExplorerSearch` hook calls `ExplorerAPI.searchExplorer()` on query change (debounced via `SearchBar`). Results displayed in a grid with parent path shown; clicking a folder navigates into it, clicking a file opens the viewer.
- **Scope**: At root level, searches across all base folders. Inside a directory, searches from that directory recursively.

### UI Preferences
**Backend is the single source of truth.** No localStorage, no IndexedDB, no frontend defaults. Frontend calls backend for every preference and never pre-seeds defaults. Backend always returns defaults when nothing saved:
- `GetExplorerSortPreference(path)` → `{sortBy, sortOrder}` (default: `{name, asc}`)
- `GetSeriesSortBy/Order()` → defaults `name`/`asc`
- `GetOneShotSortBy/Order()` → defaults `name`/`asc`
- `GetSeriesDetailsSortPreference(path)` → defaults `{name, asc}`
- `GetHistoryViewMode()` → default `list`
- `GetExplorerRootViewMode()` → default `grid`
- `GetFolderViewMode(path)` → default `grid`
- `GetTabs()`, `SaveTabs()` — tabs persistence via backend (per-library)
- **Library switching** — frontend listens to `library_switched` event via Wails runtime and re-fetches settings + tabs from the new library's database

### History & Recently Viewed
- Two separate SQLite tables, both recorded when a **leaf image folder** (images directly, no subdirectories) is entered from the Explorer through `App.ExploreFolder()`:
  - `recently_visited` → virtual "Recently Viewed" folder (`explorer.RecordFolderVisit()`, returns whether the folder qualifies).
  - `history` → Home and History tabs (`history.TouchHistory()` → `HistoryRepository.Touch()`).
- `Touch` never alters reading progress: existing entries only refresh `lastRead`/`folderName`, missing entries are created with the folder's shallow image count and progress `0`. Actual progress is written by the viewer (`saveProgress()` in `useViewerHistory.ts`: on folder switch, lateral page change, beforeunload, go-to-start).
- Every `history` write emits the `history_updated` Wails event (`Module.emitHistoryUpdated()`, no-op when the Wails ctx is not set yet) and both frontend lists (`useHomeHistory`, `useHistoryData`) reload on it.
- Recording is gated by `EnableHistory` + "Anonymous Mode" (`Module.canRecord()`) and by the `EnableHistory` check in `App.ExploreFolder`.

## Conventions
- **Commits**: English only, conventional format (`type: description`), no Spanish characters (see `.cursorrules`)
- **Pre-commit tests**: Always run both backend and frontend tests before committing (`go test ./...` + `cd frontend && npm run test`). If tests fail, fix before committing.
- **Auto-update on commit**: When generating commit messages or making commits, the agent MUST:
  1. Run tests (`go test ./...` + `cd frontend && npm run test`) and confirm they pass.
  2. Review and update `README.md` if the changes affect features, supported sites, version, shortcuts, dependencies, data storage, build process, or prerequisites.
  3. Review and update `AGENTS.md` if the changes affect architecture, modules, commands, data storage, conventions, downloader sites, or build notes.
  4. Present the proposed commit and ask for confirmation before executing.
- **Output binary**: `manga-visor2` (not `manga-visor`) — configured in `wails.json`
- **Frontend style**: Functional React components, TypeScript strict mode
- **ContextMenu**: Reusable right-click menu at `components/ui/ContextMenu.tsx` using `ContextMenuItem` type from `@types`. Supports nested submenus via `children: ContextMenuItem[]` and visual `separator` items via `type: 'separator'`. Used in Explorer (folder actions), TabList (close tab), Sidebar (open in tab), and Viewer (play/pause, go to start, go back). Theming via CSS variables.
- **Auto chapter transition**: When in lateral mode, pressing next on last page or prev on first page automatically transitions to the next/previous chapter (series) or folder (explorer). Implemented via `onNextBoundary`/`onPrevBoundary` callbacks in `useKeyboardNav.ts` and `LateralViewer.tsx`, piped from `ViewerPage.tsx` through `ViewerContent.tsx`. Next chapter navigates to page 1 (`startIndex=0`), prev chapter navigates to last page (`endOfChapter=true` param handled by `useViewerFolderLoading.ts`).
- **Per-tab viewer mode**: Viewer mode (vertical/lateral) is per-tab. Toggling mode in one tab does not affect other tabs. The global default in Settings applies only to new tabs (first load). Implemented via per-tab `viewerState.mode` in `tabStore`, with `useViewerState` falling back to global `viewerMode` only when the tab has no mode set.

## Native Image Decoding (AVIF & WebP)
- Uses **forked versions** of `gen2brain/avif` and `gen2brain/webp` to accelerate AVIF/WebP decoding via native FFI (not WASM)
- Managed by `internal/avifbin/` and `internal/webpbin/` — pre-load native DLLs from `~/.manga-visor/avif-bin/` and `~/.manga-visor/webp-bin/` via `LoadLibraryExW` (Windows) / `LD_LIBRARY_PATH` (Linux)
- Native binaries built via CI workflows (`build-avif-binaries.yml`, `build-webp-binaries.yml`), auto-downloaded on first run
- WASM fallback when native library is not available

## Updater Module
- Auto-update via GitHub releases (`cristian-guerrero/manga-reader`). Single channel using build numbers (`bNNNN`).
- Each push to `main` creates a new release with tag `bNNNN` where NNNN is the commit count (like llama.cpp).
- Check on startup via GitHub API. Download in background. Applies on shutdown (via `os.Rename` + `WriteFile`) and also on next startup as fallback if shutdown apply was missed.
- Version file (`updates/manga-visor2-version`) persisted during download so `ApplyUpdate()` works from a fresh process. `PendingVersion()` getter returns the in-memory pending version.
- `ApplyUpdate()` validates that the pending version is newer than the current version before applying; stale files are cleaned up automatically. If no version file exists, the update is rejected and cleaned up.
- Toggle `auto_update` in Settings (default `true`). Version stored in SQLite.
- Version injected via `-ldflags=-X manga-visor/internal/version.Version=b<build_number>` in CI.
- UI: When `autoUpdate=true` (default), banner is silent during download and pending-apply phases — only "App updated successfully" shows after restart. When `autoUpdate=false`, banner shows download button + "ready to install" message. Settings section has auto-update toggle + status.

## Downloader Module
- 30 supported sites with per-algorithm concurrency config (parallel chapters + parallel images per chapter) stored in SQLite settings and editable via settings dialog in download page (gear icon)
- ManhwaWeb API base is `https://api.manhwaweb.com` (moved from the old Railway host, which now returns 404 "Application not found"). Endpoints: `/manhwa/see/<slug>` (series) and `/chapters/see/<slug>` (chapter). Chapter numbers may come as strings with versions (e.g. `46_01`) and series chapters may leave `link` empty, using `versions[].link` instead.
- Clipboard monitoring triggers auto-detection (`internal/modules/downloader/clipboard.go`)
- Sites detected by URL patterns, each with dedicated `internal/modules/downloader/*.go` file:
  - Hitomi.la · MangaDex.org · ManhwaWeb.com · ZonaTMO.com · MangaToon.mobi
  - nHentai.net · nHentai.xxx · nHentai.com · nHentai.website · nHentai.to
  - Hentaiera.com · HentaiRead.io · Hentai2Read.com · Hentaivox.com · Hentaifox.com
  - IMHentai.xxx · IMHentai.to · Manga18.club · Comics18.org · Hentaifc.com
  - ComicPorn.xxx · E-Hentai.org · SubManhwa.com · Hentaiforce.net · lHentai.com
  - 3Hentai.net · LectorHentai · MairimashitaIruma · FalcoScan.net · TMOHentai.app

## Network Server Module
- Serves the complete React app on the local network at `0.0.0.0:8080` so other LAN devices can access it via browser
- **Architecture**: Extracts embedded frontend assets to `~/.manga-visor/web/`, generates `shim.js` (mocks `window.runtime` + `window.go`), serves static files + `/api/call` reflection bridge
- **Files**: `internal/fileloader/networkserver.go` (HTTP server), `extractor.go` (asset extraction), `shim.go` (JS generation), `bridge.go` (reflection API handler)
- **Toggle**: `LocalNetworkServer` bool in Settings (default `false`). Server always starts OFF — user enables via Settings UI
- **Frontend**: `NetworkServerSection.tsx` in Settings with toggle + IP address display + copy button
- **Cache**: `index.html` and `shim.js` served with `no-cache`; Vite-hashed assets served with `immutable` headers
- **API Bridge**: `POST /api/call` with `{method, args}` → reflection on `*App` struct → returns `{result}` or `{error}`

## Build Notes
- **Linux**: Uses `build-appimage.sh` (not standard `wails build`) to produce AppImage with FUSE-free tooling
- **Windows**: Standard `wails build -platform windows/amd64`
- **macOS**: `wails build -platform darwin/universal` (CI builds universal binary). CI runs on `macos-15-intel` (x64), **not** `macos-latest`: the arm64 pool has chronic capacity shortages (jobs are cancelled after ~15 min with "The job was not acquired by Runner of type hosted even after multiple attempts"). The universal binary cross-compiles arm64 + amd64 from the Intel runner
- **CI**: GitHub Actions on push to `main`, version tags, PRs to `main`, and manual `workflow_dispatch` (re-run the whole pipeline from the Actions tab without a push); Linux requires `libgtk-3-dev libwebkit2gtk-4.1-dev libfuse2 libappstream-glib-dev`, uses Node.js 20 and Go 1.24
- **CI troubleshooting**: a run ending in `startup_failure` with 0 jobs never created any job (GitHub-side prep failure or a poisoned rerun) — no logs exist, reruns usually fail the same way; trigger a fresh run instead of re-running. `macos-latest`-based binary workflows (`build-avif-binaries.yml`, `build-webp-binaries.yml`, `build-onnx-runner.yml`) intentionally stay on arm64 because they emit `*-darwin-arm64` artifacts
- **Additional workflows** (manual trigger via `workflow_dispatch`):
  - `build-avif-binaries.yml` — builds native AVIF libraries (`libavif.dll`/`libavif.so`)
  - `build-webp-binaries.yml` — builds native WebP libraries (`libwebp.dll`/`libwebp.so`)
  - `build-onnx-runner.yml` — builds ONNX Runtime inference CLI for manga-translator
