import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { app } from '../wailsjs/go/models'
import { uniqueDocumentViews, useWorkspace, type Tab } from '../src/features/workspace/store'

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

async function openTab(): Promise<Tab> {
  const store = useWorkspace()
  mocked.ReadFile.mockResolvedValueOnce({ value: doc('f1', 'Заметка.md') })
  const tab = await store.openFile('f1')
  if (!tab) throw new Error('tab not opened')
  return tab
}

async function flush() {
  await new Promise(resolve => setTimeout(resolve, 0))
}

async function bindWindow(store = useWorkspace(), tab?: Tab) {
  const target = tab ?? await openTab()
  mocked.OpenEditorWindow.mockResolvedValueOnce({
    value: {
      windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md',
      revision: target.base.revision,
    },
  })
  expect(await store.openEditorWindow(target)).toBe(true)
  return target
}

function inputState(actionId: string, overrides: Record<string, unknown> = {}) {
  return {
    windowId: 'w1', documentId: 'd1', actionId, revision: 'sha256:' + 'a'.repeat(64),
    editSeq: 0, dirty: false, conflict: false, ...overrides,
  }
}

describe('Окно редактора и общая отмена', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    const store = useWorkspace()
    store.active = session()
  })

  it('применяет изменение из второго окна и отвечает подтверждением с новым editSeq', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    mocked.OpenEditorWindow.mockResolvedValueOnce({
      value: { windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md', revision: tab.base.revision },
    })
    expect(await store.openEditorWindow(tab)).toBe(true)
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'a1',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
    })
    expect(store.text(tab)).toBe('Xтекст')
    expect(tab.dirty).toBe(true)
    expect(mocked.ReplyEditorWindow).toHaveBeenCalledWith(expect.objectContaining({
      windowId: 'w1', documentId: 'd1', actionId: 'a1',
      ack: expect.objectContaining({ accepted: true, editSeq: 1 }),
    }))
  })

  it('отклоняет устаревший editSeq снимком без изменения текста', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    mocked.OpenEditorWindow.mockResolvedValueOnce({
      value: { windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md', revision: tab.base.revision },
    })
    await store.openEditorWindow(tab)
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'a2',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'a2', editSeq: 5, changes: [{ from: 0, to: 0, text: 'Y' }] },
    })
    expect(store.text(tab)).toBe('текст')
    expect(mocked.ReplyEditorWindow).toHaveBeenCalledWith(expect.objectContaining({
      actionId: 'a2', ack: expect.objectContaining({ accepted: false, reason: 'snapshot', editSeq: 0 }),
    }))
  })

  it('выполняет общую отмену по запросу второго окна и возвращает снимок', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    mocked.OpenEditorWindow.mockResolvedValueOnce({
      value: { windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md', revision: tab.base.revision },
    })
    await store.openEditorWindow(tab)
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'a1',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
    })
    expect(store.text(tab)).toBe('Xтекст')
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.history', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'h1', direction: 'undo',
      history: { windowId: 'w1', documentId: 'd1', actionId: 'h1', direction: 'undo' },
    })
    expect(store.text(tab)).toBe('текст')
    expect(mocked.ReplyEditorWindow).toHaveBeenLastCalledWith(expect.objectContaining({
      actionId: 'h1',
      snapshot: expect.objectContaining({ actionId: 'h1', text: 'текст', editSeq: 2 }),
    }))
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.history', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'h2', direction: 'redo',
      history: { windowId: 'w1', documentId: 'd1', actionId: 'h2', direction: 'redo' },
    })
    expect(store.text(tab)).toBe('Xтекст')
  })

  it('сохраняет документ по Ctrl+S второго окна единственной записью', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    mocked.OpenEditorWindow.mockResolvedValueOnce({
      value: { windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md', revision: tab.base.revision },
    })
    await store.openEditorWindow(tab)
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'a1',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
    })
    mocked.SaveFile.mockResolvedValueOnce({
      value: { fileId: 'f1', revision: 'sha256:' + 'b'.repeat(64), editSeq: tab.editSeq, indexState: 'pendingRescan', text: 'Xтекст' },
    })
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.save', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'save1',
      saveRequest: { windowId: 'w1', documentId: 'd1', actionId: 'save1' },
    })
    expect(mocked.SaveFile).toHaveBeenCalledTimes(1)
    expect(mocked.SaveFile).toHaveBeenCalledWith(expect.objectContaining({ fileId: 'f1', text: 'Xтекст', auto: false }))
    expect(mocked.ReplyEditorWindow).toHaveBeenLastCalledWith(expect.objectContaining({
      actionId: 'save1', saveResult: expect.objectContaining({ saved: true }),
    }))
  })

  it('игнорирует события чужой сессии и чужого документа', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    mocked.OpenEditorWindow.mockResolvedValueOnce({
      value: { windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md', revision: tab.base.revision },
    })
    await store.openEditorWindow(tab)
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 'other', windowId: 'w1', documentId: 'd1', actionId: 'a1',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
    })
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'other', actionId: 'a1',
      change: { windowId: 'w1', documentId: 'other', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
    })
    expect(store.text(tab)).toBe('текст')
    expect(mocked.ReplyEditorWindow).not.toHaveBeenCalled()
  })

  it('согласует ввод второго окна перед сохранением и автосохранением', async () => {
    const store = useWorkspace()
    const tab = await bindWindow()
    mocked.RequestEditorWindowInput.mockImplementationOnce(async (request: { actionId: string }) => {
      await store.receiveEditorWindowEvent({
        topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'a1',
        change: { windowId: 'w1', documentId: 'd1', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
      })
      await store.receiveEditorWindowEvent({
        topic: 'editorwindow.inputstate', sessionId: 's1', windowId: 'w1', documentId: 'd1',
        actionId: request.actionId, inputState: inputState(request.actionId, { editSeq: 1 }) as never,
      })
      return { value: {} }
    })
    mocked.SaveFile.mockImplementationOnce(async (request: { editSeq: number; text: string }) => ({
      value: {
        fileId: 'f1', revision: 'sha256:' + 'b'.repeat(64), editSeq: request.editSeq,
        indexState: 'pendingRescan', text: request.text,
      },
    }))
    expect(await store.save(tab)).toBe(true)
    expect(mocked.RequestEditorWindowInput).toHaveBeenCalledWith(expect.objectContaining({
      windowId: 'w1', documentId: 'd1', reason: 'save',
    }))
    expect(mocked.SaveFile).toHaveBeenCalledWith(expect.objectContaining({ text: 'Xтекст' }))
    expect(store.text(tab)).toBe('Xтекст')
  })

  it('не записывает документ при конфликте отдельного окна', async () => {
    const store = useWorkspace()
    const tab = await bindWindow()
    mocked.RequestEditorWindowInput.mockImplementationOnce(async (request: { actionId: string }) => {
      await store.receiveEditorWindowEvent({
        topic: 'editorwindow.inputstate', sessionId: 's1', windowId: 'w1', documentId: 'd1',
        actionId: request.actionId,
        inputState: inputState(request.actionId, { dirty: true, conflict: true }) as never,
      })
      return { value: {} }
    })
    expect(await store.save(tab, '', true)).toBe(false)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    expect(tab.error).toContain('заблокировано')
    mocked.RequestEditorWindowInput.mockImplementationOnce(async (request: { actionId: string }) => {
      await store.receiveEditorWindowEvent({
        topic: 'editorwindow.inputstate', sessionId: 's1', windowId: 'w1', documentId: 'd1',
        actionId: request.actionId,
        inputState: inputState(request.actionId, { dirty: true, conflict: true }) as never,
      })
      return { value: {} }
    })
    const settled = await store.settleInput([tab], 'switch')
    expect(settled).toMatchObject({ ok: false, reason: 'conflict', path: 'Заметка.md' })
  })

  it('прерывает запись при недоступном окне и игнорирует чужой и запоздалый ответ', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    await bindWindow(store, tab)
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'a1',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'a1', editSeq: 0, changes: [{ from: 0, to: 0, text: 'X' }] },
    })
    let actionId = ''
    mocked.RequestEditorWindowInput.mockImplementationOnce(async (request: { actionId: string }) => {
      actionId = request.actionId
      await store.receiveEditorWindowEvent({
        topic: 'editorwindow.inputstate', sessionId: 's1', windowId: 'w1', documentId: 'd1',
        actionId: request.actionId,
        inputState: inputState(request.actionId, { windowId: 'w2' }) as never,
      })
      await store.receiveEditorWindowEvent({
        topic: 'editorwindow.closed', sessionId: 's1', windowId: 'w1', documentId: 'd1',
      })
      return { value: {} }
    })
    expect(await store.save(tab)).toBe(false)
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    expect(tab.error).toContain('не подтвердило ввод')
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.inputstate', sessionId: 's1', windowId: 'w1', documentId: 'd1',
      actionId, inputState: inputState(actionId) as never,
    })
    expect(mocked.SaveFile).not.toHaveBeenCalled()
  })

  it('объединяет представления и окна одного документа в один вопрос', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    store.openAreaWithView(tab, { mode: 'edit' })
    expect(store.tabs).toHaveLength(2)
    expect(uniqueDocumentViews([...store.tabs, ...store.tabs])).toHaveLength(1)
    expect(uniqueDocumentViews(store.tabs)[0]?.key).toBe(tab.key)
  })

  it('отвязывает дочернее окно только при закрытии последней вкладки', async () => {
    const store = useWorkspace()
    const first = await bindWindow()
    store.openAreaWithView(first, { mode: 'edit' })
    store.closeTab(first)
    expect(store.editorWindows.w1).toBeDefined()
    store.closeTab(store.tabs[0]!)
    expect(mocked.CloseEditorWindow).toHaveBeenCalledWith({ sessionId: 's1', windowId: 'w1' })
    const reopened = await openTab()
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1', actionId: 'late',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'late', editSeq: 0, changes: [{ from: 0, to: 1, text: '' }] },
    })
    expect(store.text(reopened)).toBe('текст')
    expect(reopened.dirty).toBe(false)
  })

  it('при выборе версии с диска отправляет один согласованный снимок', async () => {
    const store = useWorkspace()
    const tab = await bindWindow()
    store.replaceRange(tab, 0, 0, 'draft')
    const document = store.documentOf(tab)!
    document.disk = { ...document.base, revision: 'r2', text: 'disk' }
    mocked.PushEditorWindowState.mockClear()
    await store.useDisk(tab, false)
    expect(mocked.PushEditorWindowState).toHaveBeenCalledTimes(1)
    expect(mocked.PushEditorWindowState).toHaveBeenCalledWith(expect.objectContaining({
      snapshot: expect.objectContaining({ text: 'disk', revision: 'r2', dirty: false }),
    }))
  })

  it('передаёт изменения основного окна в отдельное окно', async () => {
    const store = useWorkspace()
    const tab = await openTab()
    mocked.OpenEditorWindow.mockResolvedValueOnce({
      value: { windowId: 'w1', documentId: 'd1', sessionId: 's1', fileId: 'f1', path: 'Заметка.md', revision: tab.base.revision },
    })
    await store.openEditorWindow(tab)
    const state = store.state(tab)!
    store.updateEditor(tab, state.update({ changes: { from: 0, to: 0, insert: 'X' } }).state, true, [state.update({ changes: { from: 0, to: 0, insert: 'X' } }).changes])
    await flush()
    expect(mocked.PushEditorWindowState).toHaveBeenCalledWith(expect.objectContaining({
      windowId: 'w1', documentId: 'd1', snapshot: expect.objectContaining({ text: 'Xтекст' }),
    }))
  })
})

