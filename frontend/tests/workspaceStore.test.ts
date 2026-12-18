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
})
