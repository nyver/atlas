# Atlas

Atlas is a local-first desktop workspace for Markdown notes, technical documentation, and personal knowledge bases. It opens an existing folder of files directly and brings together editing, search, diagrams, document relationships, Git version control, and an AI assistant in a single Windows application.

Your Markdown files remain in their original folders and can be edited with other tools. Atlas maintains its own local index, workspace settings, and recovery drafts.

## Features

- **Markdown workspace** — browse folders, create notes, work across tabs, and switch between reading, source editing, split view, and live preview. Edit tables directly in live preview and use syntax highlighting for code blocks.
- **Knowledge navigation** — follow Markdown and wiki links, inspect backlinks, view document outlines and YAML properties, explore the directed link graph, and browse tags.
- **Local search** — SQLite FTS5 full-text and filename search with filters, matching excerpts, navigation to source lines, and incremental index updates.
- **Diagrams and images** — render Mermaid, PlantUML, SVG, and common raster image formats locally. View inline diagrams and standalone diagram files, reveal their source for editing, and reuse cached previews when scrolling.
- **Git integration** — inspect repository status, review diffs, create selective commits, browse history, recover earlier versions, configure automatic commits on save, explicitly synchronize with a remote, resolve diverging branches in a three-version view, preserve displaced versions in the profile, and diagnose HTTPS/SSH connection failures safely.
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

### Main window commands

The main window has two compact rows when a vault is open. The upper row contains the vault name, **Проект**, **Обзор**, **Поиск** (when FTS5 is available), **Команды**, direct **Файлы** and **Git** buttons, and **Ассистент**. On a window narrower than 1000 px, **Файлы** and **Git** move into **Проект**, the search shortcut hint is hidden, and the full Git branch stays visible in the menu and its tooltip. The lower row belongs to the active document and contains the path, the mode selector (or a single mode menu in narrow panels), **Вставка**, **Документ**, and **Сохранить** for an editable file. Under 600 px the insert actions move to the first section of **Документ**, and under 400 px **Документ** and **Сохранить** become icon buttons with full accessible names.

- **Проект** — **Создать по шаблону**, **Открыть сегодня**, **Быстрый захват**; **Пространства**, **Закладки**, **Вложения** (plus **Файлы** and **Git** in narrow windows); **Операции**, **Автономный сайт**, **Восстановление** with the pending-entry count; **Настройки автосохранения**, **Настройки заметок**, **Приватные папки**, **Настройки вложений**, **Рендереры**; **Открыть папку** and **Закрыть базу**. The menu header shows the full vault name.
- **Обзор** — **Граф связей**, **Облако тегов**, **Подборки**, **Проблемы ссылок**; the open view is marked in the menu, and closing it returns focus to **Обзор**.
- **Вставка** — **Вставить изображение**, **Вложить файлы**, **Параметры изображения**, **Вставить таблицу** (live preview only) and **Вставить Atlas Bases**. In a narrow document panel the same group is the first section of **Документ**. The commands respect the active editor area, Markdown format, single selection range, read-only mode and Git write lock, and show the reason when unavailable.
- **Документ** — **Сведения**, **Граф заметки**, **В избранное/В избранном**, **Спросить о выделении**; **Проверка** with the finding count, **История**, **Экспорт заметки**; **Область рядом**, **Отдельное окно**, **Zen**. The menu header wraps the full path. **Сохранить** stays a direct button and shows **Сохранение…** while saving or stays disabled when there is nothing to save.

Menus support the mouse and keyboard: `Enter`, `Space` or `ArrowDown` opens a list, arrows and `Home`/`End` move focus, `Enter` or `Space` runs an available item, and `Esc` returns focus to the button. Only one menu is open at a time; outside clicks and `Tab` keep the intended focus target. On the welcome screen only **Команды**, **Открыть папку** and the main **Выбрать папку** button are shown.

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

### Atlas Bases

Add a completed standalone `atlas-query` fenced block to a Markdown note to build a local Table, Kanban, Calendar, or Gallery from typed YAML properties of saved documents. The query definition lives in the note and travels with Git; editing it never writes to source notes, while explicit Table cell edits check the target revision and preserve the rest of the YAML header.

```atlas-query
FROM "Systems/FCD"
WHERE type = "microservice"
  AND status = "production"
SELECT name, language, database, rps
ORDER BY rps DESC
```

See [Atlas Bases guide](docs/atlas-bases.md) for grammar, types, formulas, totals, views, cell editing, and limits.

### Templates

Atlas ships five built-in Markdown templates: ADR, RFC, HLD, interview, and postmortem. They work locally without an assistant, scripts, or network access. To create a note from a template, choose **Проект → Создать по шаблону**, pick a sample, enter the note name and an existing folder relative to the vault root, review the requested fields, and confirm. The source note and the active selection snapshot are never modified by the new document.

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

Each profile stores its own relative daily path mask, initially `Daily/YYYY/MM/YYYY-MM-DD.md`. **Проект → Открыть сегодня** opens the existing note or creates the missing folders and file. The local calendar date of the command is used once for the whole path: every case-sensitive occurrence of `YYYY`, `MM`, and `DD` is replaced with a zero-padded component of that same local date. For example, on 3 January 2027 local time the default mask selects `Daily/2027/01/2027-01-03.md`, even if UTC is still 2 January. A mask must contain all three date parts, use `/` as the separator, and end with `.md`; absolute paths, traversal, reserved names, invalid Windows names, and missing components are rejected without changing settings or files.

