// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings, BridgeError } from '../src/bridge'
import SearchDialog from '../src/features/search/SearchDialog.vue'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {
    constructor(readonly code: string, message: string, readonly retryable = false) {
      super(message)
    }
  },
  explanation: (reason: unknown) => reason instanceof Error ? reason.message : 'Ошибка',
  call: async (request: () => Promise<{ value?: unknown }>) => (await request()).value,
  bindings: new Proxy({} as Record<string, ReturnType<typeof vi.fn>>, {
    get(target, name) {
      if (typeof name !== 'string') return undefined
      target[name] ??= vi.fn().mockResolvedValue({ value: {} })
      return target[name]
    },
  }),
}))

const mocked = bindings as unknown as Record<string, ReturnType<typeof vi.fn>>
const ok = (value: unknown) => ({ value })

let view = {
  revision: 'r1',
  searches: [{
    id: 'saved-1', name: 'Старый', query: 'тег', namesOnly: false, exactTag: '',
    scopePath: 'Папка', scopeId: 'folder', scopeAvailable: true,
  }],
  favorites: [],
}

function page(items: unknown[] = [], nextCursor = '') {
  return {
    requestId: 'ignored', generation: 2, partial: false, nextCursor,
    items,
  }
}

async function mountDialog(props: Record<string, unknown> = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const trigger = document.createElement('button')
  trigger.textContent = 'trigger'
  document.body.appendChild(trigger)
  trigger.focus()
  const wrapper = mount(SearchDialog, {
    global: { plugins: [pinia] },
    attachTo: document.body,
    props: {
      sessionId: 's1', scopeId: 'scope', generation: 2, mode: 'search',
      rootId: 'root', folders: [{ id: 'folder', path: 'Папка' }, { id: 'scope', path: 'Выбранная' }],
      ...props,
    },
  })
  await flushPromises()
  await nextTick()
  return { wrapper, trigger }
}

