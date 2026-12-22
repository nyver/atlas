import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { undo } from '@codemirror/commands'
import type { EditorView } from '@codemirror/view'
import { bindings } from '../src/bridge'
import { app, vault } from '../wailsjs/go/models'
import { useWorkspace, type Tab } from '../src/features/workspace/store'
import { useAssistant } from '../src/features/assistant/store'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {
    constructor(readonly code: string, message: string, readonly retryable = false) {
      super(message)
    }
  },
  explanation: (error: unknown) => error instanceof Error ? error.message : 'Операцию не удалось завершить.',
  call: async (request: () => Promise<{ value?: unknown }>) => (await request()).value,
  autoCommitOutcome: () => undefined,
  bindings: new Proxy({} as Record<string, ReturnType<typeof vi.fn>>, {
    get: (target, name) => {
      if (typeof name !== 'string') return undefined
      target[name] ??= vi.fn().mockResolvedValue({ value: {} })
      return target[name]
    },
  }),
}))

const mocked = bindings as unknown as Record<string, ReturnType<typeof vi.fn>>

const session = () => new app.SessionInfo({
  sessionId: 's1', vaultId: 'v1', name: 'База', rootId: 'root', initialFileId: '', fts5: true,
  layout: { tabs: [], activeId: '', sidebarWidth: 280, assistantWidth: 360, missing: [] },
})

const doc = (fileId: string, path: string, text = 'текст') => ({
  fileId, path, revision: 'sha256:' + 'a'.repeat(64), text, bom: false, eol: 'LF',
  finalNewline: true, readOnly: false, readOnlyReason: '',
})

const node = (id: string, path: string, kind = 'note') => new vault.Node({
  id, name: path.split('/').at(-1) ?? path, path, kind, readOnly: false,
})

async function openTab(path: string, fileId = 'f1'): Promise<Tab> {
  const store = useWorkspace()
  mocked.ReadFile.mockResolvedValueOnce({ value: doc(fileId, path) })
  const tab = await store.openFile(fileId)
  if (!tab) throw new Error('tab not opened')
  return tab
}

it('десериализует предупреждение истории из ответа Wails', () => {
  const historyWarning = { code: 'HISTORY_INCOMPLETE', message: 'Не удалось записать версию', retryable: true }
  const receipt = app.SaveReceipt.createFrom({ fileId: 'f1', historyWarning })
  expect(receipt.historyWarning).toMatchObject(historyWarning)
})