A daily template is a `.md` file in `Templates/` whose name is stored in the profile and resolved again on each creation. It is applied only when the daily note does not exist yet; opening an existing note never reads or rewrites the template, and a repeated command keeps the content and state of an already open tab. Because automatic creation cannot ask for manual input, a daily template may use only `{{date}}`, `{{name}}`, and `{{folder}}`; assigning a template with `{{selection}}` or `{{yaml.KEY}}` is rejected and keeps the previous setting. If the chosen template was deleted or contains an error, an existing daily note still opens normally, while a required creation reports the reason without publishing an empty file.

### Quick capture

**Проект → Быстрый захват** opens from Atlas or from an optional global Windows shortcut. Each profile stores its own shortcut, disabled until assigned in **Проект → Настройки заметок**. A shortcut needs at least one modifier (`Ctrl`, `Alt`, `Shift`, or `Win`) and a key `A–Z`, `0–9`, or `F1–F24`. The application registers it with Windows `RegisterHotKey` and suppresses key auto-repeat while Atlas is running and a vault is open; the shortcut is not a Windows service and does not work when Atlas is closed. The in-app command works regardless of whether the global shortcut is available. A shortcut conflict is reported in settings while the vault stays open, and the previous working combination remains active. Disabling the shortcut, switching or closing the vault, and exiting Atlas release the registration.

Pressing the registered shortcut from another application restores and focuses the Atlas window and opens the single quick-capture form with focus in the text field. Atlas does not read the clipboard or intercept other applications' text. Pressing the shortcut again while the form is open focuses the same form without clearing its text. `Enter` inserts a new line, `Ctrl+Enter` confirms the send, and `Esc` cancels before sending; an empty or whitespace-only send is unavailable. The form shows the destination and allows changing it for one send without modifying the profile default.

Two destinations are available:

- **Inbox** creates a separate Markdown file for every confirmed send, for example `Inbox/2026-12-20_14-35-09-<UUID>.md`. The operation UUID keeps two identical sends in the same second distinct. The text is stored as UTF-8 with LF line endings without substitutions or an added heading; literal `{{date}}` remains unchanged.
- **Сегодня** appends the text to the end of the daily note selected by the profile mask for the local date at send time, creating the note with the daily template on first use and adding a blank line between non-empty paragraphs. Existing files keep their BOM, preserved line endings, and revision checks; mixed line endings require choosing `LF` or `CRLF` before retry.

A save conflict, read-only mode, missing template, or an unsaved target tab pauses the send while keeping the capture text and target buffer available; resolve the edits or conflict and retry, or explicitly choose Inbox. After a lost response Atlas checks the operation result before another write: a confirmed result reuses the original file or paragraph without a second auto-commit, while an uncertain result shows the path to check, keeps the text, and does not create a duplicate. Closing the vault with an unsent form asks whether to return to the input or discard the text.

### Editor areas

The work area can show several independent editor areas side by side. Each area has its own ordered tab strip, active document, mode, selection, scroll position and undo history for the document displayed there. A document opened in two areas shares its text, edit sequence, undo history, draft timer, autosave timer and disk conflict state, while each representation keeps its own selection and scroll position. Opening a document that already exists in the same area focuses the existing tab; opening it in another area creates another representation of the same document.

