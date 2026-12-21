// Application command catalog. Menus, toolbar buttons, keyboard shortcuts and
// the command palette all execute the same definition, so availability checks
// and confirmation flows cannot diverge between entry points.

export interface CommandContext {
  hasVault: boolean
  switching: boolean
  workspaceLocked: boolean
  fts5: boolean
  indexRunning: boolean
  indexSchemaUnsupported: boolean
  gitReadOnly: boolean
  hasCurrent: boolean
  currentReadOnly: boolean
  currentMarkdown: boolean
  currentDirty: boolean
  currentSaving: boolean
  currentPendingCell: boolean
  currentConflict: boolean
  currentMissing: boolean
  currentUncertain: boolean
  currentMode: string
  canExportNote: boolean
  hasSelection: boolean
  paletteOpen: boolean
  zen: boolean
  areaCount: number
  canGoBack: boolean
  canGoForward: boolean
  selectionRangeCount: number
  contextToken(): string

  chooseVault(): void | Promise<void>
  closeVault(): void | Promise<void>
  toggleExplorer(): void
  toggleGit(): void
  toggleAssistant(): void
  openRefactorCommands(): void | Promise<void>
  openGlobalReplace(): void | Promise<void>
  openExtract(): void | Promise<void>
  openMerge(): void | Promise<void>
  openTemplate(): void
  openToday(): void | Promise<void>
  openCapture(): void
  openNotesSettings(): void
  openExport(mode: 'note' | 'site'): void
  openPrivacySettings(): void
  openAttachmentSettings(): void
  showAttachmentPanel(): void
  openAutoSaveSettings(): void
  openRendererSettings(): void
  toggleRecovery(): void
  openDiagnostics(): void
  openSearch(mode: 'search' | 'names' | 'filters'): void
  create(folder: boolean): void | Promise<void>
  refreshFolder(): void
  openOverview(kind: 'graph' | 'tags' | 'collections' | 'problems'): void
  saveDocument(): void | Promise<void>
  closeCurrentTab(): void | Promise<void>
  setMode(mode: 'read' | 'edit' | 'split' | 'live'): void
  toggleEditMode(): void
  openAreaBeside(): void
  closeFocusedArea(): void
  focusAreaOffset(direction: -1 | 1): void
  openEditorWindow(): void | Promise<void>
  importImage(): void | Promise<void>
  startPickedImport(): void | Promise<void>
  openImageParamsAtSelection(): void
  insertTable(): void
  openBasesCreate(): void
  askAboutSelection(): void | Promise<void>
  toggleFavorite(): void | Promise<void>
  toggleNoteLinks(): void
  openNoteGraph(): void
  copyCurrent(): void | Promise<void>
  openPalette(): void
  openWorkspaceSets(): void
  navigateHistory(direction: -1 | 1): void | Promise<void>
  openBookmarks(): void
  openHistory(): void
  addBookmark(kind: 'line' | 'heading'): void | Promise<void>
  previewLinkAtCursor(): void | Promise<void>
  updateTableOfContents(): void | Promise<void>
  openWriting(): void
  toggleZen(): void
  indexAction(rebuild: boolean): void | Promise<void>
}

export interface CommandDefinition {
  id: string
  title: string
  keywords: string
  shortcut?: string
  category?: string
  // Commands that touch unsaved work or switch the vault declare their
  // confirmation path; the palette never calls a handler that bypasses it.
  confirmation?: 'guard' | 'dialog'
  available(context: CommandContext): string | undefined
  run(context: CommandContext): void | Promise<void>
}

export interface PaletteCommand {
  id: string
  title: string
  keywords: string
  shortcut?: string
  category?: string
  confirmation?: 'guard' | 'dialog'
  available: boolean
  reason?: string
}

export interface CommandResult {
  ok: boolean
  message?: string
}

export interface CommandRegistry {
  items(): PaletteCommand[]
  matchShortcut(event: KeyboardEvent): CommandDefinition | undefined
  check(id: string, token?: string, staleMessage?: string): CommandResult
  execute(id: string, token?: string, staleMessage?: string): Promise<CommandResult>
}