describe('Автосохранение вкладок', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.useFakeTimers()
    const store = useWorkspace()
    store.active = session()
    store.applyAutoSaveSettings({ enabled: true, delaySeconds: 2 })
    mocked.SaveFile.mockImplementation(async (request: { editSeq: number; text: string }) => ({
      value: { fileId: 'f1', revision: 'sha256:' + 'b'.repeat(64), editSeq: request.editSeq, indexState: 'pendingRescan',
        text: request.text },
    }))
  })

  async function edit(store: ReturnType<typeof useWorkspace>, tab: Tab, insert: string, changed = true) {
    const state = store.state(tab)
    if (!state) throw new Error('state missing')
    const next = state.update({ changes: { from: state.doc.length, insert } }).state
    store.updateEditor(tab, next, changed)
    await vi.advanceTimersByTimeAsync(0)
  }

  it('отброшенный общий буфер не попадает в черновик или автосохранение', async () => {
    const store = useWorkspace()
    const tab = await openTab('A.md')
    store.openAreaWithView(tab)
    await edit(store, tab, ' правка')
    store.setAutoSavePaused(true)
    expect(await store.discard(tab)).toBe(true)
    store.closeTab(tab)
    store.setAutoSavePaused(false)
    await vi.advanceTimersByTimeAsync(3000)
    expect(store.text(store.tabs[0]!)).toBe('текст')
    expect(store.tabs[0]!.dirty).toBe(false)
    expect(mocked.PutDraft).not.toHaveBeenCalled()
    expect(mocked.SaveFile).not.toHaveBeenCalled()
  })

  it('записывает файл после паузы ввода с флагом auto', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' новая')
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1999)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    expect(mocked.SaveFile).toHaveBeenCalledWith(expect.objectContaining({ auto: true, text: 'текст новая' }))
    expect(tab.dirty).toBe(false)
  })

  it('явное сохранение отменяет ожидающий таймер автосохранения', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' правка')
    expect(await store.save(tab)).toBe(true)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    expect(mocked.SaveFile).toHaveBeenLastCalledWith(expect.objectContaining({ auto: false }))
    await vi.advanceTimersByTimeAsync(5000)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
  })

  it('пропускает автосохранение при конфликте версии на диске', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' правка')
    tab.disk = doc('f1', 'Заметка.md', 'внешняя версия')
    await vi.advanceTimersByTimeAsync(2000)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    expect(tab.dirty).toBe(true)
    expect(store.tabStatus(tab)).toBe('external')
  })

  it('ввод во время записи планирует следующее автосохранение', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    let release: (() => void) | undefined
    mocked.SaveFile.mockImplementationOnce(async (request: { editSeq: number; text: string }) => {
      await new Promise<void>(resolve => { release = resolve })
      return { value: { fileId: 'f1', revision: 'sha256:' + 'b'.repeat(64), editSeq: request.editSeq, indexState: 'pendingRescan', text: request.text } }
    })
    await edit(store, tab, ' первая')
    await vi.advanceTimersByTimeAsync(2000)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    await edit(store, tab, ' вторая')
    await vi.advanceTimersByTimeAsync(2000)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    release?.()
    await vi.advanceTimersByTimeAsync(0)
    expect(tab.dirty).toBe(true)
    await vi.advanceTimersByTimeAsync(2000)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(2)
    expect(mocked.SaveFile).toHaveBeenLastCalledWith(expect.objectContaining({ auto: true, text: 'текст первая вторая' }))
    expect(tab.dirty).toBe(false)
  })

  it('выключенная опция не запускает автосохранение', async () => {
    const store = useWorkspace()
    store.applyAutoSaveSettings({ enabled: false, delaySeconds: 2 })
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' правка')
    await vi.advanceTimersByTimeAsync(5000)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
  })

  it('явное сохранение записывает документ один раз и отменяет ожидающий черновик', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' правка')
    expect(await store.save(tab)).toBe(true)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    expect(mocked.SaveFile).toHaveBeenLastCalledWith(expect.objectContaining({ auto: false, text: 'текст правка' }))
    await vi.advanceTimersByTimeAsync(5000)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    expect(mocked.PutDraft).not.toHaveBeenCalled()
  })

  it('черновик записывается после паузы ввода', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' черновик')
    await vi.advanceTimersByTimeAsync(1999)
    expect(mocked.PutDraft).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(mocked.PutDraft).toHaveBeenCalledWith(expect.objectContaining({ text: 'текст черновик', editSeq: tab.editSeq }))
  })

  it('незавершённая ячейка блокирует явное и автоматическое сохранение', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    await edit(store, tab, ' правка')
    tab.pendingCell = {
      table: { from: 0, to: 0, source: '', rows: [], alignment: [] },
      row: 0, column: 0, value: 'не подтверждено', composing: false,
    }
    expect(await store.save(tab)).toBe(false)
    await vi.advanceTimersByTimeAsync(5000)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    expect(tab.dirty).toBe(true)
  })

  afterEach(() => {
    vi.useRealTimers()
  })
})