describe('Версии общего документа', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    useWorkspace().active = session()
  })

  it.each(['main', 'disk', 'replacement'])('отклоняет старые позиции после изменения %s', async origin => {
    const store = useWorkspace()
    const tab = await bindWindow()
    const expected = origin === 'main' ? 'Xтекст' : 'новый'
    if (origin === 'main') {
      store.replaceRange(tab, 0, 0, 'X')
    } else {
      mocked.RefreshFile.mockResolvedValueOnce({ value: {
        ...doc(origin === 'disk' ? 'f1' : 'f2', tab.path, expected), revision: 'sha256:' + 'b'.repeat(64),
      } })
      await store.checkDisk()
    }
    await store.receiveEditorWindowEvent({
      topic: 'editorwindow.change', sessionId: 's1', windowId: 'w1', documentId: 'd1',
      change: { windowId: 'w1', documentId: 'd1', actionId: 'old', editSeq: 0, changes: [{ from: 0, to: 1, text: '' }] },
    })
    expect(store.text(tab)).toBe(expected)
    expect(tab.editSeq).toBeGreaterThan(0)
    expect(mocked.PushEditorWindowState).toHaveBeenCalledWith(expect.objectContaining({
      snapshot: expect.objectContaining({ text: expected, editSeq: tab.editSeq, dirty: origin === 'main' }),
    }))
    expect(mocked.ReplyEditorWindow).toHaveBeenCalledWith(expect.objectContaining({
      ack: expect.objectContaining({ accepted: false, reason: 'snapshot', editSeq: tab.editSeq }),
    }))
  })
})
