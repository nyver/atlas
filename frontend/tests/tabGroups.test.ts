import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { app } from '../wailsjs/go/models'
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
    get(target, name) {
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

async function openNote(fileId: string, path: string, text = 'текст'): Promise<Tab> {
  const store = useWorkspace()
  mocked.ReadFile.mockResolvedValueOnce({ value: doc(fileId, path, text) })
  const tab = await store.openFile(fileId)
  if (!tab) throw new Error('tab not opened')
  return tab
}

describe('Группы вкладок', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    useWorkspace().active = session()
  })

  it('создаёт, переименовывает, сворачивает, распускает группы и проверяет имена', async () => {
    const store = useWorkspace()
    const first = await openNote('f1', 'Первая.md')
    const second = await openNote('f2', 'Вторая.md')
    const client = store.createGroup('main', ' Клиент ')
    expect(client?.name).toBe('Клиент')
    expect(store.createGroup('main', '')).toBeUndefined()
    expect(store.createGroup('main', 'клиент')).toBeUndefined()
    expect(store.renameGroup(client!.id, 'Проект')).toBe(true)
    expect(store.renameGroup(client!.id, '')).toBe(false)
    const server = store.createGroup('main', 'Сервер')!
    expect(store.moveTabToGroup(first.key, client!.id)).toBe(true)
    expect(store.moveTabToGroup(second.key, client!.id)).toBe(true)
    expect(store.moveTabToGroup(first.key, server.id)).toBe(true)
    expect(first.groupId).toBe(server.id)
    expect(first.key).not.toBe(second.key)
    store.collapseGroup(server.id, true)
    expect(store.groups[server.id]?.collapsed).toBe(true)
    expect(store.activeKey).toBe(second.key)
    store.collapseGroup(server.id, false)
    expect(store.activeKey).toBe(second.key)
    store.dissolveGroup(server.id)
    expect(first.groupId).toBeUndefined()
    expect(store.groups[server.id]).toBeUndefined()
    expect(store.moveTabToGroup(first.key, 'missing')).toBe(false)
  })

  it('меняет порядок вкладок и переносит группу при закрытии области', async () => {
    const store = useWorkspace()
    const first = await openNote('f1', 'Первая.md')
    const second = await openNote('f2', 'Вторая.md')
    const state = store.state(first)!
    store.updateEditor(first, state.update({ changes: { from: 0, to: 0, insert: 'X' } }).state, true,
      [state.update({ changes: { from: 0, to: 0, insert: 'X' } }).changes])
    const editSeq = first.editSeq
    expect(store.moveTabBy(second.key, -1)).toBe(true)
    expect(store.areas[0]?.viewKeys).toEqual([second.key, first.key])
    const group = store.createGroup('main', 'Клиент')!
    store.moveTabToGroup(first.key, group.id)
    const area = store.openAreaWithView(second, { mode: 'edit' })
    expect(store.moveTab(first.key, area.id)).toBe(true)
    expect(first.groupId).toBe(group.id)
    expect(store.groups[group.id]?.areaId).toBe(area.id)
    store.closeArea(area.id)
    expect(store.groups[group.id]?.areaId).toBe('main')
    expect(first.editSeq).toBe(editSeq)
    expect(store.text(first)).toBe('Xтекст')
  })
})
