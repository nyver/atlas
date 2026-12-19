import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { app, vault } from '../wailsjs/go/models'
import { useWorkspace, type Tab } from '../src/features/workspace/store'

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
  })
})