Use **Документ → Область рядом** or `Ctrl+Shift+\` to open the active document in a new area beside the current one. Click a file in the tree or a link to open it in the focused area; click an area or press `Ctrl+Alt+ArrowLeft` / `Ctrl+Alt+ArrowRight` to move focus between areas. The active document panel has a mode selector: reading, source editing, live preview and side-by-side **Рядом**. Drag tabs between areas to move them, or drag within a tab strip to reorder them. Focus the separator between areas and use `ArrowLeft` / `ArrowRight` to change widths. **Закрыть область** or `Ctrl+Alt+W` closes the focused area; its tabs move to the neighbouring area with their edits and undo history, and the last remaining area cannot be closed. Closing the last representation of a dirty document still requires the normal unsaved-changes decision.

To walk through a three-document layout from the keyboard: open note A and press `Ctrl+Shift+\`; focus the new area, select note B in the tree, and choose **Рядом** in the resulting document panel so that area shows B's source and preview together. Press `Ctrl+Shift+\` again, select note C in the tree, and edit C. `Ctrl+Alt+ArrowLeft` returns focus to B's area, where saving and undo affect only B; `Ctrl+Alt+W` moves C's tab into the neighbouring area without losing its text or undo history.

### Separate editor window on a second monitor

**Отдельное окно** in the document toolbar opens the active document in a separate movable Windows window with its own source editor. Drag that window to the second monitor and edit there while the main window stays on the first one. Both windows share the same text, undo/redo history, dirty state, draft, save result and disk conflict of the document; each window keeps its own scroll and caret positions. `Ctrl+S` in either window performs one confirmed write for the file, and undo or redo in the main window is reflected in the separate window and vice versa. Closing the separate window leaves the document open in the main window.

Before autosave, manual save, closing a tab, switching the vault and building a refactoring plan, Atlas settles input from every separate window of the affected documents. When several areas or windows show the same document, the unsaved-changes question is asked once per document. Cancelling the question keeps the session, both windows and all edits. If a separate window has an unresolved conflict, saving is blocked and no file is written until the versions are reconciled there; the window offers **Сравнить версии**, **Оставить текст этого окна** and **Принять версию основного окна**.

If the channel to the main window breaks during input, the separate window shows **Связь потеряна**, blocks saving and keeps the unconfirmed text in the editor; use **Скопировать текст** to save it elsewhere before closing. Late commands and state replies from a closed window or an old session are ignored. To reproduce this safely, open a document in a separate window, type without saving, close the vault or kill the main window (in a test build, terminate the child process or disable the inherited channel) and verify that the text remains selectable, can be copied, and is not written to disk from the disconnected window; then restore the main window and reopen the note.

### Command palette, global replace and Zen

`Ctrl+Shift+P` opens the command palette in any window state, including the start screen without a vault and a vault without SQLite FTS5. The physical key code is used, so the shortcut works on the Russian keyboard layout. Type to filter by title or keywords, use `ArrowUp` / `ArrowDown` and `Enter` to run an available command, and `Esc` to close; unavailable commands stay visible with their reason. Closing the palette returns focus and selection to the area that had focus before. Commands are looked up at execution time: if the document, area, vault or selection changed after the palette opened, the command is rejected with an explanation. Modal dialogs and open menus take priority over the shortcut.

`Ctrl+P` still opens the file-name search and `Ctrl+K` opens the full-text search in a vault with FTS5; `Ctrl+Shift+F` opens search filters. **Глобальная замена текста** from the palette opens the normal refactoring form pre-set to the `replace` operation (the same form also contains the other refactoring operations). Its preview shows per-file changes and blocked reasons; cancel leaves files and the operation journal unchanged, and a successful apply updates the index and adds one journal entry that can be undone. The pattern uses RE2 syntax with named and numbered capture groups (`$1`, `${name}`).

`F11` toggles Zen for the active window and the active document fills the whole window without the toolbar, explorer, assistant, statusbar, tabs of other areas or other editor areas. Atlas remembers the previous window fullscreen state, panel visibility and sizes, and restores them on exit. Pressing `Esc` closes one top layer at a time: first an open command palette or dialog, then Zen. The separate editor window keeps its own mode and layout. `Ctrl+Shift+\` opens the active document in a neighbour area, `Ctrl+Alt+ArrowLeft` / `Ctrl+Alt+ArrowRight` switch area focus, `Ctrl+Alt+W` closes the focused area, and `Ctrl+E` toggles reading and editing.

### Tab groups, session recovery and named workspaces

Areas can contain named tab groups. **+ Группа** creates a group in the area; the selector on each tab moves it between groups or leaves it outside groups without moving or renaming the file, so edits and undo history travel with the tab. Group headers collapse and expand tab visibility, allow renaming and dissolve the group back into ordinary tabs. Dragging tabs changes their order within an area and moves them between areas.

The current session layout is saved automatically and periodically in the profile: areas, their sizes and active views, tab order, groups, scroll and caret positions, and separate editor windows with their last known bounds. On restart the saved placement is restored. Windows are clamped to the available monitor work area; after disconnecting a monitor or changing display scale an off-screen window returns to the primary screen. If a separate window cannot be created, the note remains available in the main window and a notification explains the failure. Groups are restored with the session as well.

Named workspaces are an explicit snapshot separate from the automatic current session. Use **Проект → Пространства** to save the current composition under a unique non-empty name, explicitly update it to the current layout, rename it, delete it, or open it. Only geometry, document paths, modes, groups and window bounds are stored; draft text and the assistant question are never copied into a named workspace. Opening a workspace checks the affected unsaved buffers first, resolves document paths against the current vault, opens the available tabs and lists missing files; after the files return, opening the same saved workspace restores the full composition because the record itself is not rewritten. Deleting a workspace never changes open documents or the current layout. Updates and renames use the saved revision, so a stale attempt is rejected with a retryable explanation instead of overwriting newer work.

### Navigation history, bookmarks and link preview

Each editor area keeps its own navigation history. Use the **←** / **→** buttons in the area tab strip, the `Alt+ArrowLeft` / `Alt+ArrowRight` shortcuts, or **Назад** / **Вперёд** in the command palette. Successful document changes, links, headings, search results, citations and bookmark jumps are recorded; a new navigation after going back discards the forward branch, and changing the vault clears the history. Back and forward restore the document, caret, selection and scroll position. A missing document is reported instead of opening a wrong match, and the confirmation lets you skip the unavailable history entry.

**Проект → Закладки** opens the bookmark list of the current profile. Place the caret on a line, then choose **Добавить закладку строки** or **Добавить закладку раздела** (the section bookmark resolves to the heading above the caret). Bookmarks are stored outside the vault and survive restarts. If lines are inserted above, the stored context hash finds the moved line uniquely; moved or renamed files update bookmark paths together with link updates and their undo. If an external edit produces several equal matches or removes the target, the list shows the reason, allows opening only an unambiguous resolved bookmark, and lets you delete it or reattach it to the current document and caret with **Перепривязать**. Example: bookmark a heading in `Заметка.md`, add two lines above the heading and save, close and reopen the vault, then move the note to another folder and undo the move; opening the bookmark keeps pointing to the same heading at its new position and path. Insert a duplicate block with the same surrounding lines to see the ambiguous state and reattach the bookmark from the list.

Hover an internal Markdown or wiki link in reading or **Рядом** preview, focus it with `Tab`, or place the caret on a link in the editor/live preview and press `Ctrl+Shift+L` (or run **Предпросмотр ссылки под курсором** from the palette). A local popover shows the target path, section and up to 1 000 characters from the current buffer, marked **Текущий буфер** when the target has unsaved changes. `Esc` closes the popover. Missing sections, external addresses, blocked paths outside the vault and ambiguous links show only a status/candidate list; no network request is made. Hovering and previewing never change the active tab, scroll position or navigation history; leaving the link hides the popover and a late response for a previous request or a changed buffer is ignored.

### Slash menu, multiple carets and table of contents

In the source editor, **Рядом** and live preview, typing `/` on an empty line (optionally indented) opens the insert menu with heading, task list, quote, table, code block and table of contents commands. Continue typing to filter, use `ArrowUp`/`ArrowDown` and `Enter` or click an item; `Esc` closes the menu without changing the typed text and keeps focus in the editor. Replacement of the `/query` text with the chosen Markdown is one undoable transaction; the caret moves to the new text or first table cell, and `Ctrl+Z` restores the typed query. A slash inside text, YAML front matter, code fences or with several carets stays ordinary text.

Multiple carets are enabled in all editing modes. `Ctrl+Click` adds a selection range, `Ctrl+D` selects the next occurrence of the current selection or word under the caret (including Cyrillic, emoji and wrapped matches), and `Esc` collapses back to the primary caret when no menu has priority. Typing, deleting or pasting changes every range in one transaction and one undo step, and tables or diagrams touched by any range stay revealed in live preview. Commands that need a single range (inserting an attachment or table, image parameters, asking the assistant about the selection) are disabled with an explanation while several ranges are selected.

Run **Оглавление** from the command palette (or insert it from the `/` menu). Atlas reads headings from the current buffer through the Markdown parser, so headings inside YAML or code blocks are ignored; repeated titles are kept with the same anchor and labels are escaped. The generated block is wrapped in paired `atlas:toc:start` / `atlas:toc:end` comments with a checksum of its content. Updating after unsaved edits replaces only the marked block in one undoable action; if no headings exist, or the marker bounds are damaged, the editor explains why and changes nothing. If the text inside intact markers was edited manually, a dialog shows the current and proposed blocks before replacement. Example: add `/оглавление` to a note with two headings, add a third heading without saving, run **Оглавление** again to confirm the block was updated in place without a duplicate, then save, close and reopen the vault to see the same block.

### Local history

**Документ → История** (or **Локальная история** in the command palette) shows snapshots of saved versions for the current note. Snapshots live in the profile outside the vault, independent of Git: `history/manifest.json` stores a versioned manifest keyed by a stable document binding (path and file identity), and `history/blobs/` stores content-addressed bytes. Atlas records the original text at the first edit. Each confirmed change records its time and source, including manual saves, autosaves, restores, Bases property edits, refactoring, link rewrites and compensating writes during rollback. Previews and no-op saves add nothing. Retrying the same operation ID never duplicates an event. Renaming or moving a note updates its binding. A different file at the same path starts a new binding.

Each note keeps up to 100 events, and the whole profile history is limited to 256 MiB. Older events are evicted first, and blobs that no event references are removed. If snapshot recording fails, the document save still succeeds and is reported separately with an incomplete-history warning and **Повторить запись версии**; the retry checks the file identity and revision before storing the snapshot without rewriting the note. Atlas can repair empty events and duplicate paths in a version 1 manifest when the file identity determines a unique match. It keeps the original as `history/manifest.json.damaged-<id>` before applying a repair. Ambiguous or unsupported damage is reported and left untouched. **Очистить историю** removes only this profile's snapshots after a separate confirmation and leaves vault files and Git untouched. **Забыть базу** previews the snapshot count and size and removes them with the profile.

Select a version to compare it with the current text. **Восстановить эту версию** asks for confirmation, rejects unsaved buffers or a stale revision/current text, and publishes the selected text as a new ordinary save through the same revision checks, index update and Git rules; the replaced version remains in history and the new restore event is recorded. Example: edit A to B manually, let autosave store C, rename the note, reopen the vault, compare A with C and restore A, then `Ctrl+Z` in the editor is not required — the restore is a separate confirmed save visible in history.

Reference measurement on the current Windows build (`TestProfileOverheadMeasurement`, 20 identical Markdown notes, one manual and one autosave round): 40 saves averaged 24 ms (max 38 ms), history snapshots occupied 382 725 bytes, and clearing the profile history reduced that directory to 0 bytes; the profile without snapshots was 134 952 bytes including a 200-word custom dictionary. Diagnostic snapshots and reports contain counts and health only; tests verify that note text, dictionary words and history contents are absent.

### Extract and merge notes

Two commands in **Проект → Операции** (**Операции с базой**) create a new note together with the rest of the plan: **Извлечь выделение в заметку** and **Объединить заметки** (also in the command palette). Preparation uses only the current saved revision: the source folder, source revisions, destination folder identity, new name, order and read-only link targets are checked before any file is created. A plan identifier is assigned before scanning, and cancellation leaves files untouched.

Extraction accepts one non-empty UTF-16 selection from a saved Markdown note. Go converts the editor's UTF-16 offsets to byte boundaries (including emoji and CRLF/BOM files), rejects selections that touch YAML front matter, cross a link boundary or belong to an unsaved buffer, and rewrites relative links and attachments from the new note's folder. The preview shows the complete new note and the exact replacement of the selected range with a link to it. The create step and the source replacement are one plan: they cannot be excluded separately.

Merge takes two or more saved Markdown notes in the chosen order. Each section starts with a heading linking to its source note, copies the main text without YAML front matter, keeps the original files byte-for-byte unchanged and rewrites portable links and attachments for the new location. When a local link or wiki link target is missing or ambiguous, the preview lists the source file, line and address and blocks Apply until the offending link or order is corrected and previewed again.

Rendering a new file is recorded as one recovery journal entry in the profile before publication. If publication is interrupted, the actual target and source revisions are reconciled: resuming reuses an already published file and never creates a duplicate, while rollback restores only this operation's unchanged files; a foreign change at the target or source stops the operation. Undo of extraction or merge is one journal entry: it restores the source revisions, checks open buffers and the created note's revision, requires confirmation when new incoming links appeared or link checking was incomplete, and moves the created note to the recycle bin. If the recycle bin fails after source restoration, the entry keeps only the pending created-note deletion so a retry never overwrites newer edits. Example: extract a paragraph to another folder, apply, undo (restoring the paragraph and recycling the new note), then merge three notes in B, A, C order and open the source links from the new note.

### Text checks, spelling and formatting

**Документ → Проверка** opens the text-check dialog; the menu item shows the current number of findings. Markdown checks report skipped heading levels and extra blank lines between ordinary paragraphs, and each finding has a **Перейти к строке** button that returns to the editor at that line. Running checks in the background after a short typing pause is bound to the document and its edit version: older responses are ignored, and the local spelling service cancels the previous request of the same editor and bounds concurrent work to two checks.

Spelling is fully offline. `internal/spell/data/manifest.json` records the engine version, dictionary versions, licenses, word counts and SHA-256 control sums of the embedded Russian and English word lists; the engine refuses to start if a checksum or manifest version does not match. Word tokens are extracted only from prose: YAML front matter, fenced code (including `atlas-query` and diagram blocks), inline code, HTML comments/tags, Markdown link destinations, wiki-link targets, bare URLs and email addresses are excluded. Suggestions are ranked by edit distance (with case preservation); the same engine also powers the Hunspell-compatible local workflow without any network request. **Проверка орфографии** can be turned off per profile; the choice is stored locally. A dictionary failure is shown separately and never blocks typing or saving; **Повторить проверку** retries once the local engine is available again.

**Словарь профиля** stores custom terms in the profile outside the vault (normalized with Unicode NFC and lowercase) and keeps a revision for safe updates. Add a word with **Добавить слово** and remove it from the list; the next check in the same vault ignores that term, while another vault profile has its own independent dictionary. A suggestion click replaces exactly that occurrence in one undoable edit; if the buffer changed after the check, the stale suggestion is rejected with a prompt to check again, and `Ctrl+Z` after an accepted fix restores the original spelling.

**Форматирование** builds a safe preview that only removes extra empty blank lines between plain paragraph boundaries; YAML, lists, tables, code, HTML/Atlas blocks, block quotes and hard line breaks keep their exact bytes, and heading levels are left for the author to choose. **Отменить форматирование** leaves the buffer and undo history untouched. **Применить форматирование** verifies that the buffer version and text still match the preview, applies all edits as one undoable transaction, and repeats are no-ops that add no undo step. Example: add several empty lines between two paragraphs, open **Проверка**, reject the preview, then apply it, press `Ctrl+Z` to restore the original spacing, and re-run the preview to see that no changes remain.

### Attachments

Each vault profile stores its own attachment folder and base-name template. The defaults are folder `98 Вложения` and template `{date}-{id}`, where `{date}` is the local date `YYYY-MM-DD`, `{id}` is a unique identifier, `{note}` is the active note stem, and `{name}` is the imported file stem (`clipboard` for a snapshot without a name). The extension is always taken from the actual source format separately from the template. **Проект → Настройки вложений** shows a live example, saves changes only for that vault, preserves the history of previously used folders, and resets to the defaults without moving old files or rewriting old links. Absolute paths, `..`, service folders, unknown placeholders, path separators in the template, reserved Windows names, and expanded empty names are rejected while the previous settings stay active and no directories are created.

**Вставка → Вложить файлы** (or **Документ → Вставка → Вложить файлы** when the document panel is narrow), pasting files/images from the clipboard, and dropping files into the editable Markdown editor use the same confirmation with a file list and destination. Raster PNG, JPEG, GIF, and WebP images are checked by actual format and dimensions and inserted as `![...](...)`; PDF, ZIP, DOCX, CSV, and other files are copied byte-for-byte and inserted as ordinary relative Markdown links without execution or unpacking. Files are limited to 25 MiB each and 40 million pixels for rasters; a damaged raster is rejected rather than downgraded. Originals, existing targets, and source files are never overwritten: name collisions get a numeric suffix and a concurrent write is retried exclusively. Relative links encode spaces, brackets, `#`, `%`, and non-ASCII path segments separately from the visible label. Closing a vault or switching profiles discards old batches; a stale tab, changed buffer, or text-limit overflow keeps the created files and offers **Получить ссылки** / **Вставить ссылки** for the active note without copying again. Undoing the inserted batch link with `Ctrl+Z` only changes the note text: it never deletes a file that may already be referenced by another document.