function locked(context: CommandContext): string | undefined {
  if (context.workspaceLocked || context.switching) return 'Дождитесь завершения текущей операции.'
  return undefined
}

function vault(context: CommandContext): string | undefined {
  return locked(context) ?? (context.hasVault ? undefined : 'Откройте базу.')
}

function current(context: CommandContext): string | undefined {
  const reason = vault(context)
  if (reason) return reason
  return context.hasCurrent ? undefined : 'Откройте заметку.'
}

function editable(context: CommandContext): string | undefined {
  const reason = current(context)
  if (reason) return reason
  if (context.gitReadOnly) return 'Запись приостановлена после Pull.'
  if (context.currentReadOnly) return 'Заметка доступна только для чтения.'
  return undefined
}

function editableMarkdown(context: CommandContext): string | undefined {
  const reason = editable(context)
  if (reason) return reason
  return context.currentMarkdown ? undefined : 'Команда доступна только для заметок Markdown.'
}

function singleRange(context: CommandContext): string | undefined {
  return context.selectionRangeCount <= 1 ? undefined : 'Команда доступна только при одном диапазоне выделения.'
}

function searchable(context: CommandContext): string | undefined {
  const reason = vault(context)
  if (reason) return reason
  return context.fts5 ? undefined : 'Поиск недоступен: SQLite FTS5 не поддерживается.'
}

function saveBlocked(context: CommandContext): string | undefined {
  const reason = editable(context)
  if (reason) return reason
  if (context.currentSaving) return 'Дождитесь завершения сохранения.'
  if (context.currentConflict) return 'Разрешите конфликт версий.'
  if (context.currentMissing) return 'Исходный файл недоступен.'
  if (context.currentUncertain) return 'Результат сохранения не подтверждён.'
  if (!context.currentDirty && !context.currentPendingCell) return 'Нет изменений для сохранения.'
  return undefined
}

