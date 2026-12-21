import { describe, expect, it, vi } from 'vitest'
import {
  APP_COMMANDS, createCommandRegistry, shortcutFromEvent, type CommandContext,
} from '../src/features/commands/catalog'

const expectedActions = [
  'app.palette', 'assistant.askSelection', 'assistant.toggle', 'attachment.settings', 'attachments.toggle',
  'autosave.settings', 'area.close', 'area.focusNext', 'area.focusPrev', 'area.openBeside',
  'capture.open', 'daily.open', 'diagnostics.open', 'document.attachFiles', 'document.close',
  'document.copy', 'document.favoriteToggle', 'document.imageParams', 'document.insertBases',
  'document.insertImage', 'document.insertTable', 'document.mode.edit', 'document.mode.live',
  'document.mode.read', 'document.mode.split', 'document.noteGraph', 'document.noteLinks',
  'document.openWindow', 'document.save', 'document.toggleEdit', 'explorer.toggle', 'export.note',
  'export.site', 'file.create', 'file.createFolder', 'folder.refresh', 'git.toggle', 'index.cancel',
  'index.rebuild', 'notes.settings', 'overview.collections', 'overview.graph', 'overview.problems',
  'overview.tags', 'privacy.settings', 'recovery.toggle', 'refactor.commands', 'refactor.replace',
  'renderer.settings', 'search.filters', 'search.names', 'search.search', 'template.open',
  'vault.choose', 'vault.close', 'workspaceSets.open', 'zen.toggle', 'navigation.back', 'navigation.forward',
  'bookmarks.open', 'bookmark.addLine', 'bookmark.addHeading', 'link.previewAtCursor',
  'editor.tableOfContents', 'writing.open', 'refactor.extract', 'refactor.merge', 'history.open',
]

function fakeContext(overrides: Partial<CommandContext> = {}): CommandContext {
  const noop = vi.fn()
  const context: CommandContext = {
    hasVault: true, switching: false, workspaceLocked: false, fts5: true, indexRunning: false,
    indexSchemaUnsupported: false, gitReadOnly: false, hasCurrent: true, currentReadOnly: false,
    currentMarkdown: true, currentDirty: true, currentSaving: false, currentPendingCell: false,
    currentConflict: false, currentMissing: false, currentUncertain: false, currentMode: 'edit',
    canExportNote: true, hasSelection: true, paletteOpen: false, zen: false, areaCount: 1,
    canGoBack: true, canGoForward: true, selectionRangeCount: 1,
    contextToken: () => 'token-1',
    chooseVault: noop, closeVault: noop, toggleExplorer: noop, toggleGit: noop,
    toggleAssistant: noop, openRefactorCommands: noop, openGlobalReplace: noop, openExtract: noop, openMerge: noop,
    openHistory: noop, openTemplate: noop,
    openToday: noop, openCapture: noop, openNotesSettings: noop, openExport: noop,
    openPrivacySettings: noop, openAttachmentSettings: noop, showAttachmentPanel: noop,
    openAutoSaveSettings: noop, openRendererSettings: noop, toggleRecovery: noop, openDiagnostics: noop,
    openSearch: noop, create: noop, refreshFolder: noop, openOverview: noop, saveDocument: noop,
    closeCurrentTab: noop, setMode: noop, toggleEditMode: noop, openAreaBeside: noop,
    closeFocusedArea: noop, focusAreaOffset: noop, openEditorWindow: noop, importImage: noop,
    startPickedImport: noop, openImageParamsAtSelection: noop, insertTable: noop,
    openBasesCreate: noop, askAboutSelection: noop, toggleFavorite: noop, toggleNoteLinks: noop,
    openNoteGraph: noop, copyCurrent: noop, openPalette: noop, openWorkspaceSets: noop, navigateHistory: noop,
    openBookmarks: noop, addBookmark: noop, previewLinkAtCursor: noop, updateTableOfContents: noop,
    openWriting: noop, toggleZen: noop, indexAction: noop,
    ...overrides,
  }
  return context
}

function keyEvent(overrides: Partial<KeyboardEvent>): KeyboardEvent {
  return {
    ctrlKey: false, shiftKey: false, altKey: false, metaKey: false,
    code: '', key: '', ...overrides,
  } as KeyboardEvent
}