### Attachments panel

**Проект → Вложения** runs a cancellable, verified vault traversal in Go without trusting the full-text index. It lists attachment files with their usage locations and provides the separate results **Не используются** and **Отсутствуют**. Saved Markdown notes and unsaved open note buffers are checked with the normal parser, so examples in code, HTML comments, external URLs, and note or schema links are not treated as missing attachments. Ambiguous or forbidden targets are distinguished from confirmed missing files and never appear as unused.

Unused candidates are limited to ordinary attachment files in the current, standard, and previously configured folders including subfolders; Markdown notes, diagram sources, service files, and arbitrary files outside those folders are not proposed for deletion. The snapshot records source revisions, lines, buffer versions, and tab identifiers; clicking a location opens the saved note at the verified line or the matching open buffer tab, and a stale snapshot after a file, buffer, settings, or vault change is rejected rather than navigating by old coordinates. If any part of the traversal is inaccessible or cancelled, the panel shows the confirmed findings and skip reasons, hides the unused conclusion, and offers a retry. Progress and completion are also recoverable through a status request after missed events.

### Safe deletion and undo warnings

Before deleting a file or folder Atlas verifies the actual target objects, the full folder composition, the delete method (recycle bin or permanent removal), the versions of open note buffers, and all links to the target and its descendants from saved notes and unsaved buffers. The dialog lists the affected sources and lines, shows incomplete-check reasons, and requires a separate risk confirmation when links exist or the check is incomplete. Confirmation sends a short-lived plan ID; Go rechecks identities, composition, buffer versions, links, and permissions before writing. A new link, changed folder contents, replaced target, changed delete method, or direct bridge call without a current plan is rejected and requires a new preview. Drafts, read-only objects, and boundary checks stay enforced regardless of consent. Deleting never rewrites links in remaining notes. The system recycle bin is the default, and a permanent shift-delete choice is explicit; items sent to the recycle bin can be restored from the operations journal if Windows still has the item.