export const APP_COMMANDS: readonly CommandDefinition[] = [
  {
    id: 'app.palette', title: 'Палитра команд', keywords: 'команды действия поиск command palette',
    shortcut: 'Ctrl+Shift+P', category: 'Приложение',
    available: context => context.paletteOpen ? 'Палитра команд уже открыта.' : locked(context),
    run: context => context.openPalette(),
  },
  {
    id: 'vault.choose', title: 'Открыть папку', keywords: 'база профиль открыть выбрать папку vault',
    category: 'База', confirmation: 'guard',
    available: context => context.switching ? 'Дождитесь завершения текущей операции.' : undefined,
    run: context => context.chooseVault(),
  },
  {
    id: 'vault.close', title: 'Закрыть базу', keywords: 'закрыть база выход vault close',
    category: 'База', confirmation: 'guard',
    available: context => vault(context),
    run: context => context.closeVault(),
  },
  {
    id: 'explorer.toggle', title: 'Файлы', keywords: 'дерево файлы папки панель explorer',
    category: 'Вид',
    available: context => vault(context),
    run: context => context.toggleExplorer(),
  },
  {
    id: 'search.search', title: 'Поиск по базе', keywords: 'найти поиск содержимое текст search',
    shortcut: 'Ctrl+K', category: 'Поиск',
    available: context => searchable(context),
    run: context => context.openSearch('search'),
  },
  {
    id: 'search.names', title: 'Переход по имени', keywords: 'найти файл имя переход имена names',
    shortcut: 'Ctrl+P', category: 'Поиск',
    available: context => searchable(context),
    run: context => context.openSearch('names'),
  },
  {
    id: 'search.filters', title: 'Поиск с фильтрами', keywords: 'найти фильтр тег папка saved search',
    shortcut: 'Ctrl+Shift+F', category: 'Поиск',
    available: context => searchable(context),
    run: context => context.openSearch('filters'),
  },
  {
    id: 'file.create', title: 'Новая заметка', keywords: 'создать файл заметка new note',
    shortcut: 'Ctrl+N', category: 'Файлы',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      return context.gitReadOnly ? 'Запись приостановлена после Pull.' : undefined
    },
    run: context => context.create(false),
  },
  {
    id: 'file.createFolder', title: 'Новая папка', keywords: 'создать папка каталог folder',
    category: 'Файлы',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      return context.gitReadOnly ? 'Запись приостановлена после Pull.' : undefined
    },
    run: context => context.create(true),
  },
  {
    id: 'folder.refresh', title: 'Обновить папку', keywords: 'обновить дерево файлы refresh',
    category: 'Файлы',
    available: context => vault(context),
    run: context => context.refreshFolder(),
  },
  {
    id: 'overview.graph', title: 'Граф связей', keywords: 'обзор граф связи graph',
    category: 'Обзор', available: context => vault(context),
    run: context => context.openOverview('graph'),
  },
  {
    id: 'overview.tags', title: 'Облако тегов', keywords: 'обзор теги облако tags',
    category: 'Обзор', available: context => vault(context),
    run: context => context.openOverview('tags'),
  },
  {
    id: 'overview.collections', title: 'Подборки', keywords: 'обзор коллекции подборки collections',
    category: 'Обзор', available: context => vault(context),
    run: context => context.openOverview('collections'),
  },
  {
    id: 'overview.problems', title: 'Проблемы ссылок', keywords: 'обзор битые ссылки проблемы problems',
    category: 'Обзор', available: context => vault(context),
    run: context => context.openOverview('problems'),
  },
  {
    id: 'git.toggle', title: 'Git', keywords: 'git коммит история версии синхронизация',
    shortcut: 'Ctrl+Shift+G', category: 'Инструменты',
    available: context => vault(context),
    run: context => context.toggleGit(),
  },
  {
    id: 'assistant.toggle', title: 'Ассистент', keywords: 'ассистент чат ai помощник',
    shortcut: 'Ctrl+Shift+A', category: 'Инструменты',
    available: context => vault(context),
    run: context => context.toggleAssistant(),
  },
  {
    id: 'assistant.askSelection', title: 'Спросить о выделении', keywords: 'ассистент объясни выделенный текст',
    category: 'Инструменты',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      if (context.currentMode === 'read') return 'Выделение недоступно в режиме чтения.'
      const multiple = singleRange(context)
      if (multiple) return multiple
      return context.hasSelection ? undefined : 'Выделите текст в заметке.'
    },
    run: context => context.askAboutSelection(),
  },
  {
    id: 'refactor.commands', title: 'Операции с базой', keywords: 'рефакторинг замена тег заголовок свойство ссылки refactor',
    category: 'Инструменты', confirmation: 'dialog',
    available: context => vault(context),
    run: context => context.openRefactorCommands(),
  },
  {
    id: 'refactor.extract', title: 'Извлечь выделение в заметку', keywords: 'извлечь выделение фрагмент заметка ссылка extract',
    category: 'Рефакторинг',
    available: context => {
      const reason = editableMarkdown(context)
      if (reason) return reason
      if (context.selectionRangeCount > 1) return 'Извлечение поддерживает только один диапазон выделения.'
      return context.hasSelection ? undefined : 'Выделите непустой фрагмент заметки.'
    },
    run: context => context.openExtract(),
  },
  {
    id: 'refactor.merge', title: 'Объединить заметки', keywords: 'объединить слияние сборка заметка merge', category: 'Рефакторинг',
    available: context => vault(context),
    run: context => context.openMerge(),
  },
  {
    id: 'refactor.replace', title: 'Глобальная замена текста', keywords: 'замена regex регулярное выражение refactor replace',
    category: 'Инструменты', confirmation: 'dialog',
    available: context => vault(context),
    run: context => context.openGlobalReplace(),
  },
  {
    id: 'template.open', title: 'Создать по шаблону', keywords: 'шаблон заметка template',
    category: 'Заметки',
    available: context => vault(context),
    run: context => context.openTemplate(),
  },
  {
    id: 'daily.open', title: 'Открыть сегодня', keywords: 'ежедневная заметка сегодня daily',
    category: 'Заметки',
    available: context => vault(context),
    run: context => context.openToday(),
  },
  {
    id: 'capture.open', title: 'Быстрый захват', keywords: 'захват заметка capture',
    category: 'Заметки',
    available: context => vault(context),
    run: context => context.openCapture(),
  },
  {
    id: 'notes.settings', title: 'Настройки заметок', keywords: 'настройки заметки шаблоны ежедневные горячая клавиша',
    category: 'Настройки',
    available: context => vault(context),
    run: context => context.openNotesSettings(),
  },
  {
    id: 'export.note', title: 'Экспорт заметки', keywords: 'печать pdf html экспорт export',
    category: 'Экспорт', confirmation: 'dialog',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      return context.canExportNote ? undefined : 'Откройте сохранённую заметку Markdown.'
    },
    run: context => context.openExport('note'),
  },
  {
    id: 'export.site', title: 'Автономный сайт', keywords: 'экспорт сайт html offline site',
    category: 'Экспорт', confirmation: 'dialog',
    available: context => vault(context),
    run: context => context.openExport('site'),
  },
  {
    id: 'privacy.settings', title: 'Приватные папки', keywords: 'приватность исключения папки privacy',
    category: 'Настройки',
    available: context => vault(context),
    run: context => context.openPrivacySettings(),
  },
  {
    id: 'attachment.settings', title: 'Настройки вложений', keywords: 'вложения папка шаблон attachments settings',
    category: 'Настройки',
    available: context => vault(context),
    run: context => context.openAttachmentSettings(),
  },
  {
    id: 'attachments.toggle', title: 'Вложения', keywords: 'вложения файлы панель attachments',
    category: 'Вид',
    available: context => vault(context),
    run: context => context.showAttachmentPanel(),
  },
  {
    id: 'autosave.settings', title: 'Настройки автосохранения', keywords: 'автосохранение настройки autosave',
    category: 'Настройки',
    available: context => vault(context),
    run: context => context.openAutoSaveSettings(),
  },
  {
    id: 'renderer.settings', title: 'Рендереры', keywords: 'рендер диаграммы plantuml graphviz mermaid настройки',
    category: 'Настройки',
    available: context => vault(context),
    run: context => context.openRendererSettings(),
  },
  {
    id: 'recovery.toggle', title: 'Восстановление', keywords: 'черновики восстановление recovery drafts',
    category: 'Вид',
    available: context => vault(context),
    run: context => context.toggleRecovery(),
  },
  {
    id: 'diagnostics.open', title: 'Диагностика', keywords: 'диагностика отчет проблемы diagnostics',
    category: 'Инструменты',
    available: context => vault(context),
    run: context => context.openDiagnostics(),
  },
  {
    id: 'index.rebuild', title: 'Перестроить индекс', keywords: 'индекс перестроить fts5 поиск',
    category: 'Поиск',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      if (!context.fts5) return 'Поиск недоступен: SQLite FTS5 не поддерживается.'
      if (context.indexSchemaUnsupported) return 'Индекс создан более новой версией.'
      return context.indexRunning ? 'Индексация уже выполняется.' : undefined
    },
    run: context => context.indexAction(true),
  },
  {
    id: 'index.cancel', title: 'Отменить индексацию', keywords: 'индекс отменить индексация',
    category: 'Поиск',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      if (!context.fts5) return 'Поиск недоступен: SQLite FTS5 не поддерживается.'
      return context.indexRunning ? undefined : 'Индексация не выполняется.'
    },
    run: context => context.indexAction(false),
  },
  {
    id: 'area.openBeside', title: 'Область рядом', keywords: 'разделить область вкладка split beside',
    shortcut: 'Ctrl+Shift+\\', category: 'Область',
    available: context => current(context),
    run: context => context.openAreaBeside(),
  },
  {
    id: 'area.close', title: 'Закрыть область', keywords: 'закрыть область разделить split',
    shortcut: 'Ctrl+Alt+W', category: 'Область',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      return context.areaCount > 1 ? undefined : 'Открыта только одна область.'
    },
    run: context => context.closeFocusedArea(),
  },
  {
    id: 'area.focusPrev', title: 'Предыдущая область', keywords: 'область фокус переключить previous',
    shortcut: 'Ctrl+Alt+ArrowLeft', category: 'Область',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      return context.areaCount > 1 ? undefined : 'Открыта только одна область.'
    },
    run: context => context.focusAreaOffset(-1),
  },
  {
    id: 'area.focusNext', title: 'Следующая область', keywords: 'область фокус переключить next',
    shortcut: 'Ctrl+Alt+ArrowRight', category: 'Область',
    available: context => {
      const reason = vault(context)
      if (reason) return reason
      return context.areaCount > 1 ? undefined : 'Открыта только одна область.'
    },
    run: context => context.focusAreaOffset(1),
  },
  {
    id: 'document.save', title: 'Сохранить заметку', keywords: 'сохранить файл запись save',
    shortcut: 'Ctrl+S', category: 'Документ',
    available: context => saveBlocked(context),
    run: context => context.saveDocument(),
  },
  {
    id: 'document.close', title: 'Закрыть вкладку', keywords: 'закрыть вкладка документ close',
    shortcut: 'Ctrl+W', category: 'Документ', confirmation: 'guard',
    available: context => current(context),
    run: context => context.closeCurrentTab(),
  },
  {
    id: 'document.mode.read', title: 'Режим чтения', keywords: 'чтение просмотр read режим',
    category: 'Документ',
    available: context => current(context),
    run: context => context.setMode('read'),
  },
  {
    id: 'document.mode.edit', title: 'Режим правки', keywords: 'редактировать исходник edit режим',
    category: 'Документ',
    available: context => editable(context),
    run: context => context.setMode('edit'),
  },
  {
    id: 'document.toggleEdit', title: 'Переключить чтение и правку', keywords: 'режим чтение правка edit',
    shortcut: 'Ctrl+E', category: 'Документ',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      if (context.gitReadOnly && context.currentMode === 'read') return 'Запись приостановлена после Pull.'
      if (context.currentMode !== 'read' && context.currentReadOnly) return 'Заметка доступна только для чтения.'
      return undefined
    },
    run: context => context.toggleEditMode(),
  },
  {
    id: 'document.mode.live', title: 'Живой предпросмотр', keywords: 'живой предпросмотр live режим',
    category: 'Документ',
    available: context => editableMarkdown(context),
    run: context => context.setMode('live'),
  },
  {
    id: 'document.mode.split', title: 'Рядом', keywords: 'рядом предпросмотр split режим',
    category: 'Документ',
    available: context => editable(context),
    run: context => context.setMode('split'),
  },
  {
    id: 'document.favoriteToggle', title: 'Добавить или убрать из избранного', keywords: 'избранное звезда favorite',
    category: 'Документ',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      return context.currentMarkdown ? undefined : 'Команда доступна только для заметок Markdown.'
    },
    run: context => context.toggleFavorite(),
  },
  {
    id: 'document.noteLinks', title: 'Сведения о заметке', keywords: 'сведения обратные ссылки оглавление backlinks',
    category: 'Документ',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      return context.currentMarkdown ? undefined : 'Команда доступна только для заметок Markdown.'
    },
    run: context => context.toggleNoteLinks(),
  },
  {
    id: 'document.noteGraph', title: 'Граф заметки', keywords: 'граф заметки связи graph',
    category: 'Документ',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      return context.currentMarkdown ? undefined : 'Команда доступна только для заметок Markdown.'
    },
    run: context => context.openNoteGraph(),
  },
  {
    id: 'document.insertImage', title: 'Вставить изображение', keywords: 'изображение картинка вставить attachment',
    category: 'Документ',
    available: context => editableMarkdown(context) ?? singleRange(context),
    run: context => context.importImage(),
  },
  {
    id: 'document.attachFiles', title: 'Вложить файлы', keywords: 'вложить файл attachment',
    category: 'Документ',
    available: context => editableMarkdown(context) ?? singleRange(context),
    run: context => context.startPickedImport(),
  },
  {
    id: 'document.imageParams', title: 'Параметры изображения', keywords: 'изображение размер подпись',
    category: 'Документ',
    available: context => editableMarkdown(context) ?? singleRange(context),
    run: context => context.openImageParamsAtSelection(),
  },
  {
    id: 'document.insertTable', title: 'Вставить таблицу', keywords: 'таблица markdown table',
    category: 'Документ',
    available: context => {
      const reason = editableMarkdown(context) ?? singleRange(context)
      if (reason) return reason
      return context.currentMode === 'live' ? undefined : 'Команда доступна в режиме живого предпросмотра.'
    },
    run: context => context.insertTable(),
  },
  {
    id: 'document.insertBases', title: 'Вставить Atlas Bases', keywords: 'atlas bases запрос таблица представление',
    category: 'Документ',
    available: context => editableMarkdown(context) ?? singleRange(context),
    run: context => context.openBasesCreate(),
  },
  {
    id: 'document.openWindow', title: 'Отдельное окно', keywords: 'окно монитор редактор window',
    category: 'Документ',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      if (context.currentConflict) return 'Сначала разрешите конфликт документа.'
      if (context.currentMissing) return 'Исходный файл недоступен.'
      if (context.currentUncertain) return 'Результат сохранения не подтверждён.'
      if (context.currentPendingCell) return 'Подтвердите или отмените правку ячейки.'
      return undefined
    },
    run: context => context.openEditorWindow(),
  },
  {
    id: 'editor.tableOfContents', title: 'Оглавление', keywords: 'оглавление содержание toc обновить вставить',
    category: 'Документ',
    available: context => editableMarkdown(context) ?? singleRange(context),
    run: context => context.updateTableOfContents(),
  },
  {
    id: 'document.copy', title: 'Сохранить копию', keywords: 'копия скопировать текст save copy',
    category: 'Документ', confirmation: 'dialog',
    available: context => current(context),
    run: context => context.copyCurrent(),
  },
  {
    id: 'navigation.back', title: 'Назад', keywords: 'назад история переход предыдущая позиция back',
    shortcut: 'Alt+ArrowLeft', category: 'Навигация',
    available: context => current(context) ?? (context.canGoBack ? undefined : 'Нет предыдущих переходов.'),
    run: context => context.navigateHistory(-1),
  },
  {
    id: 'navigation.forward', title: 'Вперёд', keywords: 'вперёд история переход следующая позиция forward',
    shortcut: 'Alt+ArrowRight', category: 'Навигация',
    available: context => current(context) ?? (context.canGoForward ? undefined : 'Нет переходов вперёд.'),
    run: context => context.navigateHistory(1),
  },
  {
    id: 'bookmarks.open', title: 'Закладки', keywords: 'закладки список переход bookmark', category: 'Навигация',
    available: context => vault(context),
    run: context => context.openBookmarks(),
  },
  {
    id: 'history.open', title: 'Локальная история', keywords: 'история версии снимки восстановление сравнение history local', category: 'Документ',
    available: context => current(context),
    run: context => context.openHistory(),
  },
  {
    id: 'bookmark.addLine', title: 'Добавить закладку строки', keywords: 'закладка строка bookmark line', category: 'Навигация',
    available: context => current(context),
    run: context => context.addBookmark('line'),
  },
  {
    id: 'bookmark.addHeading', title: 'Добавить закладку раздела', keywords: 'закладка раздел заголовок bookmark heading', category: 'Навигация',
    available: context => current(context),
    run: context => context.addBookmark('heading'),
  },
  {
    id: 'link.previewAtCursor', title: 'Предпросмотр ссылки под курсором', keywords: 'ссылка предпросмотр фрагмент link preview',
    shortcut: 'Ctrl+Shift+L', category: 'Навигация',
    available: context => {
      const reason = current(context)
      if (reason) return reason
      if (!context.currentMarkdown) return 'Команда доступна только для заметок Markdown.'
      return context.currentMode === 'read' ? 'В режиме чтения используйте ссылки предпросмотра.' : undefined
    },
    run: context => context.previewLinkAtCursor(),
  },
  {
    id: 'workspaceSets.open', title: 'Рабочие пространства', keywords: 'пространства наборы раскладки сохранить workspace sets',
    category: 'Вид',
    available: context => vault(context),
    run: context => context.openWorkspaceSets(),
  },
  {
    id: 'writing.open', title: 'Проверка текста', keywords: 'проверка текст разметка орфография словарь форматирование writing spelling',
    category: 'Документ',
    available: context => current(context),
    run: context => context.openWriting(),
  },
  {
    id: 'zen.toggle', title: 'Zen — полноэкранный режим', keywords: 'zen полноэкранный режим фокус панели fullscreen',
    shortcut: 'F11', category: 'Вид',
    available: context => current(context),
    run: context => context.toggleZen(),
  },
]

