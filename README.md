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

### Attachments

Each vault profile stores its own attachment folder and base-name template. The defaults are folder `98 Вложения` and template `{date}-{id}`, where `{date}` is the local date `YYYY-MM-DD`, `{id}` is a unique identifier, `{note}` is the active note stem, and `{name}` is the imported file stem (`clipboard` for a snapshot without a name). The extension is always taken from the actual source format separately from the template. **Настройки вложений** shows a live example, saves changes only for that vault, preserves the history of previously used folders, and resets to the defaults without moving old files or rewriting old links. Absolute paths, `..`, service folders, unknown placeholders, path separators in the template, reserved Windows names, and expanded empty names are rejected while the previous settings stay active and no directories are created.

**Вложить файлы**, pasting files/images from the clipboard, and dropping files into the editable Markdown editor use the same confirmation with a file list and destination. Raster PNG, JPEG, GIF, and WebP images are checked by actual format and dimensions and inserted as `![...](...)`; PDF, ZIP, DOCX, CSV, and other files are copied byte-for-byte and inserted as ordinary relative Markdown links without execution or unpacking. Files are limited to 25 MiB each and 40 million pixels for rasters; a damaged raster is rejected rather than downgraded. Originals, existing targets, and source files are never overwritten: name collisions get a numeric suffix and a concurrent write is retried exclusively. Relative links encode spaces, brackets, `#`, `%`, and non-ASCII path segments separately from the visible label. Closing a vault or switching profiles discards old batches; a stale tab, changed buffer, or text-limit overflow keeps the created files and offers **Получить ссылки** / **Вставить ссылки** for the active note without copying again. Undoing the inserted batch link with `Ctrl+Z` only changes the note text: it never deletes a file that may already be referenced by another document.

### Attachments panel

**Вложения** runs a cancellable, verified vault traversal in Go without trusting the full-text index. It lists attachment files with their usage locations and provides the separate results **Не используются** and **Отсутствуют**. Saved Markdown notes and unsaved open note buffers are checked with the normal parser, so examples in code, HTML comments, external URLs, and note or schema links are not treated as missing attachments. Ambiguous or forbidden targets are distinguished from confirmed missing files and never appear as unused.

Unused candidates are limited to ordinary attachment files in the current, standard, and previously configured folders including subfolders; Markdown notes, diagram sources, service files, and arbitrary files outside those folders are not proposed for deletion. The snapshot records source revisions, lines, buffer versions, and tab identifiers; clicking a location opens the saved note at the verified line or the matching open buffer tab, and a stale snapshot after a file, buffer, settings, or vault change is rejected rather than navigating by old coordinates. If any part of the traversal is inaccessible or cancelled, the panel shows the confirmed findings and skip reasons, hides the unused conclusion, and offers a retry. Progress and completion are also recoverable through a status request after missed events.

### Safe deletion and undo warnings

Before deleting a file or folder Atlas verifies the actual target objects, the full folder composition, the delete method (recycle bin or permanent removal), the versions of open note buffers, and all links to the target and its descendants from saved notes and unsaved buffers. The dialog lists the affected sources and lines, shows incomplete-check reasons, and requires a separate risk confirmation when links exist or the check is incomplete. Confirmation sends a short-lived plan ID; Go rechecks identities, composition, buffer versions, links, and permissions before writing. A new link, changed folder contents, replaced target, changed delete method, or direct bridge call without a current plan is rejected and requires a new preview. Drafts, read-only objects, and boundary checks stay enforced regardless of consent. Deleting never rewrites links in remaining notes. The system recycle bin is the default, and a permanent shift-delete choice is explicit; items sent to the recycle bin can be restored from the operations journal if Windows still has the item.

Undoing a copy or duplicate uses the same preview when the copy has references or the check is incomplete, and also verifies whether the copy changed after creation. A changed copy asks for confirmation first; links to a copied folder and its files are shown with their sources, and accepting the current warning moves the copy to the recycle bin while leaving the original, notes, and links intact. If the preview is stale, incomplete, or rejected, the copy and its journal entry are preserved for a fresh attempt.

### Image width and caption

A local Markdown or wiki image occurrence can carry a width from 1 to 1200 pixels and an explicit text caption independent of its alt text. Place the caret on the occurrence (or click the image in reading/split view) and use **Параметры изображения**. The form validates integer bounds, preserves the input on error, supports **Сбросить**, and applies the change as one undoable edit that touches only that occurrence; the address, alt text/title, wiki label, and image bytes are unchanged. Two occurrences of the same file have independent parameters.

Parameters live in an adjacent service comment such as `![План](plan.png)<!--atlas-image {"width":480,"caption":"Этаж 1"}-->`. Captions and widths are rendered in reading and split views with proportional scaling inside narrow panels, and captions are always shown as literal text. Legacy `![План](plan.png)`, `![[Фото.png|320]]`, and textual wiki labels keep their previous appearance; for the legacy numeric wiki width the number stays in the wiki label, width edits update that field, and reset removes it. A textual wiki label keeps its label while width and caption go into the service comment. Other editors still see a regular image link and may delete the comment; the base link and alt text remain valid, while new width/caption values travel only with that comment, not in the file path or image file. Dangerous JSON characters (`<`, `>`, `-`, `&`, newlines) are escaped without closing the comment, and foreign comments, other code, and comments not immediately adjacent to the image are never consumed. Renaming or moving the target updates the link target and preserves the marker and visible labels.

### PDF preview