Undoing a copy or duplicate uses the same preview when the copy has references or the check is incomplete, and also verifies whether the copy changed after creation. A changed copy asks for confirmation first; links to a copied folder and its files are shown with their sources, and accepting the current warning moves the copy to the recycle bin while leaving the original, notes, and links intact. If the preview is stale, incomplete, or rejected, the copy and its journal entry are preserved for a fresh attempt.

### Image width and caption

A local Markdown or wiki image occurrence can carry a width from 1 to 1200 pixels and an explicit text caption independent of its alt text. Place the caret on the occurrence (or click the image in reading/split view) and use **Вставка → Параметры изображения** (in the narrow layout **Документ → Вставка → Параметры изображения**). The form validates integer bounds, preserves the input on error, supports **Сбросить**, and applies the change as one undoable edit that touches only that occurrence; the address, alt text/title, wiki label, and image bytes are unchanged. Two occurrences of the same file have independent parameters.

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

**Обзор → Проблемы ссылок** collects `missing`, `missing_anchor`, and `ambiguous` links across the vault with source path, line, target, and excerpt. Blocked and external addresses remain explained in **Сведения** and are not listed as problems. Source coordinates are checked against the revision before opening; if the file changed, the old line is rejected with an update prompt. For ambiguous links the normal resolver supplies the candidate list, and choosing a candidate opens it without modifying the source note. Long lists paginate with cursors tied to the current index generation and filters.

