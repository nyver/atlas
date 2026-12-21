// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import { app } from '../wailsjs/go/models'
import BookmarksDialog from '../src/features/navigation/BookmarksDialog.vue'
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
const revision = 'bookmark-rev'
const catalog = {
  revision,
  bookmarks: [
    {
      id: 'b1', path: 'Заметка.md', kind: 'line', line: 3, context: 'ctx', revision: 'r1',
      state: 'resolved', currentLine: 3, excerpt: 'Важная строка', fileId: 'f1',
    },
    {
      id: 'b2', path: 'Заметка.md', kind: 'heading', line: 8, heading: 'Раздел',
      headingPath: ['Заметка', 'Раздел'], context: 'ctx2', revision: 'r1',
      state: 'ambiguous', currentLine: 8, candidateLines: [8, 15], fileId: 'f1',
    },
    { id: 'b3', path: 'Пропала.md', kind: 'line', line: 2, context: 'ctx3', state: 'file_missing', currentLine: 0 },
  ],
}

async function setup() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const workspace = useWorkspace()
  workspace.active = new app.SessionInfo({
    sessionId: 's1', vaultId: 'v1', name: 'База', rootId: 'root', initialFileId: 'f1', fts5: true,
    layout: { tabs: [], activeId: '', sidebarWidth: 280, assistantWidth: 360, missing: [] },
  })
  mocked.ReadFile.mockResolvedValueOnce({
    value: {
      fileId: 'f1', path: 'Заметка.md', revision: 'sha256:' + 'a'.repeat(64),
      text: 'Первая\nВторая\nТретья\n', bom: false, eol: 'LF', finalNewline: true, readOnly: false, readOnlyReason: '',
    },
  })
  const tab = await workspace.openFile('f1')
  if (tab) tab.cursor = 10
  mocked.Bookmarks.mockResolvedValue({ value: structuredClone(catalog) })
  mocked.AddBookmark.mockResolvedValue({ value: structuredClone(catalog) })
  mocked.RemoveBookmark.mockResolvedValue({ value: { revision: 'next', bookmarks: catalog.bookmarks.slice(1) } })
  mocked.RebindBookmark.mockResolvedValue({ value: structuredClone(catalog) })
  const wrapper = mount(BookmarksDialog, { global: { plugins: [pinia] }, attachTo: document.body })
  await flushPromises()
  await nextTick()
  return { wrapper, workspace }
}

describe('BookmarksDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
  })

  it('показывает список, причины недоступности и открывает только разрешённую закладку', async () => {
    const { wrapper } = await setup()
    expect(wrapper.text()).toContain('Важная строка')
    expect(wrapper.text()).toContain('строка 8, строка 15')
    expect(wrapper.text()).toContain('Файл недоступен')
    const openButtons = wrapper.findAll('button').filter(button => button.text().startsWith('Открыть закладку'))
    expect(openButtons).toHaveLength(3)
    expect(openButtons[0]!.attributes('disabled')).toBeUndefined()
    expect(openButtons[1]!.attributes('disabled')).toBeDefined()
    expect(openButtons[2]!.attributes('disabled')).toBeDefined()
    await openButtons[0]!.trigger('click')
    expect(wrapper.emitted('open')?.[0]?.[0]).toMatchObject({ id: 'b1', fileId: 'f1', currentLine: 3 })
    wrapper.unmount()
  })

  it('добавляет, перепривязывает и удаляет закладки с ревизией каталога', async () => {
    const { wrapper } = await setup()
    await wrapper.findAll('button').find(button => button.text() === 'Добавить закладку строки')!.trigger('click')
    await flushPromises()
    expect(mocked.AddBookmark).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', fileId: 'f1', kind: 'line', line: 2, expectedRevision: revision,
    }))
    await wrapper.findAll('button').find(button => button.text() === 'Добавить закладку раздела')!.trigger('click')
    await flushPromises()
    expect(mocked.AddBookmark).toHaveBeenLastCalledWith(expect.objectContaining({ kind: 'heading', line: 2 }))
    const rebind = wrapper.findAll('button').find(button => button.text().includes('Перепривязать закладку Заметка.md'))
    await rebind!.trigger('click')
    await flushPromises()
    expect(mocked.RebindBookmark).toHaveBeenCalledWith(expect.objectContaining({
      id: 'b1', fileId: 'f1', kind: 'line', line: 2, expectedRevision: revision,
    }))
    const remove = wrapper.findAll('button').find(button => button.text().includes('Удалить закладку Пропала.md'))
    await remove!.trigger('click')
    await flushPromises()
    expect(mocked.RemoveBookmark).toHaveBeenCalledWith(expect.objectContaining({ id: 'b3', expectedRevision: revision }))
    wrapper.unmount()
  })
})
