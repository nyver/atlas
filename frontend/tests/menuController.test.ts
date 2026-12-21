import { describe, expect, it, vi } from 'vitest'
import { APP_COMMANDS, createCommandRegistry, type CommandContext } from '../src/features/commands/catalog'
import { createMenuController, type MenuId, type MenuCloseReason } from '../src/features/commands/menuController'

function fakeContext(overrides: Partial<CommandContext> = {}): CommandContext {
  const noop = vi.fn()
  return {
    hasVault: true, switching: false, workspaceLocked: false, fts5: true, indexRunning: false,
    indexSchemaUnsupported: false, gitReadOnly: false, hasCurrent: true, currentReadOnly: false,
    currentMarkdown: true, currentDirty: true, currentSaving: false, currentPendingCell: false,
    currentConflict: false, currentMissing: false, currentUncertain: false, currentMode: 'live',
    canExportNote: true, hasSelection: false, paletteOpen: false, zen: false, areaCount: 1,
    canGoBack: true, canGoForward: true, selectionRangeCount: 1,
    contextToken: () => token,
    chooseVault: noop, closeVault: noop, toggleExplorer: noop, toggleGit: noop,
    toggleAssistant: noop, openRefactorCommands: noop, openGlobalReplace: noop, openExtract: noop, openMerge: noop,
    openHistory: noop, openTemplate: noop, openToday: noop, openCapture: noop, openNotesSettings: noop,
    openExport: noop, openPrivacySettings: noop, openAttachmentSettings: noop, showAttachmentPanel: noop,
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
}

let token = 'token-1'

function menuNames(): Record<MenuId, string> {
  return { project: 'Проект', overview: 'Обзор', insert: 'Вставка', document: 'Документ', mode: 'Режим документа' }
}

describe('Контроллер меню', () => {
  it('держит открытым не более одного меню и фиксирует токен контекста', () => {
    token = 'token-1'
    let changes: [MenuId, MenuCloseReason][] = []
    const registry = createCommandRegistry(APP_COMMANDS, fakeContext())
    const controller = createMenuController({
      registry, contextToken: () => token, menuName: id => menuNames()[id],
      onClosed: (menu, reason) => changes.push([menu, reason]),
    })
    controller.toggle('project')
    expect(controller.openMenu.value).toBe('project')
    expect(controller.menuToken.value).toBe('token-1')
    controller.toggle('overview')
    expect(controller.openMenu.value).toBe('overview')
    expect(controller.isOpen('project')).toBe(false)
    expect(changes).toEqual([['project', 'programmatic']])
    controller.toggle('overview')
    expect(controller.openMenu.value).toBeUndefined()
    changes = []
  })

  it('выполняет доступную команду ровно один раз и игнорирует выбор после закрытия', async () => {
    token = 'token-1'
    const openOverview = vi.fn()
    const beforeExecute = vi.fn(async () => undefined)
    const denied = vi.fn()
    const registry = createCommandRegistry(APP_COMMANDS, fakeContext({ openOverview }))
    const controller = createMenuController({
      registry, contextToken: () => token, menuName: id => menuNames()[id], beforeExecute, onDenied: denied,
    })
    controller.open('overview')
    const first = controller.select('overview', 'overview.tags')
    const duplicate = controller.select('overview', 'overview.tags')
    expect(await duplicate).toBeUndefined()
    expect(await first).toEqual({ ok: true })
    expect(beforeExecute).toHaveBeenCalledTimes(1)
    expect(openOverview).toHaveBeenCalledTimes(1)
    expect(openOverview).toHaveBeenCalledWith('tags')
    expect(denied).not.toHaveBeenCalled()
    expect(await controller.select('overview', 'overview.tags')).toBeUndefined()
    expect(openOverview).toHaveBeenCalledTimes(1)
  })

  it('блокирует запуск при смене цели или прав и называет меню в причине отказа', async () => {
    token = 'token-1'
    const saveDocument = vi.fn()
    const denied = vi.fn()
    const closed: [MenuId, MenuCloseReason][] = []
    const registry = createCommandRegistry(APP_COMMANDS, fakeContext({ saveDocument }))
    const controller = createMenuController({
      registry, contextToken: () => token, menuName: id => menuNames()[id],
      onDenied: denied, onClosed: (menu, reason) => closed.push([menu, reason]),
    })
    controller.open('document')
    token = 'token-2'
    expect(controller.closeIfContextChanged()).toBe(true)
    expect(controller.openMenu.value).toBeUndefined()
    expect(closed).toEqual([['document', 'context']])
    expect(await controller.select('document', 'document.save')).toBeUndefined()
    expect(saveDocument).not.toHaveBeenCalled()

    controller.open('document')
    token = 'token-3'
    const result = await controller.select('document', 'document.save')
    expect(result).toEqual({
      ok: false, message: 'Контекст изменился. Откройте меню «Документ» заново.',
    })
    expect(saveDocument).not.toHaveBeenCalled()
    expect(denied).toHaveBeenCalledWith('Контекст изменился. Откройте меню «Документ» заново.')
  })

  it('повторно проверяет контекст после обновления DOM и показывает причину недоступности', async () => {
    token = 'token-1'
    const saveDocument = vi.fn()
    const denied = vi.fn()
    const context = fakeContext({ saveDocument })
    const registry = createCommandRegistry(APP_COMMANDS, context)
    const controller = createMenuController({
      registry, contextToken: () => token, menuName: id => menuNames()[id],
      onDenied: denied, beforeExecute: async () => { token = 'token-2' },
    })
    controller.open('document')
    const result = await controller.select('document', 'document.save')
    expect(result).toEqual({
      ok: false, message: 'Контекст изменился. Откройте меню «Документ» заново.',
    })
    expect(saveDocument).not.toHaveBeenCalled()
    expect(denied).toHaveBeenLastCalledWith('Контекст изменился. Откройте меню «Документ» заново.')

    token = 'token-3'
    context.currentDirty = false
    controller.open('document')
    const unavailable = await controller.select('document', 'document.save')
    expect(unavailable).toEqual({ ok: false, message: 'Нет изменений для сохранения.' })
    expect(denied).toHaveBeenLastCalledWith('Нет изменений для сохранения.')
    expect(saveDocument).not.toHaveBeenCalled()
  })
})
