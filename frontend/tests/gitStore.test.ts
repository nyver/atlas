import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { useGit } from '../src/features/git/store'

vi.mock('../src/bridge', () => ({
  autoCommitOutcome: (value: unknown) => value,
  call: async (request: () => Promise<{ value?: unknown }>) => (await request()).value,
  bindings: new Proxy({} as Record<string, ReturnType<typeof vi.fn>>, {
    get: (target, name) => {
      if (typeof name !== 'string') return undefined
      target[name] ??= vi.fn().mockResolvedValue({ value: {} })
      return target[name]
    },
  }),
}))

const mocked = bindings as unknown as Record<string, ReturnType<typeof vi.fn>>

describe('Статус автокоммита в Git store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
  })

  it('событие любого изменения обновляет подпись и статус Git', async () => {
    const store = useGit()
    mocked.GitSettings.mockResolvedValueOnce({ value: { trusted: false, available: false } })
    mocked.GitStatus.mockResolvedValue({ value: { id: 'snap', head: 'b'.repeat(40), branch: 'main', changes: [] } })
    store.bind('session')
    await store.ready()
    store.receiveAutoCommit({
      sessionId: 'session', path: 'Папка/note.md', outcome: { status: 'committed', oid: 'b'.repeat(40) },
    })
    expect(store.autoCommitLabel).toBe('Автокоммит Папка/note.md · bbbbbbbb')
    await Promise.resolve()
    expect(mocked.GitStatus).toHaveBeenCalled()
    store.receiveAutoCommit({
      sessionId: 'other', path: 'Чужое.md', outcome: { status: 'committed', oid: 'c'.repeat(40) },
    })
    expect(store.autoCommit?.file).toBe('Папка/note.md')
  })
})
