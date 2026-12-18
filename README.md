# Atlas

Atlas is a local-first desktop workspace for Markdown notes, technical documentation, and personal knowledge bases. It opens an existing folder of files directly and brings together editing, search, diagrams, document relationships, Git version control, and an AI assistant in a single Windows application.

Your Markdown files remain in their original folders and can be edited with other tools. Atlas maintains its own local index, workspace settings, and recovery drafts.

## Features

- **Markdown workspace** — browse folders, create notes, work across tabs, and switch between reading, source editing, split view, and live preview. Edit tables directly in live preview and use syntax highlighting for code blocks.
- **Knowledge navigation** — follow Markdown and wiki links, inspect backlinks, view document outlines and YAML properties, explore the directed link graph, and browse tags.
- **Local search** — SQLite FTS5 full-text and filename search with filters, matching excerpts, navigation to source lines, and incremental index updates.
- **Diagrams and images** — render Mermaid, PlantUML, SVG, and common raster image formats locally. View inline diagrams and standalone diagram files, reveal their source for editing, and reuse cached previews when scrolling.
- **Git integration** — inspect repository status, review diffs, create selective commits, browse history, recover earlier versions, configure automatic commits on save, and explicitly synchronize with a remote.
- **AI assistant** — ask questions about selected text, a document, a folder, or the entire knowledge base. Use a local model through `llama-server` or OpenRouter with explicit approval. Stream answers with source citations, manage session chats, and copy Markdown tables and diagrams into notes.
- **Recovery and diagnostics** — recover unsaved drafts, compare external file changes, rebuild the search index, and inspect local diagnostic reports.

## Getting started

Atlas targets Windows 11 x64 and requires Microsoft Edge WebView2 Runtime. Its current application interface is in Russian.

To use a packaged release, run `Atlas-amd64-installer.exe`. For a local development build, follow the build instructions below and run `build/bin/Atlas.exe`.

1. Open Atlas and choose a folder containing Markdown files.
2. Select a note in the file tree and choose the desired editing or reading mode.
3. Use search, document links, the graph, or tags to explore the knowledge base.
4. Optionally connect Git or configure an AI model for the active workspace.

The repository includes a [sample knowledge base](tests/fixtures/training) for exploring the application. Copy the sample folder before editing it.

### Keyboard shortcuts

| Shortcut | Action |
| --- | --- |
| `Ctrl+K` | Full-text search |
| `Ctrl+P` | Search by filename |
| `Ctrl+Shift+F` | Search with filters |
| `Ctrl+N` | Create a note |
| `F2` | Rename the selected tree item |
| `Delete` | Delete the selected tree item |
| `Ctrl+E` | Toggle reading and source editing |
| `Ctrl+S` | Save the active document |
| `Ctrl+W` | Close the active tab |
| `Ctrl+Shift+G` | Open Git |
| `Ctrl+Shift+A` | Toggle the assistant |

## Build from source

### Requirements

| Tool | Version |
| --- | --- |
| Windows | 11 x64 |
| Go | 1.26.6 |
| Node.js | 24.15.0 |
| Wails | 2.15.0 |
| Microsoft Edge WebView2 Runtime | Installed on the target system |
| NSIS | 3.11 for building the Windows installer |

Git for Windows is required to use the Git integration. A separate model server is required for local AI generation. The PlantUML runtime, Java, and Graphviz are supplied by the renderer preparation script and included in the Windows installer.

### Build and run

Run the following commands in PowerShell from the repository root. Ensure the Go binary directory is on your `PATH` so the shell can locate Wails after installation.

```powershell
go install github.com/wailsapp/wails/v2/cmd/wails@v2.15.0
go mod verify
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\prepare-renderers.ps1
wails build
```

The renderer preparation script downloads and verifies the required archives, then prepares the offline renderer bundle in `build/bin/renderers`. Wails installs frontend dependencies, generates bindings, builds the frontend, and compiles the desktop application.

```powershell
.\build\bin\Atlas.exe
```

Keep the `renderers` directory alongside the executable to use the bundled PlantUML runtime.

### Development mode