### Mentions in document details

For a saved Markdown note, **Документ → Сведения** runs a bounded, cancellable mention scan for its indexed title (`files.title`: YAML title, first heading, or file-name stem). The scan looks for the complete title in other ready Markdown notes without any established link to the current note; a source with a link to the current page, including a `missing_anchor` link, is excluded entirely. Matching ignores case and Unicode normalization, respects letter and digit boundaries, and searches only visible prose: YAML, code blocks and inline code, HTML comments, link labels/destinations, wiki labels, and embeds are excluded.

Candidates are prioritized with a parameterized FTS5 query using a quoted literal token, and all remaining sources are still verified directly in bounded batches so punctuation, tokenization differences, and chunk boundaries cannot hide an occurrence. Results are paginated with source path, revision, line, and a short excerpt; jumping to a line verifies the source revision first. Incomplete reads mark the result as partial and allow retry; cancel stops the task; closing the profile cancels and waits for running tasks, and answers from a previous profile, note, revision, or index generation are discarded.

### Graph modes and filters

**Граф связей** opens in the general mode for the whole vault or a selected folder. **Граф заметки** in the document toolbar opens the local neighborhood of the saved note, with depth 1, 2, or 3 measured by the shortest undirected distance while all stored arrows keep their direction. The center stays visible and highlighted even if it is beyond the first 500 paths of the general graph or the local result is truncated. A note without neighbors still shows its center.

Both modes share the folder scope (including subfolders), an exact normalized tag, and a relation type (`wiki`, `markdown`, `embed`, or `property`). Filters are applied before limits; in local mode they also constrain traversal for every node except the center, so a disallowed intermediate note does not continue the walk. Relation filtering happens before duplicate directed pairs are collapsed. **Сбросить фильтры** clears scope, tag, and relation while keeping the center and depth; without a center the original general graph query and result are preserved. Both modes retain the limits of 500 nodes and 2 500 directed edges, report truncation explicitly, and show loading, partial, empty, failure, retry, and stale-response disposal states. Changing a tab, vault, filter, or depth cancels or ignores older responses.

### Git synchronization and divergence resolution

Open **Git** (`Ctrl+Shift+G`) and enable synchronization for a trusted repository. **Fetch** first asks for explicit confirmation and updates only remote tracking refs. After confirmation Atlas reports whether the branches are equal, local is ahead, remote is ahead, or they diverged, and offers the matching next action:

- **Fast-forward pull** is offered only when local is strictly behind and the worktree, index, drafts, and tabs are clean. If dirty tabs or uncommitted files block it, Atlas asks you to save the tabs with the normal action and confirm a selective commit in the Git panel; an automatic stash and including someone else's staged files are never used. A pending autocommit batch can be awaited from the same prompt.
- **Push** is always a separate confirmation with the destination branch, outgoing commits, and paths. Force push is not available.
- **Разрешить расхождение** opens the three-version screen for a real divergence. Atlas computes changes from the unique common ancestor, applies identical and independent edits automatically, and shows each file as **Локально / Удалённо / Результат**. Overlapping edits and different insertions at one position become separate conflict blocks; choose **Локально** or **Удалённо** for every block using the mouse or keyboard. Add/add files, modify/delete cases, and binary files require choosing a whole side, including explicit deletion; binary data is never textually merged or executed. A blocked or truncated plan shows the reason (unsupported mode, symbolic link, submodule, ambiguous rename, path collision, unsupported attributes, or exceeded limits) and cannot be confirmed.

