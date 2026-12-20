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

## Notes

### Templates

Atlas ships five built-in Markdown templates: ADR, RFC, HLD, interview, and postmortem. They work locally without an assistant, scripts, or network access. To create a note from a template, choose **Создать по шаблону**, pick a sample, enter the note name and an existing folder relative to the vault root, review the requested fields, and confirm. The source note and the active selection snapshot are never modified by the new document.

Your own templates are ordinary `.md` files in the `Templates/` folder at the vault root. **Сохранить копию** writes the selected sample into `Templates/` under a free name without overwriting existing files; the copied file can be edited and appears in the template list with its path. A template from `Templates/` is verified against the file revision when you confirm creation, and the latest saved version is used.

Template variables are replaced in one pass; time and name placeholders are taken from the local date and the new file, while inserted text is never expanded again:

| Variable | Meaning |
| --- | --- |
| `{{date}}` | Local date in `YYYY-MM-DD` format |
| `{{name}}` | New file name without the `.md` extension |
| `{{folder}}` | Parent folder relative to the vault root, empty for the root |
| `{{selection}}` | Selection from the active Markdown buffer at the moment the command is invoked |
| `{{yaml.KEY}}` | Simple top-level front matter property `KEY` from the active note buffer |

In YAML front matter a variable is allowed only as the complete string value in double quotes. The inserted value is encoded as a YAML string and the final header is validated; other YAML positions, unknown variables, and unclosed tokens are rejected with a line and column. Simple strings, dates, numbers, booleans, and flat lists are read from the active note; missing, complex, empty, or unreadable values can be entered manually in the form, and leaving a field empty is allowed. Only requested fields are passed, and manual edits affect only the new document.

```markdown
---
owner: "{{yaml.owner}}"
created: "{{date}}"
---
# {{name}}

Папка проекта — {{folder}}

## Контекст

{{selection}}
```

Template source and result are limited to 5 MiB, and a YAML header is limited to 64 KiB.

### Daily notes

Each profile stores its own relative daily path mask, initially `Daily/YYYY/MM/YYYY-MM-DD.md`. **Открыть сегодня** opens the existing note or creates the missing folders and file. The local calendar date of the command is used once for the whole path: every case-sensitive occurrence of `YYYY`, `MM`, and `DD` is replaced with a zero-padded component of that same local date. For example, on 3 January 2027 local time the default mask selects `Daily/2027/01/2027-01-03.md`, even if UTC is still 2 January. A mask must contain all three date parts, use `/` as the separator, and end with `.md`; absolute paths, traversal, reserved names, invalid Windows names, and missing components are rejected without changing settings or files.

A daily template is a `.md` file in `Templates/` whose name is stored in the profile and resolved again on each creation. It is applied only when the daily note does not exist yet; opening an existing note never reads or rewrites the template, and a repeated command keeps the content and state of an already open tab. Because automatic creation cannot ask for manual input, a daily template may use only `{{date}}`, `{{name}}`, and `{{folder}}`; assigning a template with `{{selection}}` or `{{yaml.KEY}}` is rejected and keeps the previous setting. If the chosen template was deleted or contains an error, an existing daily note still opens normally, while a required creation reports the reason without publishing an empty file.

### Quick capture

**Быстрый захват** opens from Atlas or from an optional global Windows shortcut. Each profile stores its own shortcut, disabled until assigned in **Заметки**. A shortcut needs at least one modifier (`Ctrl`, `Alt`, `Shift`, or `Win`) and a key `A–Z`, `0–9`, or `F1–F24`. The application registers it with Windows `RegisterHotKey` and suppresses key auto-repeat while Atlas is running and a vault is open; the shortcut is not a Windows service and does not work when Atlas is closed. The in-app command works regardless of whether the global shortcut is available. A shortcut conflict is reported in settings while the vault stays open, and the previous working combination remains active. Disabling the shortcut, switching or closing the vault, and exiting Atlas release the registration.

Pressing the registered shortcut from another application restores and focuses the Atlas window and opens the single quick-capture form with focus in the text field. Atlas does not read the clipboard or intercept other applications' text. Pressing the shortcut again while the form is open focuses the same form without clearing its text. `Enter` inserts a new line, `Ctrl+Enter` confirms the send, and `Esc` cancels before sending; an empty or whitespace-only send is unavailable. The form shows the destination and allows changing it for one send without modifying the profile default.

Two destinations are available:

- **Inbox** creates a separate Markdown file for every confirmed send, for example `Inbox/2026-12-20_14-35-09-<UUID>.md`. The operation UUID keeps two identical sends in the same second distinct. The text is stored as UTF-8 with LF line endings without substitutions or an added heading; literal `{{date}}` remains unchanged.
- **Сегодня** appends the text to the end of the daily note selected by the profile mask for the local date at send time, creating the note with the daily template on first use and adding a blank line between non-empty paragraphs. Existing files keep their BOM, preserved line endings, and revision checks; mixed line endings require choosing `LF` or `CRLF` before retry.

A save conflict, read-only mode, missing template, or an unsaved target tab pauses the send while keeping the capture text and target buffer available; resolve the edits or conflict and retry, or explicitly choose Inbox. After a lost response Atlas checks the operation result before another write: a confirmed result reuses the original file or paragraph without a second auto-commit, while an uncertain result shows the path to check, keeps the text, and does not create a duplicate. Closing the vault with an unsent form asks whether to return to the input or discard the text.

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