describe('Общий документ и несколько представлений', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.useFakeTimers()
    const store = useWorkspace()
    store.active = session()
    store.applyAutoSaveSettings({ enabled: true, delaySeconds: 2 })
    mocked.SaveFile.mockImplementation(async (request: { editSeq: number; text: string }) => ({
      value: { fileId: 'f1', revision: 'sha256:' + 'b'.repeat(64), editSeq: request.editSeq, indexState: 'pendingRescan' },
    }))
    mocked.PutDraft.mockResolvedValue({ value: {} })
    mocked.RefreshFile.mockResolvedValue({
      value: { ...doc('f1', 'Заметка.md', 'внешний текст'), revision: 'sha256:' + 'c'.repeat(64) },
    })
  })
  afterEach(() => { vi.useRealTimers() })

  function insert(store: ReturnType<typeof useWorkspace>, tab: Tab, position: number, text: string) {
    const current = store.state(tab)!
    const transaction = current.update({
      changes: { from: position, insert: text },
      selection: { anchor: position + text.length },
    })
    store.updateEditor(tab, transaction.state, true, [transaction.changes])
  }

  function moveSelection(store: ReturnType<typeof useWorkspace>, tab: Tab, head: number, anchor = head) {
    const current = store.state(tab)!
    store.updateEditor(tab, current.update({ selection: { anchor, head } }).state, false)
  }

  it('делит текст, историю, конфликт и один таймер при независимых выделениях', async () => {
    const store = useWorkspace()
    const first = await openTab('Заметка.md')
    const second = store.openView(first)!
    expect(second.key).not.toBe(first.key)
    expect(second.docKey).toBe(first.docKey)
    expect(store.tabs).toHaveLength(2)

    moveSelection(store, first, 2)
    moveSelection(store, second, 4, 1)
    expect(store.state(first)!.selection.main.head).toBe(2)
    expect(store.state(second)!.selection.main.head).toBe(4)
    expect(store.state(second)!.selection.main.anchor).toBe(1)

    insert(store, first, 5, ' А')
    expect(store.text(first)).toBe('текст А')
    expect(store.text(second)).toBe('текст А')
    expect(store.state(second)!.selection.main.head).toBe(4)
    expect(store.state(first)!.selection.main.head).toBe(7)

    // History is shared: undo issued from the second view reverts the edit made in the first.
    const adapter = {
      get state() { return store.state(second)! },
      dispatch(transaction: {
        state: NonNullable<ReturnType<typeof store.state>>
        docChanged: boolean
        changes: { mapPos(position: number, assoc?: number): number }
      }) {
        store.updateEditor(second, transaction.state, transaction.docChanged,
          transaction.docChanged ? [transaction.changes] : undefined)
      },
    }
    expect(undo(adapter as unknown as EditorView)).toBe(true)
    expect(store.text(first)).toBe('текст')
    expect(store.text(second)).toBe('текст')

    // One draft timer and one autosave timer per document, even with two views.
    insert(store, second, 5, ' Б')
    insert(store, first, 7, ' В')
    await vi.advanceTimersByTimeAsync(1999)
    expect(mocked.PutDraft).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(mocked.PutDraft).toHaveBeenCalledTimes(1)
    expect(mocked.PutDraft).toHaveBeenLastCalledWith(expect.objectContaining({ text: 'текст Б В' }))
    await vi.advanceTimersByTimeAsync(2000)
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)

    // A disk conflict belongs to the document and is visible from both views.
    insert(store, first, 0, 'X')
    await store.checkDisk()
    expect(first.disk?.text).toBe('внешний текст')
    expect(second.disk?.text).toBe('внешний текст')
    expect(store.tabStatus(first)).toBe('external')
    expect(store.tabStatus(second)).toBe('external')
  })

  it('сохраняет целевую область при завершении запроса после смены фокуса', async () => {
    const store = useWorkspace()
    const first = await openTab('Заметка.md', 'f1')
    const secondArea = store.openAreaWithView(first)!
    expect(store.focusedAreaId).toBe(secondArea.id)
    store.focusArea('main')
    expect(store.current?.key).toBe(first.key)

    mocked.ReadFile.mockResolvedValueOnce({ value: doc('f2', 'Вторая.md', 'вторая') })
    const opened = await store.openFileInArea('f2', secondArea.id)
    expect(opened).toBeDefined()
    expect(opened!.areaId).toBe(secondArea.id)
    expect(store.areas.find(area => area.id === secondArea.id)?.activeKey).toBe(opened!.key)
    expect(store.focusedAreaId).toBe('main')
    expect(store.current?.key).toBe(first.key)
    expect(store.tabs.find(tab => tab.key === opened!.key)?.path).toBe('Вторая.md')
    expect(store.documentOf(opened!)).not.toBe(store.documentOf(first))
  })

  it('блокирует запись при незавершённой ячейке в другом представлении', async () => {
    const store = useWorkspace()
    const first = await openTab('Заметка.md')
    const second = store.openView(first)!
    insert(store, first, 0, 'X')
    second.pendingCell = {
      table: { from: 0, to: 0, source: '', rows: [], alignment: [] },
      row: 0, column: 0, value: 'ввод', composing: false,
    }
    expect(await store.save(first)).toBe(false)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    second.pendingCell = undefined
    expect(await store.save(first)).toBe(true)
  })
})