While you review, HEAD, the index, and working files are untouched. When all blocks are resolved, confirm the result once, review the local merge commit message, and confirm again; changing any block decision revokes the pending confirmation. The merge runs as a normal local merge without rebase or stash, keeps repository hooks, verifies the resulting tree and both parents, and refreshes tabs, the file tree, and search even without watcher events. Push the merge afterwards through a fresh fetch and push review.

Before changing files, Atlas saves every displaced conflicting version that differs from the result into the profile under `git-merges/`, outside the vault and Git history. **Сохранённые копии слияний** lists them after a restart; **Восстановить копию** creates a new file with a free name and never overwrites an occupied one. If the original folder is gone, choose **Сохранить в корень базы**. Profile cleanup warns about stored merge copies and removes them with the profile.

If another program edits a file during replacement, Atlas stops the merge before committing and keeps the displaced bytes in a sibling file named `.atlas-old-<uuid>`. Inspect that file before resuming the merge. For conflicts with unresolved index entries, Atlas uses Git’s `AUTO_MERGE` tree to verify the intermediate files. If Git cannot provide that tree, Atlas stops for manual verification.

If the app or commit stops mid-merge (for example because a hook rejected the commit), reopening Git shows **Незавершённое слияние**. Atlas reconciles the journal with actual HEAD, `MERGE_HEAD`, index stages, and file hashes, then offers an explicitly confirmed **Продолжить слияние** or **Отменить слияние** when the intermediate state matches the operation. A foreign commit or changed file preserves the files, switches Git to read-only, and blocks further writes until reconciled. A completed merge is reported once; commits are never retried automatically.

**Диагностика подключения** checks read access with a bounded read-only `ls-remote` (and separately checks the push address), but only after you confirm the exact remote and branch target. It reports the transport, a safe category (TLS certificate, TLS hostname, SSH host key, credentials, access, network, timeout, or unknown), and a next step. Credentials, full URLs, key paths, and raw Git output are never shown or logged. HTTPS and SSH hints explain which certificate, host key, Git credential store, SSH agent, permission, or network setting to check; they never suggest disabling protection. Push uncertainty is kept separate from a read diagnosis. These transports can be verified only against a remote you are authorized to test, while automated tests use a temporary local bare remote and never real credentials. Out of scope: rebase, branch switching, force push, key management, resolving a merge started by another Git client, and partial application of a blocked plan.

### Private folders and export exclusions

Each vault profile stores its private-folder rules in `privacy.json` alongside a revision and the verified directory identity. A profile without this file has a valid empty list, which is still shown in the dialog. **Проект → Приватные папки** allows adding an existing folder, removing a rule, rebinding a replaced folder, or explicitly resetting the list; a damaged or newer-version file is reported and preserved as `privacy.json.damaged-<id>` on explicit reset instead of being silently overwritten. Rules are matched by path components, cover the whole subtree, are independent for each profile, and apply even when a file is selected directly or reached through a link or embed. If a previously private folder disappears, is moved, or is replaced by another directory, export preparation and confirmation are blocked until the rule is removed, rebound, or reset after explicit review. **Забыть базу** removes the profile directory together with these settings and leaves the vault and previously exported files untouched.

Privacy is about selecting material, not rewriting prose: text that remains in an allowed note is still exported. The composition preview always lists the profile's private folders, the resulting documents, included illustrations, exclusions, and warnings before anything is written.

### Sending a single note: HTML, PDF, and print

Open a saved Markdown note and choose **Документ → Экспорт заметки**. The dialog offers three formats:

- **Автономный HTML** writes one portable `.html` file with embedded styles, local raster images (PNG, JPEG, GIF, WebP), SVG converted to PNG, and locally rendered Mermaid and PlantUML blocks and wiki embeds. It works without Atlas, the source vault, a server, or a network connection. Its CSP disables scripts, connections, frames, forms, and remote images. Links to other notes remain text; an unambiguous `#heading` link inside the note becomes a local anchor.
- **PDF** creates a multi-page document from the same prepared print model in an isolated offscreen WebView2 worker. The worker receives only the in-memory HTML over a synthetic origin, rejects every other request, has no Wails bindings or host objects, waits for images and fonts, and hides headers/footers so service paths do not appear.
- **Печать** opens the system print dialog through a separate isolated WebView2 window. The command confirms only hand-off to the system dialog and never claims that a physical page was printed. Closing the dialog does not re-send a print job, and a repeated confirmation of the same plan returns the original outcome without opening another dialog.

Before a file format is prepared, Atlas opens the system **Save** dialog; the browser only receives an opaque destination ID while the path stays in Go. Destinations inside the vault or profile are rejected, names are not overwritten, and outputs are staged in a sibling temporary object, flushed, verified by size and SHA-256, re-opened, and published by a no-replace rename. A target occupied after preview fails with a name-conflict error and leaves existing data unchanged. Cancel removes only Atlas' own temporary object; after an uncertain rename, Atlas compares the actual target with the planned checksums and reports an uncertain result rather than deleting foreign files.

If the active buffer has unsaved edits, Atlas asks you to **Сохранить и обновить** or explicitly **Экспортировать сохранённую версию**; the buffer stays in the editor if saving fails. The saved-version choice produces a plan with an `unsaved` warning and marks the document as prepared from the saved file. For example, a plan for a note with an unsaved paragraph and a private image embed shows the destination, the saved document revision with **Подготовлена сохранённая версия**, a warning that the saved version was prepared, an `Исключение` entry for the private embed with its author-visible location, and the included local schemas; the output contains a neutral **Изображение недоступно** mark instead of the private file name, path, or bytes.