describe('Каталог команд', () => {
  it('содержит все пользовательские действия без повторных ID и сочетаний', () => {
    const ids = APP_COMMANDS.map(command => command.id)
    expect(new Set(ids).size).toBe(ids.length)
    expect([...ids].sort()).toEqual([...expectedActions].sort())
    const shortcuts = APP_COMMANDS.map(command => command.shortcut).filter(Boolean)
    expect(new Set(shortcuts).size).toBe(shortcuts.length)
    expect(() => createCommandRegistry(APP_COMMANDS, fakeContext())).not.toThrow()
    expect(() => createCommandRegistry([...APP_COMMANDS, APP_COMMANDS[0]!], fakeContext()))
      .toThrow(/Duplicate command id/)
  })

  it('распознаёт сочетания по физическому коду клавиши на русской раскладке', () => {
    const registry = createCommandRegistry(APP_COMMANDS, fakeContext())
    const palette = keyEvent({ ctrlKey: true, shiftKey: true, code: 'KeyP', key: 'з' })
    expect(shortcutFromEvent(palette)).toBe('Ctrl+Shift+P')
    expect(registry.matchShortcut(palette)?.id).toBe('app.palette')
    expect(registry.matchShortcut(keyEvent({ ctrlKey: true, code: 'KeyP', key: 'з' }))?.id).toBe('search.names')
    expect(registry.matchShortcut(keyEvent({ ctrlKey: true, code: 'KeyK', key: 'л' }))?.id).toBe('search.search')
    expect(registry.matchShortcut(keyEvent({ ctrlKey: true, shiftKey: true, code: 'Backslash', key: '\\' }))?.id)
      .toBe('area.openBeside')
    expect(registry.matchShortcut(keyEvent({ ctrlKey: true, altKey: true, code: 'ArrowLeft', key: 'ArrowLeft' }))?.id)
      .toBe('area.focusPrev')
    expect(registry.matchShortcut(keyEvent({ ctrlKey: true, code: 'KeyZ', key: 'я' }))).toBeUndefined()
    expect(registry.matchShortcut(keyEvent({ code: 'F11', key: 'F11' }))?.id).toBe('zen.toggle')
  })

  it('сообщает причину недоступности и не вызывает обработчик', async () => {
    const openSearch = vi.fn()
    const context = fakeContext({
      hasVault: false, hasCurrent: false, fts5: false, openSearch, contextToken: () => 'token-1',
    })
    const registry = createCommandRegistry(APP_COMMANDS, context)
    const items = registry.items()
    expect(items.find(item => item.id === 'app.palette')).toMatchObject({ available: true })
    expect(items.find(item => item.id === 'search.names')).toMatchObject({
      available: false, reason: 'Откройте базу.',
    })
    const result = await registry.execute('search.names')
    expect(result).toEqual({ ok: false, message: 'Откройте базу.' })
    expect(openSearch).not.toHaveBeenCalled()
  })

  it('отклоняет команду при смене контекста и не обходит подтверждение', async () => {
    let token = 'token-1'
    const closeVault = vi.fn()
    const context = fakeContext({ closeVault, contextToken: () => token })
    const registry = createCommandRegistry(APP_COMMANDS, context)
    const definition = APP_COMMANDS.find(command => command.id === 'vault.close')
    const closeTab = APP_COMMANDS.find(command => command.id === 'document.close')
    expect(definition?.confirmation).toBe('guard')
    expect(closeTab?.confirmation).toBe('guard')
    token = 'token-2'
    const stale = await registry.execute('vault.close', 'token-1')
    expect(stale.ok).toBe(false)
    expect(stale.message).toContain('Контекст изменился')
    expect(closeVault).not.toHaveBeenCalled()
    const fresh = await registry.execute('vault.close', 'token-2')
    expect(fresh).toEqual({ ok: true })
    expect(closeVault).toHaveBeenCalledTimes(1)
  })

  it('передаёт ошибку обработчика без второго выполнения', async () => {
    const closeVault = vi.fn().mockRejectedValue(new Error('Закрытие отменено'))
    const registry = createCommandRegistry(APP_COMMANDS, fakeContext({ closeVault }))
    expect(await registry.execute('vault.close')).toEqual({ ok: false, message: 'Закрытие отменено' })
    expect(closeVault).toHaveBeenCalledTimes(1)
  })
})
