import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { useRefactor } from '../src/features/refactor/store'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {
    constructor(readonly code: string, message: string, readonly retryable = false) { super(message) }
  },
  explanation: (reason: unknown) => reason instanceof Error ? reason.message : 'Ошибка',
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

const plan = (planId = 'plan-1') => ({
  planId, operation: 'replace', fileCount: 2, readyCount: 1, unavailableCount: 1, editCount: 3,
  files: [
    { path: 'A.md', revision: 'r1', state: 'ready', editCount: 3 },
    { path: 'B.md', revision: 'r2', state: 'unavailable', reason: 'conflict', editCount: 0 },
  ],
})
const report = (state = 'applied') => ({
  planId: 'plan-1', operation: 'replace', state, applied: state === 'applied' ? ['A.md'] : [],
  skipped: [], rolledBack: [],
})
const diff = (offset = 0, more = true) => ({
  path: 'A.md', diff: offset === 0 ? 'diff --git a/A.md b/A.md\n--- a/A.md\n+++ b/A.md\n@@ -1,1 +1,1 @@\n-old\n+new' : '+extra',
  offset, limit: 4, totalLines: 6, nextOffset: offset + 4, more,
})

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

describe('Refactor store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.clearAllMocks()
    mocked.RefactorPreview.mockResolvedValue({ value: plan() })
    mocked.RefactorDiff.mockResolvedValue({ value: diff() })
    mocked.RefactorApply.mockResolvedValue({ value: report() })
    mocked.RefactorCancel.mockResolvedValue({ value: {} })
  })

  it('строит план, валидирует ответ и игнорирует устаревший запрос', async () => {
    const store = useRefactor()
    const first = deferred<{ value: unknown }>()
    const second = deferred<{ value: unknown }>()
    mocked.RefactorPreview.mockReturnValueOnce(first.promise).mockReturnValueOnce(second.promise)
    const slow = store.preview('s1', { operation: 'replace', pattern: 'a', replacement: 'b' })
    const fast = store.preview('s1', { operation: 'replace', pattern: 'c', replacement: 'd' })
    expect(store.status).toBe('loading')
    second.resolve({ value: plan('plan-2') })
    await fast
    expect(store.planId).toBe('plan-2')
    expect(store.status).toBe('ready')
    first.resolve({ value: plan('plan-1') })
    await slow
    expect(store.planId).toBe('plan-2')
    expect(store.plan?.files).toHaveLength(2)
  })

  it('показывает ошибку неполного плана', async () => {
    mocked.RefactorPreview.mockResolvedValueOnce({ value: { planId: 'bad' } })
    const store = useRefactor()
    expect(await store.preview('s1', { operation: 'replace', pattern: 'a' })).toBe(false)
    expect(store.error).toContain('неполный план')
    expect(store.status).toBe('idle')
  })

  it('загружает diff постранично и накапливает страницы', async () => {
    const store = useRefactor()
    await store.preview('s1', { operation: 'replace', pattern: 'a', replacement: 'b' })
    mocked.RefactorDiff.mockResolvedValueOnce({ value: diff(0, true) }).mockResolvedValueOnce({ value: diff(4, false) })
    expect(await store.loadDiff('s1', 'A.md')).toBe(true)
    expect(store.diffText).toContain('-old')
    expect(store.diffMore).toBe(true)
    expect(await store.loadMoreDiff('s1')).toBe(true)
    expect(store.diffText).toContain('+extra')
    expect(store.diffMore).toBe(false)
    expect(mocked.RefactorDiff).toHaveBeenLastCalledWith(expect.objectContaining({ path: 'A.md', offset: 4 }))
  })

  it('переходит из частичного применения в конфликт и продолжает с файла', async () => {
    const store = useRefactor()
    await store.preview('s1', { operation: 'replace', pattern: 'a', replacement: 'b' })
    mocked.RefactorApply.mockResolvedValueOnce({ value: { ...report('partial'), failed: { path: 'B.md', reason: 'conflict' } } })
    await store.apply('s1')
    expect(store.status).toBe('conflict')
    expect(store.planId).toBe('plan-1')
    expect(store.report?.failed?.path).toBe('B.md')
    mocked.RefactorResume.mockResolvedValueOnce({ value: report('applied') })
    expect(await store.resume('s1', 'B.md')).toBe(true)
    expect(mocked.RefactorResume).toHaveBeenCalledWith(expect.objectContaining({ planId: 'plan-1', fromPath: 'B.md' }))
    expect(store.status).toBe('result')
    expect(store.planId).toBe('')
  })

  it('откатывает частичное применение и отменяет план при закрытии', async () => {
    const store = useRefactor()
    await store.preview('s1', { operation: 'replace', pattern: 'a', replacement: 'b' })
    mocked.RefactorRollback.mockResolvedValueOnce({ value: { ...report('rolled_back'), rolledBack: ['A.md'] } })
    expect(await store.rollback('s1')).toBe(true)
    expect(store.status).toBe('result')
    expect(store.report?.rolledBack).toEqual(['A.md'])
    await store.preview('s1', { operation: 'replace', pattern: 'a', replacement: 'b' })
    const planId = store.planId
    await store.discard('s1')
    expect(mocked.RefactorCancel).toHaveBeenCalledWith({ sessionId: 's1', planId })
    expect(store.planId).toBe('')
    expect(store.plan).toBeUndefined()
  })
})
