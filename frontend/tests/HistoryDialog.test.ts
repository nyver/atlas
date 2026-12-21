// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { app } from '../wailsjs/go/models'
import HistoryDialog from '../src/features/history/HistoryDialog.vue'
import { useWorkspace } from '../src/features/workspace/store'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {
    constructor(readonly code: string, message: string, readonly retryable = false) {
      super(message)
    }
  },
  explanation: (reason: unknown) => reason instanceof Error ? reason.message : 'Ошибка',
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
const revision = 'sha256:' + 'a'.repeat(64)
const events = [
  { id: 'ev-c', operationId: 'op-c', at: '2026-12-18T12:00:00Z', source: 'auto', revision: 'sha256:' + 'c'.repeat(64), blob: 'sha256:' + 'c'.repeat(64), size: 12 },
  { id: 'ev-a', operationId: 'op-a', at: '2026-12-16T12:00:00Z', source: 'initial', revision: 'sha256:' + 'a'.repeat(64), blob: 'sha256:' + 'a'.repeat(64), size: 8 },
]
const view = (overrides: Record<string, unknown> = {}) => ({
  documentId: 'doc', path: 'Заметка.md', events: structuredClone(events), incomplete: false, warning: '',
  limits: { maxEvents: 100, maxBytes: 256 * 1024 * 1024 }, usageBytes: 20, ...overrides,
})
const file = (text: string, rev: string) => ({
  fileId: 'f1', path: 'Заметка.md', revision: rev, text, bom: false, eol: 'LF', finalNewline: true,
  readOnly: false, readOnlyReason: '',
})

async function setup() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const workspace = useWorkspace()
  workspace.active = new app.SessionInfo({
    sessionId: 's1', vaultId: 'v1', name: 'База', rootId: 'root', initialFileId: 'f1', fts5: true,
    layout: { tabs: [], activeId: '', sidebarWidth: 280, assistantWidth: 360, missing: [] },
  })
  mocked.ReadFile.mockResolvedValueOnce({ value: file('Текущий текст\n', revision) })
  await workspace.openFile('f1')
  mocked.ListHistory.mockResolvedValue({ value: view() })
  mocked.CompareHistory.mockResolvedValue({
    value: {
      event: events[1], text: 'Старый текст\n', currentRevision: revision,
      diff: 'diff --git a/Заметка.md b/Заметка.md\n--- a/Заметка.md\n+++ b/Заметка.md\n@@ -1 +1 @@\n-Текущий текст\n+Старый текст',
    },
  })
  mocked.RestoreHistory.mockResolvedValue({
    value: { fileId: 'f1', revision: 'restored-rev', editSeq: 0, indexState: 'pendingRescan' },
  })
  mocked.RetryHistory.mockResolvedValue({ value: view({ incomplete: false, warning: '', events: structuredClone(events) }) })
  mocked.ClearHistory.mockResolvedValue({ value: {} })
  mocked.RefreshFile.mockResolvedValue({ value: file('Старый текст\n', 'restored-rev') })
  const wrapper = mount(HistoryDialog, { global: { plugins: [pinia] }, attachTo: document.body })
  await flushPromises()
  await nextTick()
  return { wrapper, workspace }
}

describe('HistoryDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
  })

  it('сравнивает версию, подтверждает восстановление и обновляет открытый документ', async () => {
    const { wrapper, workspace } = await setup()
    expect(wrapper.text()).toContain('Версий: 2 / 100')
    expect(wrapper.text()).toContain('Исходная версия')
    await wrapper.findAll('.history-event')[1]!.trigger('click')
    await flushPromises()
    expect(mocked.CompareHistory).toHaveBeenCalledWith({ sessionId: 's1', fileId: 'f1', eventId: 'ev-a' })
    expect(wrapper.text()).toContain('Старый текст')
    await wrapper.findAll('button').find(button => button.text() === 'Восстановить эту версию')!.trigger('click')
    expect(wrapper.text()).toContain('Заменить текущий текст выбранной версией?')
    expect(mocked.RestoreHistory).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(button => button.text() === 'Подтвердить восстановление')!.trigger('click')
    await flushPromises()
    expect(mocked.RestoreHistory).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', fileId: 'f1', eventId: 'ev-a', expectedRevision: revision,
    }))
    expect(workspace.text(workspace.current!)).toBe('Старый текст\n')
    expect(wrapper.emitted('close')).toBeTruthy()
    wrapper.unmount()
  })

  it('блокирует восстановление при несохранённых правках и показывает ошибку', async () => {
    const { wrapper, workspace } = await setup()
    const tab = workspace.current!
    workspace.replaceRange(tab, 0, 0, 'Черновик ')
    await wrapper.findAll('.history-event')[1]!.trigger('click')
    await flushPromises()
    await wrapper.findAll('button').find(button => button.text() === 'Восстановить эту версию')!.trigger('click')
    await wrapper.findAll('button').find(button => button.text() === 'Подтвердить восстановление')!.trigger('click')
    await flushPromises()
    expect(mocked.RestoreHistory).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('несохранённые правки')
    wrapper.unmount()
  })

  it('показывает неполную историю, повторяет запись и очищает снимки после подтверждения', async () => {
    const initial = await setup()
    initial.wrapper.unmount()
    const pinia = createPinia()
    setActivePinia(pinia)
    const workspace = useWorkspace()
    workspace.active = new app.SessionInfo({
      sessionId: 's1', vaultId: 'v1', name: 'База', rootId: 'root', initialFileId: 'f1', fts5: true,
      layout: { tabs: [], activeId: '', sidebarWidth: 280, assistantWidth: 360, missing: [] },
    })
    mocked.ReadFile.mockResolvedValueOnce({ value: file('Текущий текст\n', revision) })
    await workspace.openFile('f1')
    mocked.ListHistory.mockResolvedValueOnce({
      value: view({ incomplete: true, warning: 'Документ сохранён, но версия не попала в локальную историю.' }),
    })
    const second = mount(HistoryDialog, { global: { plugins: [pinia] }, attachTo: document.body })
    await flushPromises()
    expect(second.text()).toContain('Документ сохранён, но версия не попала в локальную историю.')
    await second.findAll('button').find(button => button.text() === 'Повторить запись версии')!.trigger('click')
    await flushPromises()
    expect(mocked.RetryHistory).toHaveBeenCalledWith({ sessionId: 's1', fileId: 'f1' })
    expect(second.text()).not.toContain('не попала в локальную историю')
    await second.findAll('button').find(button => button.text() === 'Очистить историю')!.trigger('click')
    expect(second.text()).toContain('Заметки, Git и другие профили останутся без изменений.')
    expect(mocked.ClearHistory).not.toHaveBeenCalled()
    await second.findAll('button').find(button => button.text() === 'Подтвердить очистку')!.trigger('click')
    await flushPromises()
    expect(mocked.ClearHistory).toHaveBeenCalledWith({ sessionId: 's1' })
    second.unmount()
  })
})
