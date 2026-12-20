// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import CollectionsView from '../src/features/knowledge/CollectionsView.vue'
import ProblemsView from '../src/features/knowledge/ProblemsView.vue'
import GraphView from '../src/features/knowledge/GraphView.vue'
import NoteLinks from '../src/features/search/NoteLinks.vue'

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
const revision = 'r1'

function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(res => { resolve = res })
  return { promise, resolve }
}

function collectionPage(items: unknown[], nextCursor = '', partial = false) {
  return { generation: 1, partial, nextCursor, items }
}

async function mountCollections() {
  const pinia = createPinia()
  setActivePinia(pinia)
  return mount(CollectionsView, {
    global: { plugins: [pinia] },
    props: { sessionId: 's1', generation: 1, indexKey: 'true:', updating: false },
  })
}

describe('knowledge health views', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocked.NavigationSettings.mockResolvedValue(ok({ revision: 'n1', searches: [], favorites: ['A.md'] }))
    mocked.SetFavorite.mockImplementation(async (request?: Record<string, unknown>) => ok({
      revision: 'n2', searches: [], favorites: request?.favorite ? ['A.md', 'B.md'] : [],
    }))
  })

  it('collections paginate, open documents and change favorites', async () => {
    mocked.FavoritesPage.mockImplementation(async (request?: Record<string, unknown>) => ok(
      request?.cursor === 'next'
        ? collectionPage([{ fileId: 'older', path: 'Older.md', title: 'Older', revision, available: true }])
        : collectionPage([
          { fileId: 'one', path: 'A.md', title: 'A', revision, available: true },
          { fileId: '', path: 'Old.md', title: 'Old', revision: '', available: false },
        ], 'next', true),
    ))
    mocked.RecentDocuments.mockResolvedValue(ok(collectionPage([
      { fileId: 'two', path: 'B.md', title: 'B', revision, available: true },
    ])))
    mocked.OrphanNotes.mockResolvedValue(ok(collectionPage([])))
    const wrapper = await mountCollections()
    await flushPromises()
    expect(wrapper.text()).toContain('Данные неполные')
    expect(wrapper.text()).toContain('Old.md')
    expect(wrapper.find('.collection-unavailable').exists()).toBe(true)
    await wrapper.findAll('button').find(button => button.text() === 'A')!.trigger('click')
    expect(wrapper.emitted('open')?.[0]).toEqual(['one'])
    await wrapper.findAll('button').find(button => button.text() === 'Показать ещё')!.trigger('click')
    await flushPromises()
    expect(mocked.FavoritesPage).toHaveBeenLastCalledWith(expect.objectContaining({ cursor: 'next' }))
    expect(wrapper.text()).toContain('Older.md')
    await wrapper.get('[aria-label="Убрать из избранного Old.md"]').trigger('click')
    await flushPromises()
    expect(mocked.SetFavorite).toHaveBeenCalledWith(expect.objectContaining({ path: 'Old.md', favorite: false }))
    expect(wrapper.findAll('.collection-list li')).toHaveLength(2)
    await wrapper.findAll('button').find(button => button.text() === 'Недавние')!.trigger('click')
    await flushPromises()
    await wrapper.get('[aria-label="В избранное B.md"]').trigger('click')
    await flushPromises()
    expect(mocked.SetFavorite).toHaveBeenCalledWith(expect.objectContaining({ fileId: 'two', favorite: true }))
    await wrapper.findAll('button').find(button => button.text() === 'Без связей')!.trigger('click')
    await flushPromises()
    expect(mocked.OrphanNotes).toHaveBeenCalled()
    expect(wrapper.text()).toContain('Заметок без связей нет')
  })

  it('problem center filters states, paginates and resolves candidates', async () => {
    const problem = (id: string, state: string, fileId = 'one') => ({
      linkId: id, fileId, path: 'A.md', revision, target: state === 'ambiguous' ? 'Same' : 'Missing',
      label: '', relation: 'wiki', state, snippet: 'текст', line: 3, wiki: true,
    })
    mocked.LinkProblems.mockImplementation(async (request?: Record<string, unknown>) => ok({
      generation: 1, partial: false,
      items: request?.state === 'ambiguous'
        ? [problem(request?.cursor ? 'l2' : 'l1', 'ambiguous')]
        : [problem('l0', 'missing')],
      nextCursor: request?.state === 'ambiguous' && !request?.cursor ? 'pnext' : '',
    }))
    mocked.ResolveDocumentLink.mockResolvedValue(ok({
      state: 'ambiguous', candidates: [
        { node: { id: 'two', path: 'B/Same.md', kind: 'note', name: 'Same.md', readOnly: false }, line: 0, revision: 'r2' },
      ],
    }))
    const wrapper = mount(ProblemsView, {
      props: { sessionId: 's1', generation: 1, indexKey: 'true:', updating: false },
    })
    await flushPromises()
    expect(wrapper.text()).toContain('Цель отсутствует')
    await wrapper.get('select[aria-label="Вид проблемы"]').setValue('ambiguous')
    await flushPromises()
    expect(mocked.LinkProblems).toHaveBeenLastCalledWith(expect.objectContaining({ state: 'ambiguous', cursor: '' }))
    await wrapper.findAll('button').find(button => button.text() === 'Показать ещё')!.trigger('click')
    await flushPromises()
    expect(mocked.LinkProblems).toHaveBeenLastCalledWith(expect.objectContaining({ state: 'ambiguous', cursor: 'pnext' }))
    expect(wrapper.findAll('.problem-list > li')).toHaveLength(2)
    await wrapper.findAll('button').find(button => button.text() === 'Открыть строку')!.trigger('click')
    expect(wrapper.emitted('open')?.[0]).toEqual(['one', revision, 3])
    await wrapper.findAll('button').find(button => button.text() === 'Кандидаты')!.trigger('click')
    await flushPromises()
    expect(mocked.ResolveDocumentLink).toHaveBeenCalledWith(expect.objectContaining({ fromId: 'one', target: 'Same', wiki: true }))
    await wrapper.findAll('button').find(button => button.text().includes('B/Same.md'))!.trigger('click')
    expect(wrapper.emitted('open')?.at(-1)).toEqual(['two', 'r2', 0])
  })

  it('graph uses center depth and shared filters and discards late answers', async () => {
    let mode = 'normal'
    const oldRequest = deferred<{ value: unknown }>()
    const calls: Record<string, unknown>[] = []
    mocked.CancelOverview.mockResolvedValue(ok({}))
    mocked.KnowledgeGraph.mockImplementation(async (request?: Record<string, unknown>) => {
      calls.push(request ?? {})
      if (mode === 'hold' && request?.relation === 'markdown') return oldRequest.promise
      const nodes = mode === 'single'
        ? [{ fileId: 'c', path: 'A.md', title: 'Center' }]
        : [{ fileId: 'c', path: 'A.md', title: 'Center' }, { fileId: 'n', path: 'B.md', title: 'Neighbor' }]
      return ok({
        generation: 1, partial: false, limited: mode === 'single',
        centerId: request?.centerId ?? '',
        nodes, edges: mode === 'single' ? [] : [{ fromId: 'c', toId: 'n' }],
      })
    })
    const wrapper = mount(GraphView, {
      props: {
        sessionId: 's1', generation: 1, indexKey: 'true:', updating: false,
        folders: [{ id: 'f', path: 'Папка' }], centerId: 'c', centerPath: 'A.md',
      },
    })
    await flushPromises()
    expect(calls[0]).toMatchObject({ centerId: 'c', depth: 1, scopeId: '', exactTag: '', relation: '' })
    expect(wrapper.text()).toContain('центр')
    expect(wrapper.text()).toContain('A.md')
    await wrapper.get('select[aria-label="Глубина графа"]').setValue('2')
    await flushPromises()
    expect(calls.at(-1)).toMatchObject({ centerId: 'c', depth: 2 })
    await wrapper.get('select[aria-label="Область"]').setValue('f')
    await wrapper.get('input[aria-label="Точный тег"]').setValue('api')
    await wrapper.get('select[aria-label="Тип связи"]').setValue('wiki')
    await flushPromises()
    expect(calls.at(-1)).toMatchObject({ centerId: 'c', depth: 2, scopeId: 'f', exactTag: 'api', relation: 'wiki' })
    await wrapper.findAll('button').find(button => button.text() === 'Сбросить фильтры')!.trigger('click')
    await flushPromises()
    expect(calls.at(-1)).toMatchObject({ centerId: 'c', depth: 2, scopeId: '', exactTag: '', relation: '' })
    mode = 'hold'
    await wrapper.get('select[aria-label="Тип связи"]').setValue('markdown')
    await nextTick()
    await wrapper.get('select[aria-label="Тип связи"]').setValue('embed')
    await flushPromises()
    const current = wrapper.findAll('.graph-documents li button')
    expect(current).toHaveLength(2)
    oldRequest.resolve(ok({
      generation: 1, partial: false, limited: false, centerId: 'c',
      nodes: [{ fileId: 'stale', path: 'Stale.md', title: 'Stale' }], edges: [],
    }))
    await flushPromises()
    expect(wrapper.text()).not.toContain('Stale.md')
    mode = 'single'
    await wrapper.findAll('button').find(button => button.text() === 'Вся база')!.trigger('click')
    await flushPromises()
    expect(calls.at(-1)).toMatchObject({ centerId: '', depth: 0 })
    expect(wrapper.text()).toContain('Показана часть графа')
    expect(wrapper.findAll('.graph-documents li button')).toHaveLength(1)
    expect(wrapper.find('.graph-documents li button').text()).toContain('← 0 вход. · → 0 исход.')
  })

  it('document details run paged mentions and protect against a previous task', async () => {
    const taskId = '11111111-1111-4111-8111-111111111111'
    const hash = 'sha256:' + 'a'.repeat(64)
    mocked.Backlinks.mockResolvedValue(ok({
      generation: 1, partial: false, revision: hash, properties: {}, tags: [], headings: [],
      backlinks: [], outgoing: [], incomingCursor: '', outgoingCursor: '',
    }))
    const mention = {
      fileId: 'two', path: 'B.md', revision: 'r2', line: 5, snippet: 'план работ в тексте',
    }
    mocked.StartMentions.mockResolvedValue(ok({
      taskId, state: 'running', title: 'Запись', targetRevision: hash,
      processed: 0, total: 2, partial: false, limited: false, generation: 1,
    }))
    let polls = 0
    mocked.MentionsStatus.mockImplementation(async () => {
      polls++
      return ok({
        taskId, state: 'complete', title: 'Запись', targetRevision: hash,
        processed: 2, total: 2, partial: polls > 1, limited: false, generation: 1,
      })
    })
    mocked.MentionsPage.mockResolvedValue(ok({
      taskId, state: 'complete', title: 'Запись', targetRevision: hash,
      processed: 2, total: 2, partial: false, limited: false, generation: 1,
      nextCursor: '', items: [mention],
    }))
    mocked.CancelMentions.mockResolvedValue(ok({}))
    const wrapper = mount(NoteLinks, {
      props: {
        sessionId: 's1', fileId: 'one', generation: 1, revision: hash,
        indexKey: 'true:', updating: false, dirty: false,
      },
    })
    await flushPromises()
    expect(mocked.StartMentions).toHaveBeenCalledWith(expect.objectContaining({ fileId: 'one', revision: hash }))
    await new Promise(resolve => setTimeout(resolve, 120))
    await flushPromises()
    expect(wrapper.text()).toContain('B.md · 5')
    expect(wrapper.text()).toContain('план работ в тексте')
    await wrapper.findAll('button').find(button => button.text() === 'B.md · 5')!.trigger('click')
    const emitted = wrapper.emitted('mention')?.[0]?.[0] as unknown as Record<string, unknown>
    expect(emitted).toMatchObject({ fileId: 'two', revision: 'r2', line: 5 })
    await wrapper.setProps({ fileId: 'two' })
    await flushPromises()
    expect(mocked.CancelMentions).toHaveBeenCalledWith(expect.objectContaining({ taskId }))
    wrapper.unmount()
    expect(mocked.CancelMentions).toHaveBeenCalled()
  })
})
