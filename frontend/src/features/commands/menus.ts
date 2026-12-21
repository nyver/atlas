// Menu composition for the main window. Every item references an APP_COMMANDS
// identifier so availability, confirmation flows and execution stay shared with
// the command palette.

export interface MenuSectionDefinition {
  id: string
  title: string
  commands: readonly string[]
}

export interface ActionMenuItem {
  id: string
  title: string
  shortcut?: string
  titleAttr?: string
  disabled: boolean
  reason?: string
  role?: 'menuitem' | 'menuitemradio' | 'menuitemcheckbox'
  checked?: boolean
}

export interface ActionMenuSection {
  id: string
  title?: string
  items: ActionMenuItem[]
}

export const INSERT_MENU_COMMANDS = [
  'document.insertImage', 'document.attachFiles', 'document.imageParams',
  'document.insertTable', 'document.insertBases',
] as const

export const PROJECT_MENU_SECTIONS: readonly MenuSectionDefinition[] = [
  {
    id: 'project-create',
    title: 'Создание',
    commands: ['template.open', 'daily.open', 'capture.open'],
  },
  {
    id: 'project-workspace',
    title: 'Рабочая область',
    commands: ['workspaceSets.open', 'bookmarks.open', 'attachments.toggle'],
  },
  {
    id: 'project-tools',
    title: 'Инструменты',
    commands: ['refactor.commands', 'export.site', 'recovery.toggle'],
  },
  {
    id: 'project-settings',
    title: 'Настройки',
    commands: ['autosave.settings', 'notes.settings', 'privacy.settings', 'attachment.settings', 'renderer.settings'],
  },
  {
    id: 'project-vault',
    title: 'База',
    commands: ['vault.choose', 'vault.close'],
  },
]

export const PROJECT_COMPACT_WORKSPACE_COMMANDS = ['explorer.toggle', 'git.toggle'] as const
export const DIRECT_TOP_COMMANDS = ['app.palette', 'search.search', 'explorer.toggle', 'git.toggle', 'assistant.toggle'] as const

export function projectMenuSections(compact: boolean): MenuSectionDefinition[] {
  return PROJECT_MENU_SECTIONS.map(section => ({
    ...section,
    commands: compact && section.id === 'project-workspace'
      ? [...section.commands, ...PROJECT_COMPACT_WORKSPACE_COMMANDS]
      : [...section.commands],
  }))
}

export const OVERVIEW_MENU_SECTIONS: readonly MenuSectionDefinition[] = [
  {
    id: 'overview-vault',
    title: 'Вся база',
    commands: ['overview.graph', 'overview.tags', 'overview.collections', 'overview.problems'],
  },
]

export const INSERT_MENU_SECTIONS: readonly MenuSectionDefinition[] = [
  {
    id: 'insert-content',
    title: 'Содержимое',
    commands: INSERT_MENU_COMMANDS,
  },
]

export const DOCUMENT_MENU_SECTIONS: readonly MenuSectionDefinition[] = [
  {
    id: 'document-note',
    title: 'Заметка',
    commands: ['document.noteLinks', 'document.noteGraph', 'document.favoriteToggle', 'assistant.askSelection'],
  },
  {
    id: 'document-text',
    title: 'Работа с текстом',
    commands: ['writing.open', 'history.open', 'export.note'],
  },
  {
    id: 'document-view',
    title: 'Вид',
    commands: ['area.openBeside', 'document.openWindow', 'zen.toggle'],
  },
]

export const DOCUMENT_INSERT_SECTION: MenuSectionDefinition = {
  id: 'document-insert',
  title: 'Вставка',
  commands: INSERT_MENU_COMMANDS,
}

export function documentMenuSections(includeInsert: boolean): MenuSectionDefinition[] {
  const sections = DOCUMENT_MENU_SECTIONS.map(section => ({ ...section, commands: [...section.commands] }))
  return includeInsert
    ? [{ ...DOCUMENT_INSERT_SECTION, commands: [...DOCUMENT_INSERT_SECTION.commands] }, ...sections]
    : sections
}

export const DOCUMENT_MARKDOWN_ONLY_COMMANDS = [
  'document.noteLinks', 'document.noteGraph', 'document.favoriteToggle',
] as const

export const MODE_COMMANDS = [
  'document.mode.read', 'document.mode.edit', 'document.mode.live', 'document.mode.split',
] as const

export const MODE_LABELS: Record<string, string> = {
  'document.mode.read': 'Чтение',
  'document.mode.edit': 'Правка',
  'document.mode.live': 'Живой предпросмотр',
  'document.mode.split': 'Рядом',
}

export const MODE_SHORT_LABELS: Record<string, string> = {
  'document.mode.read': 'Чтение',
  'document.mode.edit': 'Правка',
  'document.mode.live': 'Живой',
  'document.mode.split': 'Рядом',
}

export function modeCommandFromValue(mode: string | undefined): string {
  switch (mode) {
    case 'edit': return 'document.mode.edit'
    case 'live': return 'document.mode.live'
    case 'split': return 'document.mode.split'
    default: return 'document.mode.read'
  }
}

// Short presentation labels used by the compact menus. Full command titles stay
// available through the command palette and item tooltips.
export const MENU_SHORT_LABELS: Record<string, string> = {
  'workspaceSets.open': 'Пространства',
  'refactor.commands': 'Операции',
  'document.noteLinks': 'Сведения',
  'writing.open': 'Проверка',
  'history.open': 'История',
  'zen.toggle': 'Zen',
}

export const MENU_TITLE_HINTS: Record<string, string> = {
  'workspaceSets.open': 'Рабочие пространства',
  'refactor.commands': 'Операции с базой',
  'document.noteLinks': 'Сведения о заметке',
  'writing.open': 'Проверка текста',
  'history.open': 'Локальная история',
  'zen.toggle': 'Zen — полноэкранный режим',
}

export function allMenuSectionCommands(sections: readonly MenuSectionDefinition[]): string[] {
  return sections.flatMap(section => [...section.commands])
}