describe('SearchDialog saved searches', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
    view = {
      revision: 'r1',
      searches: [{
        id: 'saved-1', name: 'Старый', query: 'тег', namesOnly: false, exactTag: '',
        scopePath: 'Папка', scopeId: 'folder', scopeAvailable: true,
      }],
      favorites: [],
    }
    mocked.NavigationSettings.mockImplementation(async () => ok(structuredClone(view)))
    mocked.Search.mockImplementation(async (request?: Record<string, unknown>) => ok({
      ...page([], ''), requestId: request?.requestId,
      items: [{ fileId: 'one', title: 'Заметка', path: 'Папка/Заметка.md', revision: 'r1', line: 1, snippet: '', highlights: [], heading: '', kind: 'note', totalMatchingSections: 1 }],
    }))
    mocked.SaveNamedSearch.mockImplementation(async (request?: Record<string, unknown>) => {
      const next = structuredClone(view)
      const item = {
        id: String(request?.id || 'new-id'), name: String(request?.name), query: String(request?.query),
        namesOnly: Boolean(request?.namesOnly), exactTag: String(request?.exactTag || ''),
        scopePath: request?.scopePath ? String(request.scopePath) : request?.scopeId === 'folder' ? 'Папка' : '',
        scopeId: String(request?.scopeId || ''), scopeAvailable: true,
      }
      const index = next.searches.findIndex(entry => entry.id === item.id)
      if (index >= 0) next.searches[index] = item
      else next.searches.push(item)
      next.revision = 'r2'
      view = next
      return ok(structuredClone(view))
    })
    mocked.DeleteNamedSearch.mockImplementation(async (request?: Record<string, unknown>) => {
      view = { ...structuredClone(view), revision: 'r3', searches: view.searches.filter(entry => entry.id !== request?.id) }
      return ok(structuredClone(view))
    })
  })

  it('edits, renames and deletes a saved search', async () => {
    const { wrapper } = await mountDialog()
    await expect(wrapper.get('.saved-searches').text()).toContain('Старый')
    await wrapper.get('[aria-label="Изменить Старый"]').trigger('click')
    await flushPromises()
    const name = wrapper.get('input[aria-label="Имя сохранённого поиска"]')
    await name.setValue('Новый')
    await wrapper.get('.saved-search-form').trigger('submit')
    await flushPromises()
    expect(mocked.SaveNamedSearch).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', revision: 'r1', id: 'saved-1', name: 'Новый', query: 'тег', scopeId: 'folder',
    }))
    expect(wrapper.get('.saved-searches').text()).toContain('Новый')
    await wrapper.get('[aria-label="Удалить Новый"]').trigger('click')
    await flushPromises()
    expect(mocked.DeleteNamedSearch).toHaveBeenCalledWith(expect.objectContaining({ id: 'saved-1', revision: 'r2' }))
    expect(wrapper.get('.saved-searches').text()).toContain('Сохранённых поисков нет')
  })

  it('keeps the form and input after a save error', async () => {
    const { wrapper } = await mountDialog()
    mocked.SaveNamedSearch.mockRejectedValueOnce(new BridgeError('SEARCH_NAME_TAKEN', 'Имя уже занято.'))
    await wrapper.get('.saved-searches-header button').trigger('click')
    const name = wrapper.get('input[aria-label="Имя сохранённого поиска"]')
    await name.setValue('Занятое')
    await wrapper.get('.saved-search-form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('.saved-search-form [role="alert"]').text()).toContain('Имя уже занято.')
    expect((name.element as HTMLInputElement).value).toBe('Занятое')
    expect(wrapper.find('.saved-search-form').exists()).toBe(true)
  })

  it('repeats a saved search from the first page with its modes and scope', async () => {
    view.searches[0] = {
      id: 'saved-2', name: 'Имена', query: 'план', namesOnly: true, exactTag: '',
      scopePath: 'Папка', scopeId: 'folder', scopeAvailable: true,
    }
    mocked.Search.mockImplementation(async (request?: Record<string, unknown>) => ok({
      ...page([{
        fileId: 'one', title: 'Заметка', path: 'Папка/Заметка.md', revision: 'r1', line: 1, snippet: '', highlights: [],
        heading: '', kind: 'note', totalMatchingSections: 1,
      }], request?.cursor === '' ? 'next' : ''),
      requestId: request?.requestId,
    }))
    const { wrapper } = await mountDialog()
    await wrapper.findAll('button').find(button => button.text() === 'Показать ещё')!.trigger('click')
    await flushPromises()
    expect(mocked.Search).toHaveBeenLastCalledWith(expect.objectContaining({ cursor: 'next' }))
    expect(wrapper.findAll('.search-result')).toHaveLength(2)
    await wrapper.get('.saved-search-run').trigger('click')
    await new Promise(resolve => setTimeout(resolve, 220))
    await flushPromises()
    expect(mocked.Search).toHaveBeenLastCalledWith(expect.objectContaining({
      cursor: '', query: 'план', namesOnly: true, exactTag: '', scopeId: 'folder',
    }))
    expect(wrapper.findAll('.search-result')).toHaveLength(1)
    expect(wrapper.text()).toContain('Папка')
  })

  it('does not search a saved item with an unavailable scope at the root', async () => {
    view.searches[0] = {
      id: 'saved-3', name: 'Пропавшая', query: 'план', namesOnly: false, exactTag: '',
      scopePath: 'Старая', scopeId: '', scopeAvailable: false,
    }
    const { wrapper } = await mountDialog()
    mocked.Search.mockClear()
    await wrapper.get('.saved-search-run').trigger('click')
    await flushPromises()
    expect(mocked.Search).not.toHaveBeenCalled()
    expect(wrapper.get('.search-message[role="alert"]').text()).toContain('Старая')
    expect(wrapper.get('.search-message[role="alert"]').text()).toContain('недоступна')
  })

  it('returns focus to the opener when closed', async () => {
    const { wrapper, trigger } = await mountDialog()
    wrapper.unmount()
    expect(document.activeElement).toBe(trigger)
  })
})