Clicking a PDF in the tree, from the attachments panel, or by a note link opens a local read-only page viewer inside Atlas. It shows the current page number and total pages, supports previous/next paging from the toolbar and keyboard (`ArrowLeft`/`ArrowRight`, `PageUp`/`PageDown`), closes with `Esc` or **Закрыть**, and returns focus to the opener while the note stays untouched. Changing page, closing the viewer, changing the vault, or closing the session cancels old render jobs; late results never replace the current page. If the file changes on disk, the page is rejected by revision and retry opens the currently verified version.

PDF decoding uses the pinned `pdfjs-dist` 6.5.438 package (Apache License 2.0), bundled only into the isolated offscreen render build together with its local worker; the decoder is not shipped in the main window bundle. The viewer works offline and keeps the renderer CSP and message-origin checks: PDF scripts, attachments, forms, links, external navigation, and network access are disabled, and only a validated single-page PNG, page number/count, or a bounded error code crosses back to Go. The PDF input limit is 25 MiB with a 34 MiB encoded request envelope; an individual page is limited to 10 seconds, 16 million pixels, 8192 pixels per side, and a 16 MiB PNG. Existing SVG and Mermaid limits (5 MiB source, 16 million pixels, 16 MiB output, 10 seconds) are unchanged. Password-protected, corrupt, missing-page, limit, and timeout cases show a reason with retry and close actions.

### Saved searches and favorites

Named searches are stored per vault profile in `navigation.json` together with a revision, the exact original query string (including quotes and trailing spaces), names-only mode, exact tag, and the folder scope as a literal relative path. Favorites store relative Markdown paths in the same profile file; `layout.json` keeps only tabs, layout widths, and positions. The file is written atomically with optimistic revision checks. A missing file means empty lists; a damaged or newer-version file is reported and never overwritten. **Забыть базу** removes the profile directory together with this file.

Open search, run the desired query and filters, and use **Сохранить поиск** to keep it under a non-empty unique name. Saved entries can be renamed, updated, or deleted from the same dialog. Re-running an entry always starts from the first page of the current index, resolves the saved scope again in the active session, and reuses normal search and indexed navigation, so removed notes disappear and new notes are found after an index rebuild or restart. A saved folder that no longer resolves is shown with its original path and is never widened to the whole vault automatically; choose another folder or the whole vault explicitly before running it, or remove the entry. If a save fails or conflicts, the dialog keeps the entered fields available for correction and retry.

The document toolbar shows **☆ В избранное** / **★ В избранном**. A moved file is not matched by name in another folder: its old saved path is marked unavailable in the favorites list and can be removed explicitly.

### Collections and link problems

**Подборки** contains three paginated lists:

- **Избранное** keeps the literal favorite paths and marks missing ones as unavailable.
- **Недавние** lists indexed Markdown notes by decreasing file modification time, breaking ties by normalized path. Reading a note does not move it; an external save changes its position after indexing.
- **Без связей** lists indexed Markdown notes with neither incoming nor outgoing links across the full index, ignoring the graph display limit and graph filters. Only established arrows between different ready Markdown files whose state is `resolved` or `missing_anchor` are counted; self-links, unresolved links, and images do not connect notes. If the index is partial, the list is labeled as preliminary.

**Проблемы ссылок** collects `missing`, `missing_anchor`, and `ambiguous` links across the vault with source path, line, target, and excerpt. Blocked and external addresses remain explained in **Сведения** and are not listed as problems. Source coordinates are checked against the revision before opening; if the file changed, the old line is rejected with an update prompt. For ambiguous links the normal resolver supplies the candidate list, and choosing a candidate opens it without modifying the source note. Long lists paginate with cursors tied to the current index generation and filters.

### Mentions in document details

For a saved Markdown note, **Сведения** runs a bounded, cancellable mention scan for its indexed title (`files.title`: YAML title, first heading, or file-name stem). The scan looks for the complete title in other ready Markdown notes without any established link to the current note; a source with a link to the current page, including a `missing_anchor` link, is excluded entirely. Matching ignores case and Unicode normalization, respects letter and digit boundaries, and searches only visible prose: YAML, code blocks and inline code, HTML comments, link labels/destinations, wiki labels, and embeds are excluded.

Candidates are prioritized with a parameterized FTS5 query using a quoted literal token, and all remaining sources are still verified directly in bounded batches so punctuation, tokenization differences, and chunk boundaries cannot hide an occurrence. Results are paginated with source path, revision, line, and a short excerpt; jumping to a line verifies the source revision first. Incomplete reads mark the result as partial and allow retry; cancel stops the task; closing the profile cancels and waits for running tasks, and answers from a previous profile, note, revision, or index generation are discarded.

### Graph modes and filters

**Граф связей** opens in the general mode for the whole vault or a selected folder. **Граф заметки** in the document toolbar opens the local neighborhood of the saved note, with depth 1, 2, or 3 measured by the shortest undirected distance while all stored arrows keep their direction. The center stays visible and highlighted even if it is beyond the first 500 paths of the general graph or the local result is truncated. A note without neighbors still shows its center.

Both modes share the folder scope (including subfolders), an exact normalized tag, and a relation type (`wiki`, `markdown`, `embed`, or `property`). Filters are applied before limits; in local mode they also constrain traversal for every node except the center, so a disallowed intermediate note does not continue the walk. Relation filtering happens before duplicate directed pairs are collapsed. **Сбросить фильтры** clears scope, tag, and relation while keeping the center and depth; without a center the original general graph query and result are preserved. Both modes retain the limits of 500 nodes and 2 500 directed edges, report truncation explicitly, and show loading, partial, empty, failure, retry, and stale-response disposal states. Changing a tab, vault, filter, or depth cancels or ignores older responses.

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