export function shortcutFromEvent(event: KeyboardEvent): string | undefined {
  if (event.metaKey || event.altKey && !event.ctrlKey) {
    if (event.altKey && !event.metaKey && !event.ctrlKey && (event.code === 'ArrowLeft' || event.code === 'ArrowRight')) {
      return 'Alt+' + event.code
    }
    return undefined
  }
  if (!event.ctrlKey) {
    if (event.code === 'F11' || event.key === 'F11') return 'F11'
    return undefined
  }
  let code = event.code
  if (!code || code === 'Unidentified') {
    if (/^[a-z]$/iu.test(event.key)) code = 'Key' + event.key.toUpperCase()
    else if (/^[0-9]$/.test(event.key)) code = 'Digit' + event.key
    else code = event.key
  }
  let key = code
  if (code.startsWith('Key')) key = code.slice(3)
  else if (code.startsWith('Digit')) key = code.slice(5)
  else if (code === 'Backslash') key = '\\'
  const parts = ['Ctrl']
  if (event.shiftKey) parts.push('Shift')
  if (event.altKey) parts.push('Alt')
  parts.push(key)
  return parts.join('+')
}

export function createCommandRegistry(
  definitions: readonly CommandDefinition[],
  context: CommandContext,
): CommandRegistry {
  const byId = new Map<string, CommandDefinition>()
  const byShortcut = new Map<string, CommandDefinition>()
  for (const definition of definitions) {
    if (byId.has(definition.id)) throw new Error('Duplicate command id: ' + definition.id)
    byId.set(definition.id, definition)
    if (definition.shortcut) {
      if (byShortcut.has(definition.shortcut)) {
        throw new Error('Duplicate command shortcut: ' + definition.shortcut)
      }
      byShortcut.set(definition.shortcut, definition)
    }
  }
  const check = (id: string, token?: string, staleMessage?: string): CommandResult => {
    if (token !== undefined && context.contextToken() !== token) {
      return { ok: false, message: staleMessage ?? 'Контекст изменился. Откройте палитру команд заново.' }
    }
    const definition = byId.get(id)
    if (!definition) return { ok: false, message: 'Команда не найдена.' }
    const reason = definition.available(context)
    if (reason) return { ok: false, message: reason }
    return { ok: true }
  }
  return {
    items() {
      return definitions.map(definition => {
        const reason = definition.available(context)
        return {
          id: definition.id, title: definition.title, keywords: definition.keywords,
          shortcut: definition.shortcut, category: definition.category,
          confirmation: definition.confirmation, available: !reason, reason,
        }
      })
    },
    matchShortcut(event) {
      if (event.metaKey || (!event.code && !event.key)) return
      const shortcut = shortcutFromEvent(event)
      return shortcut ? byShortcut.get(shortcut) : undefined
    },
    check,
    async execute(id, token, staleMessage) {
      const result = check(id, token, staleMessage)
      if (!result.ok) return result
      try {
        await byId.get(id)!.run(context)
        return { ok: true }
      } catch (reason) {
        return { ok: false, message: reason instanceof Error ? reason.message : 'Не удалось выполнить команду.' }
      }
    },
  }
}