Preparation is a cancellable task with an ID and progress snapshot. The preview lists the format, destination, documents, included assets with dimensions and usage, exclusions, warnings, and any failed illustrations with reasons and locations. Failed renders can be retried; retry reuses already prepared neighbouring illustrations, while explicitly skipping one changes the skip set and creates a new plan ID that must be reviewed and confirmed again—the previous plan can no longer be confirmed. Source notes, resources, privacy rules, link candidates, and renderer configuration are re-checked before confirmation and again before output; any change invalidates the old plan with an outdated-preview error. Plans expire, are scoped to the active session, and reject foreign or expired IDs.

On Windows, the end-to-end check is: open a temporary vault, choose a note with images, captions, a table, and schemas, and prepare HTML, PDF, and print from **Документ → Экспорт заметки**. Confirm the composition and compare the illustrations and captions with the preview. Open the HTML alone after moving it to another folder with networking disabled, check the table, anchors, captions, and schemas, and verify that the source note's SHA-256 and tree are unchanged. Repeat with a private marker string and a label only inside a private folder: neither the marker nor its file name/path may appear in the HTML, PDF, metadata, or warnings for the recipient. Confirm that no request reaches a control local HTTP server while previewing or printing. For print cancellation, close the system dialog without printing and verify that Atlas reports a neutral state and does not send a second job.

### Offline site export

Choose **Проект → Автономный сайт** to build a transferable static site from a folder with its subfolders or from the whole vault. The dialog lets you switch between a folder and the whole base, exclude loaded subfolders or whole Markdown notes, and inspect or edit saved private folders. Selection IDs are resolved in Go to verified relative paths; foreign, arbitrary, or stale IDs are rejected. Privacy always wins over explicit selection, links never add pages outside the chosen scope, and an empty resulting composition or an inaccessible part of the tree blocks the build with an explanation and a retry path.

Preparation assigns short deterministic names to sorted published pages (`pages/p-N.html`) and shared resources (`assets/a-N.<ext>`) before generating links. `index.html` contains a hierarchical table of contents, local styles, a search box, and inert search data embedded in a `<template>`; pages live under `pages/`, and shared images or rendered schema PNGs are copied once under `assets/`. Relative links and anchors are built from the source file only for unambiguous published targets and sections; missing, ambiguous, excluded, private, external, and unpublished targets stay plain text with preview warnings. A wiki embed of another note remains a link and is never expanded. Cycles do not duplicate pages, duplicate headings keep unique DOM IDs but do not make ambiguous anchor links active, and source paths stay vault-relative.

Search runs entirely from disk: no server, `fetch`, or network is used. Its local script matches headings and visible prose case-insensitively with Unicode normalization, shows matches only from the published composition, and inserts results as text nodes and prepared page links. The index script is restricted by a CSP SHA-256 hash and `connect-src 'none'`; TOC and page navigation work with scripts disabled. Private and unpublished notes contribute no text, search entries, navigation entries, or images to any output file.

The entire output folder is prepared in a sibling temporary directory, every internal address is checked, files are flushed and re-read, and the complete directory is published without replacing an occupied destination. Cancelling during rendering or writing leaves no partial final folder; an uncertain rename is checked against the actual tree. The same preview, retry/skip-new-preview, expiry, and stale-plan rules as single-note export apply.

To verify a transfer on Windows, copy the output folder to a machine or directory where the source vault is absent, disable networking, and open `index.html` directly with `file:///.../index.html`. Switch between a Cyrillic heading search and a phrase from another section, confirm both open the correct pages, search for a missing word and confirm an empty result, then follow a page link back to the TOC with scripts disabled. Put distinct control strings and unique image bytes in a private note and an unpublished note before building; scan every file in the copied folder for those strings, source paths, and asset hashes—they must be absent from `index.html`, all `pages/*.html`, search data, and `assets/*`. Confirm that no HTTP request is made and that the source vault tree and hashes are unchanged.

A large-build measurement on Windows 11 x64 with NTFS, Go 1.26.6, and a temporary 1,000-page corpus (`go test ./internal/export -run TestSiteLargeBuildPerformance -v` with `ATLAS_SITE_PERF=1`) recorded a 1.34 s preparation and a 3.22 s verified write producing 1,002 files and 5,883,039 bytes. Go runtime heap after preparation/after write was 13 MiB / 15 MiB with 52 MiB of runtime-reserved system memory; full process peak RSS was not measured. The included shared image was copied once and all 1,000 pages appeared in the TOC and search data.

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

To test the editor bridge in a real WebView2 window on Windows, run the following in an interactive session. The child process receives a synthetic document and exits after confirming the initial version and a subsequent snapshot.

```powershell
wails build -o Atlas-regression.exe
$env:ATLAS_TEST_DESKTOP = (Resolve-Path .\build\bin\Atlas-regression.exe).Path
go test ./internal/editorwindow -run '^TestDesktopEditorSnapshot$' -count=1 -v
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

- [Atlas Bases: local query views and cell editing](docs/atlas-bases.md)
- [File and folder operations in the tree](docs/file-operations.md)
- [Windows installation and release engineering](docs/windows-release.md)
- [Diagram rendering and external renderer configuration](docs/renderers.md)
- [Local AI assistant and OpenRouter setup](docs/local-assistant.md)
- [Release verification report](docs/release-report.md)
- [Implementation progress](PROGRESS.md)