describe('Раскладка и восстановление сессии', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    vi.useFakeTimers()
    mocked.ListDir.mockResolvedValue({ value: { items: [], nextCursor: '', skipped: 0 } })
    mocked.ListDrafts.mockResolvedValue({ value: { drafts: [], uncertain: [], unreadable: 0 } })
    mocked.RecentProfiles.mockResolvedValue({ value: [] })
    mocked.OperationsJournal.mockResolvedValue({ value: [] })
    mocked.AutoSaveSettings.mockResolvedValue({ value: { enabled: false, delaySeconds: 5 } })
    mocked.SaveLayout.mockResolvedValue({ value: {} })
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('записывает раскладку после изменений с задержкой и не пишет без изменений', async () => {
    const store = useWorkspace()
    store.active = session()
    await vi.advanceTimersByTimeAsync(6000)
    expect(mocked.SaveLayout).not.toHaveBeenCalled()

    const tab = await openTab('Заметка.md')
    const state = store.state(tab)!
    store.updateEditor(tab, state.update({ selection: { anchor: 2, head: 3 } }).state, false)
    store.rememberScroll(tab.key, 'editorScroll', 120)
    tab.mode = 'edit'
    await vi.advanceTimersByTimeAsync(0)
    await vi.advanceTimersByTimeAsync(4999)
    expect(mocked.SaveLayout).not.toHaveBeenCalled()
    await vi.advanceTimersByTimeAsync(1)
    expect(mocked.SaveLayout).toHaveBeenCalledTimes(1)
    const layout = mocked.SaveLayout.mock.calls[0]![0].layout
    expect(layout.tabs[0]).toMatchObject({ fileId: 'f1', mode: 'edit', editorScroll: 120, cursor: 3, selectionAnchor: 2 })
    await vi.advanceTimersByTimeAsync(6000)
    expect(mocked.SaveLayout).toHaveBeenCalledTimes(1)

    const assistant = useAssistant()
    assistant.bind('s1')
    assistant.question = 'Неотправленный вопрос'
    assistant.mode = 'diagram'
    await store.saveLayout()
    const saved = mocked.SaveLayout.mock.calls.at(-1)![0].layout
    expect(saved.assistantDraft).toEqual({ question: 'Неотправленный вопрос', mode: 'diagram' })
  })

  it('восстанавливает режим, прокрутку, курсор с ограничением и черновик ассистента', async () => {
    const store = useWorkspace()
    const disk = doc('f1', 'Заметка.md', 'короткий')
    mocked.ReadFile.mockResolvedValue({ value: disk })
    const restored = new app.SessionInfo({
      sessionId: 's1', vaultId: 'v1', name: 'База', rootId: 'root', initialFileId: '', fts5: false,
      layout: {
        tabs: [{ fileId: 'f1', mode: 'edit', editorScroll: 120, previewScroll: 40, cursor: 5000, selectionAnchor: 2 }],
        activeId: 'f1', sidebarWidth: 280, assistantWidth: 360, missing: [],
        assistantDraft: { question: 'Неотправленный вопрос', mode: 'review' },
      },
    })
    await store.setWorkspace(async () => ({ value: { cancelled: false, session: restored } }) as never, async () => true)
    const tab = store.tabs[0]!
    expect(tab.mode).toBe('edit')
    expect(tab.editorScroll).toBe(120)
    expect(tab.previewScroll).toBe(40)
    const restoredState = store.state(tab)!
    expect(restoredState.selection.main.head).toBe(disk.text.length)
    expect(restoredState.selection.main.anchor).toBe(2)
    const assistant = useAssistant()
    expect(assistant.sessionId).toBe('s1')
    expect(assistant.question).toBe('Неотправленный вопрос')
    expect(assistant.mode).toBe('review')

    mocked.RestoreDraft.mockResolvedValueOnce({ value: new vault.DraftEntry({
      draft: { id: 'draft', path: 'Заметка.md', text: 'длинный текст для восстановления', editSeq: 2, baseRevision: disk.revision },
      disk, status: 'restore',
    }) })
    expect(await store.restoreDraft({ draft: { id: 'draft', path: 'Заметка.md', checksum: 'c' } } as never)).toBe(true)
    const draftState = store.state(tab)!
    expect(draftState.selection.main.head).toBe(32)
    expect(draftState.selection.main.anchor).toBe(2)
  })
})