With Wails installed and the renderer bundle prepared, build the embedded rendering worker before starting the development session.

```powershell
npm.cmd --prefix frontend ci
npm.cmd --prefix frontend run build
wails dev
```

### Windows installer

With NSIS 3.11 on your `PATH`, run the release build script from the repository root.

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File .\scripts\build-windows.ps1
```

For a portable NSIS installation, pass `-NsisDirectory` with the directory containing `makensis.exe`. The script produces `Atlas-amd64-installer.exe`, `SHA256SUMS.txt`, third-party notices, and corresponding renderer source archives in `build/bin/`.

See the [Windows release guide](docs/windows-release.md) for installation, packaging, and native verification details.

## Testing

The project includes Go tests, Vitest unit tests, Playwright browser tests, and native Windows smoke tests. CI runs on Windows.

After preparing the renderer bundle and installing the frontend dependencies, run the Go checks from the repository root. The environment variables enable tests that require the bundled rendering tools.

```powershell
$env:ATLAS_TEST_RENDERERS = (Resolve-Path .\build\bin\renderers).Path
$env:ATLAS_TEST_JAVA = (Resolve-Path .\build\bin\renderers\java\bin\java.exe).Path
$env:ATLAS_TEST_PLANTUML = (Resolve-Path .\build\bin\renderers\plantuml.jar).Path
go vet ./...
go test ./...
```

Run the frontend checks and browser tests with the following commands.

```powershell
npm.cmd --prefix frontend run typecheck
npm.cmd --prefix frontend run lint
npm.cmd --prefix frontend run test:unit
npm.cmd --prefix frontend run build
Push-Location frontend
npx.cmd playwright install chromium
Pop-Location
npm.cmd --prefix frontend run test:e2e
```

The [Windows CI workflow](.github/workflows/check.yml) contains the full verification sequence, including Wails binding generation. The [native smoke test](tests/e2e/native-smoke.ps1) exercises the built application in an interactive Windows session.

## Architecture

Atlas uses a Go backend with Wails v2 and a Vue 3 frontend running inside WebView2. CodeMirror 6 provides the editor, Pinia manages shared frontend state, and SQLite FTS5 powers local search. Generated Wails bindings connect the UI to typed Go methods. Git and renderer tools run as separate processes when needed.

| Directory | Responsibility |
| --- | --- |
| `internal/app/` | Wails application facade and session-scoped operations |
| `internal/vault/`, `internal/session/` | File access, drafts, workspace profiles, and session lifecycle |
| `internal/document/` | Markdown parsing, document properties, and links |
| `internal/index/`, `internal/search/` | SQLite indexing, full-text queries, and search results |
| `internal/render/`, `frontend/render/` | Local rendering engines, resource validation, and preview caching |
| `internal/gitversion/` | Git integration and repository operations |
| `internal/assistant/` | Model providers, context retrieval, request review, and citations |
| `internal/platform/` | Windows filesystem and credential integration |
| `frontend/src/` | Vue components, editors, state stores, and the typed bridge |
| `frontend/wailsjs/` | Generated Wails bindings |
| `scripts/`, `build/` | Renderer preparation and Windows packaging |
| `frontend/tests/`, `tests/` | Automated tests and sample files |

## Local data and AI

Atlas keeps application data under `%LOCALAPPDATA%\Atlas`, including workspace profiles, local indexes, settings, and recovery drafts. Model API keys are stored in Windows Credential Manager.

Reading, editing, search, and bundled diagram rendering work offline. The AI assistant supports local generation through a separately installed `llama-server` and optional external requests through OpenRouter. External model requests require explicit approval of the request and its selected sources, subject to the workspace's allowed folders and exclusions.

## Documentation

The extended project documentation is currently in Russian.

- [File and folder operations in the tree](docs/file-operations.md)
- [Windows installation and release engineering](docs/windows-release.md)
- [Diagram rendering and external renderer configuration](docs/renderers.md)
- [Local AI assistant and OpenRouter setup](docs/local-assistant.md)
- [Release verification report](docs/release-report.md)
- [Implementation progress](PROGRESS.md)
