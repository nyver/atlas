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

async function openNote(fileId: string, path: string): Promise<Tab> {
  const store = useWorkspace()
  mocked.ReadFile.mockResolvedValueOnce({ value: doc(fileId, path) })
  const tab = await store.openFile(fileId)
  if (!tab) throw new Error('tab not opened')
  return tab
}

describe('История переходов области', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    useWorkspace().active = session()
  })

  it('ведёт A → B → раздел B, восстанавливает позицию и отсекает новую ветвь', async () => {
    const store = useWorkspace()
    const a = await openNote('f1', 'A.md')
    a.editorScroll = 120
    a.previewScroll = 45
    store.recordNavigation({ line: 0 }, a, 'main')
    const b = await openNote('f2', 'B.md')
    store.recordNavigation({ fragment: 'раздел-2' }, b, 'main')
    expect(store.canGoBack('main')).toBe(true)
    expect(store.canGoForward('main')).toBe(false)

    let result = await store.navigateHistory('main', -1)
    expect(result.ok).toBe(true)
    expect(result.tab?.fileId).toBe('f1')
    expect(result.tab?.editorScroll).toBe(120)
    expect(result.tab?.previewScroll).toBe(45)
    expect(store.canGoForward('main')).toBe(true)

    result = await store.navigateHistory('main', 1)
    expect(result.ok).toBe(true)
    expect(result.entry?.fragment).toBe('раздел-2')
    expect(result.tab?.fileId).toBe('f2')

    await store.navigateHistory('main', -1)
    const c = await openNote('f3', 'C.md')
    expect(c.fileId).toBe('f3')
    expect(store.canGoForward('main')).toBe(false)
    const beyond = await store.navigateHistory('main', 1)
    expect(beyond.ok).toBe(false)
    expect(beyond.message).toContain('вперёд')
  })

  it('сообщает о недоступном файле и позволяет пропустить запись', async () => {
    const store = useWorkspace()
    await openNote('f1', 'A.md')
    const b = await openNote('f2', 'B.md')
    await openNote('f3', 'C.md')
    store.closeTab(b)
    mocked.ReadFile.mockRejectedValue(new Error('Файл недоступен'))
    const failed = await store.navigateHistory('main', -1)
    expect(failed.ok).toBe(false)
    expect(failed.entry?.path).toBe('B.md')
    expect(failed.message).toContain('B.md')
    expect(store.current?.fileId).toBe('f3')
    const skipped = await store.navigateHistory('main', -1, { skipMissing: true })
    expect(skipped.ok).toBe(true)
    expect(skipped.tab?.fileId).toBe('f1')
  })

  it('очищает историю при смене базы', async () => {
    const store = useWorkspace()
    await openNote('f1', 'A.md')
    await openNote('f2', 'B.md')
    expect(store.canGoBack('main')).toBe(true)
    store.clear()
    expect(store.canGoBack('main')).toBe(false)
    expect(store.canGoForward('main')).toBe(false)
    expect(store.areas[0]?.history ?? []).toEqual([])
  })
})