describe('Операции с файлами в дереве', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    const store = useWorkspace()
    store.active = session()
    store.folders.root = { items: [], next: '', skipped: 0, expanded: true, loading: false, loaded: true, error: '' }
    mocked.ListDir.mockResolvedValue({ value: { items: [], nextCursor: '', skipped: 0 } })
  })

  it('переименование отклоняется при несохранённых правках без вызова моста', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    tab.dirty = true
    const ok = await store.renameNode(node('f1', 'Заметка.md'), 'Новое.md')
    expect(ok).toBe(false)
    expect(mocked.RenameNode).not.toHaveBeenCalled()
    expect(store.error).toContain('Заметка.md')
    expect(tab.path).toBe('Заметка.md')
  })

  it('переименование обновляет вкладку и сохраняет буфер', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    const buffer = store.state(tab)
    mocked.RenameNode.mockResolvedValueOnce({
      value: { node: node('f2', 'Новое.md'), links: { updated: ['Источник.md'], skipped: [] } },
    })
    const ok = await store.renameNode(node('f1', 'Заметка.md'), 'Новое.md')
    expect(ok).toBe(true)
    expect(tab.fileId).toBe('f2')
    expect(tab.path).toBe('Новое.md')
    expect(tab.base.path).toBe('Новое.md')
    expect(store.state(tab)).toBe(buffer)
    expect(mocked.ListDir).toHaveBeenCalled()
    expect(store.notice).toContain('Ссылки обновлены: 1')
  })

  it('перенос папки меняет пути вложенных вкладок без смены fileId', async () => {
    const store = useWorkspace()
    const tab = await openTab('Папка/Заметка.md')
    store.folders.root.items = [node('d1', 'Папка', 'directory')]
    mocked.MoveNode.mockResolvedValueOnce({
      value: { node: node('d3', 'Архив/Папка', 'directory'), links: { updated: [], skipped: [] } },
    })
    const ok = await store.moveNode(node('d1', 'Папка', 'directory'), 'd2')
    expect(ok).toBe(true)
    expect(tab.path).toBe('Архив/Папка/Заметка.md')
    expect(tab.fileId).toBe('f1')
    expect(tab.base.path).toBe('Архив/Папка/Заметка.md')
  })

  it('удаление помечает вкладку недоступной и сохраняет содержимое', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    mocked.DeleteNode.mockResolvedValueOnce({ value: { removed: ['Заметка.md'], remaining: [] } })
    const ok = await store.deleteNode(node('f1', 'Заметка.md'))
    expect(ok).toBe(true)
    expect(tab.missing).toBe(true)
    expect(tab.base.text).toBe('текст')
    expect(mocked.ListDir).toHaveBeenCalled()
  })

  it('отказ моста сохраняет состояние вкладки', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    mocked.RenameNode.mockRejectedValueOnce(new Error('Имя занято'))
    const ok = await store.renameNode(node('f1', 'Заметка.md'), 'Новое.md')
    expect(ok).toBe(false)
    expect(tab.fileId).toBe('f1')
    expect(tab.path).toBe('Заметка.md')
    expect(store.error).toBe('Имя занято')
  })

  it('предпросмотр удаления не вызывает мост при грязной вкладке', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    tab.dirty = true
    await expect(store.previewDelete(node('f1', 'Заметка.md'))).rejects.toThrow('Заметка.md')
    expect(mocked.DeletePreview).not.toHaveBeenCalled()
  })

  it('копирование и вставка в выбранную папку вызывают CopyNode', async () => {
    const store = useWorkspace()
    const source = node('f1', 'Заметка.md')
    mocked.CopyNode.mockResolvedValueOnce({ value: { node: node('f2', 'Цель/Заметка.md') } })
    store.copyToClipboard(source)
    store.selectedFolder = 'root'
    const ok = await store.pasteInto()
    expect(ok).toBe(true)
    expect(mocked.CopyNode).toHaveBeenCalledWith(expect.objectContaining({ nodeId: 'f1', targetDirId: 'root' }))
    expect(store.notice).toContain('Цель/Заметка.md')
  })

  it('дублирование сообщает об ошибке моста и не меняет буфер', async () => {
    const store = useWorkspace()
    mocked.DuplicateNode.mockRejectedValueOnce(new Error('Имя занято'))
    const ok = await store.duplicateNode(node('f1', 'Заметка.md'))
    expect(ok).toBe(false)
    expect(store.error).toBe('Имя занято')
  })

  it('безвозвратное удаление передаёт флаг permanent', async () => {
    const store = useWorkspace()
    mocked.DeleteNode.mockResolvedValueOnce({ value: { removed: ['Заметка.md'], remaining: [] } })
    const ok = await store.deleteNode(node('f1', 'Заметка.md'), true)
    expect(ok).toBe(true)
    expect(mocked.DeleteNode).toHaveBeenCalledWith(expect.objectContaining({ nodeId: 'f1', permanent: true }))
  })

  it('Ctrl+Z при пустом журнале ничего не вызывает и сообщает об этом', async () => {
    const store = useWorkspace()
    store.journal = []
    const ok = await store.undoLast()
    expect(ok).toBe(false)
    expect(mocked.UndoLastOperation).not.toHaveBeenCalled()
    expect(store.notice).toBe('Отменять нечего.')
  })

  it('конфликт имени при отмене предлагает подтверждение и восстановление под новым именем', async () => {
    const store = useWorkspace()
    const tab = await openTab('Заметка.md')
    tab.missing = true
    store.journal = [new vault.JournalEntry({
      id: 'e1', kind: 'delete', object: 'Заметка.md', oldPath: 'Заметка.md', newPath: '', at: '',
    })]
    mocked.UndoOperation.mockResolvedValueOnce({
      value: {
        entryId: 'e1', kind: 'delete', previousPath: 'Заметка.md',
        links: { updated: [], skipped: [] },
        conflict: {
          kind: 'name', path: 'Заметка.md', proposedName: 'Заметка (копия).md',
          proposedPath: 'Заметка (копия).md', message: 'Исходный путь занят.',
        },
      },
    })
    expect(await store.undoEntry('e1')).toBe(false)
    expect(store.undoPrompt?.conflict.proposedName).toBe('Заметка (копия).md')
    expect(store.journal).toHaveLength(1)
    mocked.UndoOperation.mockResolvedValueOnce({
      value: {
        entryId: 'e1', kind: 'delete', previousPath: 'Заметка.md', path: 'Заметка (копия).md',
        links: { updated: [], skipped: [] },
      },
    })
    mocked.OperationsJournal.mockResolvedValueOnce({ value: [] })
    expect(await store.acceptUndoPrompt()).toBe(true)
    expect(mocked.UndoOperation).toHaveBeenLastCalledWith(expect.objectContaining({
      entryId: 'e1', acceptAlternative: true,
    }))
    expect(store.undoPrompt).toBeUndefined()
    expect(store.notice).toContain('Заметка (копия).md')
  })

  it('отказ отмены сохраняет журнал и показывает причину', async () => {
    const store = useWorkspace()
    store.journal = [new vault.JournalEntry({
      id: 'e1', kind: 'delete', object: 'Заметка.md', oldPath: 'Заметка.md', newPath: '', at: '',
    })]
    mocked.UndoOperation.mockRejectedValueOnce(new Error('Объект изъят из корзины'))
    expect(await store.undoEntry('e1')).toBe(false)
    expect(store.error).toBe('Объект изъят из корзины')
    expect(store.journal).toHaveLength(1)
  })

  it('изменённая копия требует подтверждения перед удалением', async () => {
    const store = useWorkspace()
    store.journal = [new vault.JournalEntry({
      id: 'e2', kind: 'copy', object: 'Заметка (копия).md', oldPath: 'Заметка.md', newPath: 'Заметка (копия).md', at: '',
    })]
    mocked.UndoOperation.mockResolvedValueOnce({
      value: {
        entryId: 'e2', kind: 'copy', previousPath: 'Заметка (копия).md',
        links: { updated: [], skipped: [] },
        conflict: { kind: 'changed_copy', path: 'Заметка (копия).md', message: 'Копия изменилась.' },
      },
    })
    expect(await store.undoEntry('e2')).toBe(false)
    expect(store.undoPrompt?.conflict.kind).toBe('changed_copy')
    store.cancelUndoPrompt()
    expect(store.undoPrompt).toBeUndefined()
    expect(mocked.UndoOperation).toHaveBeenCalledTimes(1)
    mocked.UndoOperation.mockResolvedValueOnce({
      value: {
        entryId: 'e2', kind: 'copy', previousPath: 'Заметка (копия).md', links: { updated: [], skipped: [] },
        conflict: { kind: 'changed_copy', path: 'Заметка (копия).md', message: 'Копия изменилась.' },
      },
    })
    mocked.UndoOperation.mockResolvedValueOnce({
      value: { entryId: 'e2', kind: 'copy', previousPath: 'Заметка (копия).md', links: { updated: [], skipped: [] } },
    })
    mocked.OperationsJournal.mockResolvedValueOnce({ value: [] })
    expect(await store.undoEntry('e2')).toBe(false)
    expect(await store.acceptUndoPrompt()).toBe(true)
    expect(mocked.UndoOperation).toHaveBeenLastCalledWith(expect.objectContaining({
      entryId: 'e2', confirmChangedCopy: true,
    }))
  })

  it('удаление с риском передаёт свежий план и согласие, включая открытые буферы', async () => {
    const store = useWorkspace()
    const tab = await openTab('Другая.md', 'f2')
    store.updateEditor(tab, store.state(tab)!.update({ changes: { from: 0, insert: 'x' } }).state, true)
    const preview = {
      nodeId: 'f1', path: 'Заметка.md', kind: 'note', total: 1, counts: { note: 1 }, busy: [],
      planId: 'plan-9', linkCount: 1, partial: false,
      links: [{ sourcePath: 'Источник.md', line: 4, unsaved: false, target: 'Заметка.md', state: 'resolved' }],
    }
    mocked.DeletePreview.mockResolvedValueOnce({ value: preview })
    mocked.DeleteNode.mockResolvedValueOnce({ value: { removed: ['Заметка.md'], remaining: [] } })
    expect(await store.previewDelete(node('f1', 'Заметка.md'), false)).toEqual(preview)
    expect(mocked.DeletePreview).toHaveBeenLastCalledWith(expect.objectContaining({
      nodeId: 'f1', permanent: false,
      buffers: [expect.objectContaining({ fileId: 'f2', text: 'xтекст' })],
    }))
    expect(await store.deleteNode(node('f1', 'Заметка.md'), false, { planId: 'plan-9', acceptRisk: true })).toBe(true)
    expect(mocked.DeleteNode).toHaveBeenCalledWith(expect.objectContaining({
      nodeId: 'f1', permanent: false, planId: 'plan-9', acceptRisk: true,
      buffers: [expect.objectContaining({ fileId: 'f2', text: 'xтекст' })],
    }))
  })

  it('конфликт ссылок при отмене копии передаёт план и подтверждение изменённой копии', async () => {
    const store = useWorkspace()
    store.journal = [new vault.JournalEntry({
      id: 'e3', kind: 'copy', object: 'Копия.md', oldPath: 'Заметка.md', newPath: 'Копия.md', at: '',
    })]
    mocked.UndoOperation.mockResolvedValueOnce({
      value: {
        entryId: 'e3', kind: 'copy', previousPath: 'Копия.md', links: { updated: [], skipped: [] },
        conflict: { kind: 'changed_copy', path: 'Копия.md', message: 'Копия изменилась.' },
      },
    })
    mocked.UndoOperation.mockResolvedValueOnce({
      value: {
        entryId: 'e3', kind: 'copy', previousPath: 'Копия.md', links: { updated: [], skipped: [] },
        conflict: { kind: 'delete_risk', path: 'Копия.md', message: 'На копию есть ссылки.' },
        deletePreview: {
          planId: 'plan-copy', linkCount: 1, partial: false,
          links: [{ sourcePath: 'Источник.md', line: 2, unsaved: false, target: 'Копия.md', state: 'resolved' }],
        },
      },
    })
    mocked.UndoOperation.mockResolvedValueOnce({
      value: { entryId: 'e3', kind: 'copy', previousPath: 'Копия.md', links: { updated: [], skipped: [] } },
    })
    mocked.OperationsJournal.mockResolvedValueOnce({ value: [] })
    expect(await store.undoEntry('e3')).toBe(false)
    expect(store.undoPrompt?.conflict.kind).toBe('changed_copy')
    expect(await store.acceptUndoPrompt()).toBe(false)
    expect(store.undoPrompt?.conflict.kind).toBe('delete_risk')
    expect(store.undoPrompt?.preview?.planId).toBe('plan-copy')
    expect(store.undoPrompt?.confirmChangedCopy).toBe(true)
    expect(await store.acceptUndoPrompt()).toBe(true)
    expect(mocked.UndoOperation).toHaveBeenLastCalledWith(expect.objectContaining({
      entryId: 'e3', acceptRisk: true, planId: 'plan-copy', confirmChangedCopy: true,
    }))
    expect(store.undoPrompt).toBeUndefined()
  })
})
