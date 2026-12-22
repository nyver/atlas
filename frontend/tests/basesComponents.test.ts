// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings, BridgeError } from '../src/bridge'
import BasesView from '../src/features/bases/BasesView.vue'
import BasesBuilder from '../src/features/bases/BasesBuilder.vue'
import { useWorkspace } from '../src/features/workspace/store'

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

function tablePage(overrides: Record<string, unknown> = {}) {
  return {
    view: { type: 'TABLE' },
    columns: [
      { key: 'name', label: 'Микросервис', computed: false, editable: true },
      { key: 'rps', label: 'RPS', computed: false, editable: true },
      { key: 'rpm', label: 'rpm', computed: true, editable: false },
    ],
    rows: [{
      fileId: 'file-1', path: 'Systems/FCD/data-loader.md', title: 'Data Loader', revision: 'rev-1',
      values: [
        { kind: 'string', text: '<b>data-loader</b>' },
        { kind: 'number', text: '40000' },
        { kind: 'error', code: 'DIVISION_BY_ZERO', message: 'Деление на ноль' },
      ],
    }],
    totals: [{ func: 'COUNT', star: true, value: { kind: 'number', text: '1' } }],
    diagnostics: [], issueCount: 0, totalRows: 1, generation: 4, partial: false,
    ...overrides,
  }
}

async function mountView(props: Record<string, unknown> = {}) {
  const wrapper = mount(BasesView, {
    attachTo: document.body,
    props: { sessionId: 'session-1', query: 'FROM "Systems/FCD" SELECT name, rps, rps * 2 AS rpm', firstLine: 7, allowEdit: true, ...props },
    global: { plugins: [createPinia()] },
  })
  await flushPromises()
  await nextTick()
  await flushPromises()
  return wrapper
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
  vi.stubGlobal('IntersectionObserver', undefined)
  for (const key of Object.keys(mocked)) {
    if (typeof mocked[key]?.mockReset === 'function') mocked[key].mockReset()
  }
  mocked.BasesPage = vi.fn().mockResolvedValue(ok(tablePage()))
  mocked.CancelOverview = vi.fn().mockResolvedValue(ok({}))
  mocked.GetOperation = vi.fn().mockResolvedValue(ok({ status: 'unknown' }))
  mocked.SaveBasesCell = vi.fn().mockResolvedValue(ok({ fileId: 'file-1', revision: 'rev-2', path: 'Systems/FCD/data-loader.md', indexState: 'queued' }))
  mocked.RefreshFile = vi.fn().mockRejectedValue(new BridgeError('FILE_MISSING', 'Файл недоступен'))
})

describe('BasesView table rendering and loading', () => {
  it('loads a typed page, renders values as text and opens verified sources', async () => {
    const wrapper = await mountView()
    expect(mocked.BasesPage).toHaveBeenCalledTimes(1)
    const request = mocked.BasesPage.mock.calls[0][0]
    expect(request.sessionId).toBe('session-1')
    expect(request.query).toContain('FROM "Systems/FCD"')
    expect(typeof request.requestId).toBe('string')
    expect(wrapper.text()).toContain('Микросервис')
    expect(wrapper.text()).toContain('<b>data-loader</b>')
    expect(wrapper.html()).toContain('&lt;b&gt;data-loader&lt;/b&gt;')
    expect(wrapper.find('b').exists()).toBe(false)
    expect(wrapper.text()).toContain('Деление на ноль')
    expect(wrapper.text()).toContain('COUNT(*) = 1')
    await wrapper.find('.bases-row-open').trigger('click')
    expect(wrapper.emitted('open')?.[0]?.[0]).toMatchObject({ fileId: 'file-1', path: 'Systems/FCD/data-loader.md' })
    wrapper.unmount()
  })

  it('shows error with retry, then explicit empty result with saved settings', async () => {
    mocked.BasesPage = vi.fn()
      .mockRejectedValueOnce(new BridgeError('INDEX_UNAVAILABLE', 'Локальный индекс пока недоступен.', true))
      .mockResolvedValueOnce(ok(tablePage({
        rows: [], totalRows: 0, partial: false, issueCount: 2, diagnostics: [
          { path: 'Bad.md', code: 'invalid_header', message: 'Заголовок YAML не читается.' },
          { path: 'Systems/FCD/outbox.md', key: 'note', code: 'unsupported_object', message: 'Вложенные объекты не поддерживаются.' },
        ],
      })))
    const wrapper = await mountView()
    expect(wrapper.find('[role="alert"]').text()).toContain('Локальный индекс пока недоступен.')
    expect(wrapper.text()).not.toContain('Ни один документ')
    const retry = wrapper.findAll('button').find(button => button.text() === 'Повторить')
    expect(retry).toBeTruthy()
    await retry!.trigger('click')
    await flushPromises()
    await nextTick()
    expect(mocked.BasesPage).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('Ни один документ не соответствует запросу.')
    expect(wrapper.text()).toContain('Проблемных документов: 2')
    await wrapper.find('.bases-diagnostics button').trigger('click')
    expect(wrapper.text()).toContain('Bad.md')
    expect(wrapper.text()).toContain('Вложенные объекты не поддерживаются')
    wrapper.unmount()
  })

  it('shows partial banner and loading cancellation without letting a late answer replace state', async () => {
    let resolvePage!: (value: unknown) => void
    mocked.BasesPage = vi.fn(() => new Promise(resolve => { resolvePage = resolve }))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('Загрузка представления')
    const cancel = wrapper.findAll('button').find(button => button.text() === 'Отменить')
    expect(cancel).toBeTruthy()
    await cancel!.trigger('click')
    await nextTick()
    expect(wrapper.text()).toContain('Загрузка отменена')
    resolvePage(ok(tablePage({ partial: true })))
    await flushPromises()
    await nextTick()
    expect(wrapper.text()).not.toContain('Data Loader')
    expect(wrapper.text()).toContain('Загрузка отменена')
    wrapper.unmount()
  })
})

describe('BasesView cell editing and safety', () => {
  it('opens an explicit cell editor, validates negative action, cancels with Esc and restores focus', async () => {
    const wrapper = await mountView()
    const cell = wrapper.find('[data-row-path="Systems/FCD/data-loader.md"][data-col="rps"]')
    expect(cell.exists()).toBe(true)
    await cell.trigger('click')
    await nextTick()
    const dialog = wrapper.find('.bases-cell-editor')
    expect(dialog.exists()).toBe(true)
    expect(dialog.text()).toContain('Systems/FCD/data-loader.md')
    expect(dialog.text()).toContain('rps')
    const input = dialog.find('input')
    expect((input.element as HTMLInputElement).value).toBe('40000')
    await input.setValue('not-a-number')
    await nextTick()
    expect(wrapper.find('.bases-cell-error').text()).toContain('Введите конечное число')
    expect((wrapper.find('.bases-cell-editor input').element as HTMLInputElement).value).toBe('not-a-number')
    await input.trigger('keydown.esc')
    await flushPromises()
    expect(wrapper.find('.bases-cell-editor').exists()).toBe(false)
    expect(mocked.SaveBasesCell).not.toHaveBeenCalled()
    expect(document.activeElement).toBe(cell.element)
    wrapper.unmount()
  })

  it('reports a history failure without inviting a second cell write', async () => {
    mocked.SaveBasesCell.mockResolvedValueOnce(ok({
      fileId: 'file-1', revision: 'rev-2', historyWarning: { message: 'Не удалось записать историю' },
    }))
    const wrapper = await mountView()
    await wrapper.find('[data-row-path="Systems/FCD/data-loader.md"][data-col="rps"]').trigger('click')
    const dialog = wrapper.find('.bases-cell-editor')
    await dialog.find('input').setValue('42000')
    await dialog.findAll('button').find(button => button.text() === 'Сохранить')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('.bases-cell-editor').exists()).toBe(false)
    expect(wrapper.text()).toContain('Не удалось записать историю')
    expect(mocked.SaveBasesCell).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('saves one cell with revision, shows success and refreshes the view generation', async () => {
    const wrapper = await mountView()
    await wrapper.find('[data-row-path="Systems/FCD/data-loader.md"][data-col="rps"]').trigger('click')
    await nextTick()
    const dialog = wrapper.find('.bases-cell-editor')
    await dialog.find('input').setValue('42000')
    const save = dialog.findAll('button').find(button => button.text() === 'Сохранить')
    await save!.trigger('click')
    await flushPromises()
    expect(mocked.SaveBasesCell).toHaveBeenCalledTimes(1)
    const request = mocked.SaveBasesCell.mock.calls[0][0]
    expect(request).toMatchObject({
      sessionId: 'session-1', fileId: 'file-1', expectedRevision: 'rev-1', key: 'rps', kind: 'number', value: '42000',
    })
    expect(request.query).toContain('SELECT name')
    expect(request.operationId).toMatch(/[0-9a-f-]{36}/)
    expect(wrapper.find('.bases-cell-editor').exists()).toBe(false)
    expect(wrapper.text()).toContain('Сохранено: Systems/FCD/data-loader.md · rps')
    // A new generation arrives from the index event and reloads the page.
    mocked.BasesPage.mockResolvedValueOnce(ok(tablePage({ generation: 5, rows: [{
      fileId: 'file-1', path: 'Systems/FCD/data-loader.md', title: 'Data Loader', revision: 'rev-2',
      values: [{ kind: 'string', text: 'data-loader' }, { kind: 'number', text: '42000' }, { kind: 'number', text: '84000' }],
    }] })))
    await wrapper.setProps({ epoch: 2 })
    await flushPromises()
    await nextTick()
    await flushPromises()
    expect(mocked.BasesPage).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('42000')
    expect(wrapper.text()).toContain('84000')
    wrapper.unmount()
  })

  it('keeps the entered value when the target tab has unsaved edits or backend refuses', async () => {
    const wrapper = await mountView()
    const store = useWorkspace()
    store.tabs.push({
      key: 'tab-1', path: 'Systems/FCD/data-loader.md', fileId: 'file-1', dirty: true,
      editSeq: 3, saving: false, missing: false, uncertain: false, external: false, mode: 'edit',
      base: { fileId: 'file-1', path: 'Systems/FCD/data-loader.md', revision: 'rev-1', text: '', bom: false, eol: 'LF', finalNewline: true, readOnly: false, readOnlyReason: '' },
      previewScroll: 0, editorScroll: 0, cursor: 0, selectionAnchor: 0,
    } as never)
    await wrapper.find('[data-row-path="Systems/FCD/data-loader.md"][data-col="rps"]').trigger('click')
    await nextTick()
    const dialog = wrapper.find('.bases-cell-editor')
    await dialog.find('input').setValue('42000')
    await dialog.findAll('button').find(button => button.text() === 'Сохранить')!.trigger('click')
    await flushPromises()
    expect(mocked.SaveBasesCell).not.toHaveBeenCalled()
    expect(wrapper.find('.bases-cell-editor').exists()).toBe(true)
    expect(wrapper.find('.bases-cell-error').text()).toContain('несохранённые правки')
    expect((wrapper.find('.bases-cell-editor input').element as HTMLInputElement).value).toBe('42000')
    // Remove the conflict and make backend reject a definite validation error:
    // input remains and a fresh operation ID is generated for the next attempt.
    store.tabs.splice(0, store.tabs.length)
    mocked.SaveBasesCell.mockRejectedValueOnce(new BridgeError('INVALID_PROPERTY', 'Проверьте значение свойства.', false))
    await wrapper.find('.bases-cell-editor').findAll('button').find(button => button.text() === 'Сохранить')!.trigger('click')
    await flushPromises()
    expect(wrapper.find('.bases-cell-editor').exists()).toBe(true)
    expect((wrapper.find('.bases-cell-editor input').element as HTMLInputElement).value).toBe('42000')
    expect(wrapper.find('.bases-cell-error').text()).toContain('Проверьте значение свойства.')
    expect(mocked.SaveBasesCell.mock.calls[0][0].operationId).not.toBe(mocked.SaveBasesCell.mock.calls[1]?.[0]?.operationId ?? '')
    wrapper.unmount()
  })

  it('checks a lost response through GetOperation without rewriting the value', async () => {
    mocked.SaveBasesCell = vi.fn().mockRejectedValue(new BridgeError('SAVE_UNCERTAIN', 'Ответ потерян.'))
    mocked.GetOperation = vi.fn().mockResolvedValue(ok({
      status: 'saved', receipt: { fileId: 'file-1', revision: 'rev-2', path: 'Systems/FCD/data-loader.md', indexState: 'queued' },
    }))
    const wrapper = await mountView()
    await wrapper.find('[data-row-path="Systems/FCD/data-loader.md"][data-col="rps"]').trigger('click')
    await nextTick()
    const dialog = wrapper.find('.bases-cell-editor')
    await dialog.find('input').setValue('43000')
    await dialog.findAll('button').find(button => button.text() === 'Сохранить')!.trigger('click')
    await flushPromises()
    expect(mocked.SaveBasesCell).toHaveBeenCalledTimes(1)
    expect(mocked.GetOperation).toHaveBeenCalledTimes(1)
    expect(mocked.GetOperation.mock.calls[0][0].operationId).toBe(mocked.SaveBasesCell.mock.calls[0][0].operationId)
    expect(wrapper.find('.bases-cell-editor').exists()).toBe(false)
    expect(wrapper.text()).toContain('Сохранено: Systems/FCD/data-loader.md · rps')
    expect(mocked.SaveBasesCell).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })
})

describe('BasesView Kanban, Calendar and Gallery views', () => {
  it('renders kanban columns including the no-value column and loads more per column', async () => {
    mocked.BasesPage = vi.fn().mockResolvedValue(ok({
      view: { type: 'KANBAN', field: 'status' },
      columns: [{ key: 'name', label: 'name', computed: false, editable: true }],
      rows: [], totals: [], diagnostics: [], issueCount: 0, totalRows: 3, generation: 1, partial: false,
      kanban: [
        { key: 'string\u0000production', value: { kind: 'string', text: 'production' }, title: 'production', count: 2,
          rows: [
            { fileId: 'a', path: 'a.md', title: 'A', revision: 'r', values: [{ kind: 'string', text: 'a' }] },
            { fileId: 'b', path: 'b.md', title: 'B', revision: 'r', values: [{ kind: 'string', text: 'b' }] },
          ],
          hasMore: true, nextOffset: 2, nextCursor: 'token-column' },
        { key: 'missing', value: { kind: 'null' }, title: 'Без значения', count: 1, rows: [
          { fileId: 'c', path: 'c.md', title: 'C', revision: 'r', values: [{ kind: 'string', text: 'c' }] },
        ] },
      ],
    }))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('production')
    expect(wrapper.text()).toContain('Без значения')
    expect(wrapper.findAll('.bases-kanban-column')).toHaveLength(2)
    mocked.BasesPage.mockResolvedValueOnce(ok({
      view: { type: 'KANBAN', field: 'status' }, columns: [], rows: [], totals: [], diagnostics: [], issueCount: 0,
      totalRows: 3, generation: 1, partial: false, cursorKind: 'kanban', target: 'string\u0000production',
      kanban: [{ key: 'string\u0000production', value: { kind: 'string', text: 'production' }, title: 'production',
        count: 3, rows: [{ fileId: 'd', path: 'd.md', title: 'D', revision: 'r', values: [{ kind: 'string', text: 'd' }] }],
        hasMore: false, nextOffset: 0 }],
    }))
    await wrapper.find('[data-column-key]').trigger('click')
    await flushPromises()
    expect(mocked.BasesPage.mock.calls[1][0].cursor).toBe('token-column')
    expect(wrapper.findAll('.bases-kanban-column')).toHaveLength(2)
    expect(wrapper.text()).toContain('D')
    wrapper.unmount()
  })

  it('renders calendar leap day without timezone shifts, invalid no-date items and month navigation', async () => {
    const calendarPage = (month: string, day: string, title: string) => ({
      view: { type: 'CALENDAR', field: 'review_on' },
      columns: [{ key: 'name', label: 'name', computed: false, editable: true }],
      rows: [], totals: [{ func: 'COUNT', star: true, value: { kind: 'number', text: '3' } }],
      diagnostics: [], issueCount: 0, totalRows: 3, generation: 1, partial: false,
      calendar: {
        month, monthCount: 1, hasMore: false, noDateCount: 2, noDateHasMore: true, noDateNextOffset: 2,
        noDateNextCursor: 'token-nodate',
        days: [{ date: day, rows: [{ fileId: 'a', path: 'Leap.md', title, revision: 'r', values: [{ kind: 'string', text: 'Leap' }] }] }],
        noDate: [
          { row: { fileId: 'b', path: 'Invalid.md', title: 'Invalid', revision: 'r', values: [{ kind: 'string', text: 'Invalid' }] },
            value: { kind: 'string', text: '2027-02-29' }, invalid: true, reason: 'INVALID_DATE' },
          { row: { fileId: 'c', path: 'Missing.md', title: 'Missing', revision: 'r', values: [{ kind: 'string', text: 'Missing' }] },
            value: { kind: 'null' } },
        ],
      },
    })
    mocked.BasesPage = vi.fn().mockResolvedValue(ok(calendarPage('2028-02', '2028-02-29', 'Leap')))
    const wrapper = await mountView()
    expect(wrapper.text()).toContain('Февраль 2028')
    const leapCell = wrapper.find('[data-date="2028-02-29"]')
    expect(leapCell.exists()).toBe(true)
    expect(leapCell.text()).toContain('29')
    expect(leapCell.text()).toContain('Leap')
    expect(wrapper.text()).toContain('Некорректное значение: 2027-02-29')
    expect(wrapper.text()).toContain('Без даты')
    expect(wrapper.text()).toContain('COUNT(*) = 3')
    expect(wrapper.findAll('.bases-calendar-day')).toHaveLength(29)
    mocked.BasesPage.mockResolvedValueOnce(ok(calendarPage('2028-03', '2028-03-01', 'March')))
    await wrapper.find('[aria-label="Следующий месяц"]').trigger('click')
    await flushPromises()
    await nextTick()
    await flushPromises()
    expect(mocked.BasesPage.mock.calls[1][0].month).toBe('2028-03')
    expect(wrapper.text()).toContain('Март 2028')
    expect(wrapper.find('[data-date="2028-03-01"]').text()).toContain('March')
    wrapper.unmount()
  })

  it('renders gallery cards and a view switcher that persists the new definition', async () => {
    mocked.BasesPage = vi.fn().mockResolvedValue(ok({
      view: { type: 'GALLERY' },
      columns: [{ key: 'name', label: 'Микросервис', computed: false, editable: true }],
      rows: [{ fileId: 'a', path: 'a.md', title: 'A', revision: 'r', values: [{ kind: 'string', text: 'alpha' }] }],
      totals: [], diagnostics: [], issueCount: 0, totalRows: 1, generation: 1, partial: false,
    }))
    mocked.ParseBases = vi.fn().mockResolvedValue(ok({
      definition: { from: '.', select: [{ field: 'name' }], view: { type: 'TABLE' } },
      text: 'FROM "."\nSELECT name\nVIEW TABLE',
      columns: [], view: { type: 'TABLE' },
    }))
    const { default: AtlasQueryBlock } = await import('../src/features/bases/AtlasQueryBlock.vue')
    const wrapper = mount(AtlasQueryBlock, {
      attachTo: document.body,
      props: {
        sessionId: 'session-1', query: 'FROM "."\nSELECT name\nVIEW GALLERY', firstLine: 2,
        from: 0, to: 35, blockText: '```atlas-query\nFROM "."\nSELECT name\nVIEW GALLERY\n```',
        tabKey: 'tab-x', readOnly: false, allowCellEdit: true, epoch: 1,
      },
      global: { plugins: [createPinia()] },
    })
    await flushPromises()
    await nextTick()
    await flushPromises()
    expect(wrapper.find('.bases-gallery').exists()).toBe(true)
    expect(wrapper.text()).toContain('alpha')
    expect(wrapper.find('.atlas-query-block-error').exists()).toBe(false)
    // Read-only disables definition controls but keeps source and navigation.
    const readOnlyWrapper = mount(AtlasQueryBlock, {
      props: {
        sessionId: 'session-1', query: 'FROM "."\nSELECT name', firstLine: 2,
        from: 0, to: 20, blockText: '```atlas-query\nFROM "."\nSELECT name\n```', tabKey: 'tab-y', readOnly: true,
      },
      global: { plugins: [createPinia()] },
    })
    await flushPromises()
    expect(readOnlyWrapper.find('.bases-configure-button').attributes('disabled')).toBeDefined()
    expect(readOnlyWrapper.findAll('.bases-view-button').every(button => button.attributes('disabled') !== undefined)).toBe(true)
    wrapper.unmount()
    readOnlyWrapper.unmount()
  })
})

describe('BasesBuilder form', () => {
  interface MockColumn { field?: string; formula?: string; name?: string; label?: string }
  interface MockDefinition {
    from: string
    select: MockColumn[]
    where?: { field: string; op: string; value: { kind: string; text: string } }[]
    orderBy?: { key: string; desc?: boolean }[]
    totals?: { func: string; key?: string; star?: boolean }[]
    view: { type: string; field?: string }
  }
  const definition: MockDefinition = { from: 'Systems/FCD', select: [{ field: 'name' }], where: [], orderBy: [], totals: [], view: { type: 'TABLE' } }

  function mockParser() {
    mocked.ParseBases = vi.fn(async (request: { definition?: MockDefinition; text?: string }) => {
      const def = request.definition
      if (!def) return { value: { definition, text: 'FROM "Systems/FCD"\nSELECT name', columns: [], view: definition.view } }
      if (!def.from.trim()) throw new BridgeError('BASES_SCOPE', 'Папка FROM не может быть пустой. (1:6)', false)
      if (!def.select.length) throw new BridgeError('BASES_SYNTAX', 'SELECT не может быть пустым. (1:1)', false)
      for (const column of def.select) {
        if (column.formula !== undefined && (!column.formula?.trim() || !column.name?.trim())) {
          throw new BridgeError('BASES_SYNTAX', 'Для вычисляемой колонки обязательно укажите AS имя. (1:1)', false)
        }
      }
      if ((def.view.type === 'KANBAN' || def.view.type === 'CALENDAR') && !def.view.field) {
        throw new BridgeError('BASES_SYNTAX', 'Укажите поле раскладки.', false)
      }
      const select = def.select.map(column => column.formula
        ? `${column.formula} AS ${column.name}`
        : `${column.field}${column.label ? ` AS "${column.label}"` : ''}`).join(', ')
      const where = (def.where ?? []).map(condition => `${condition.field} ${condition.op} ${condition.value.kind === 'string' ? `"${condition.value.text}"` : condition.value.text}`).join(' AND ')
      const orderBy = (def.orderBy ?? []).map(order => `${order.key} ${order.desc ? 'DESC' : 'ASC'}`).join(', ')
      const totals = (def.totals ?? []).map(total => `${total.func}(${total.star ? '*' : total.key})`).join(', ')
      return { value: {
        definition: def,
        text: `FROM "${def.from}"\nSELECT ${select}` +
          (where ? `\nWHERE ${where}` : '') +
          (orderBy ? `\nORDER BY ${orderBy}` : '') +
          (totals ? `\nTOTALS ${totals}` : '') +
          `\nVIEW ${def.view.type}${def.view.field ? ` BY ${def.view.field}` : ''}`,
        columns: [], view: def.view,
      } }
    })
    mocked.BasesKeys = vi.fn().mockResolvedValue(ok(['name', 'status', 'rps']))
  }

  async function waitFor(ms = 180) {
    await new Promise(resolve => setTimeout(resolve, ms))
    await flushPromises()
    await nextTick()
  }

  it('loads keys, previews definitions, reports and fixes validation errors, and cancels without changes', async () => {
    mockParser()
    const wrapper = mount(BasesBuilder, {
      props: { sessionId: 'session-1', definition, firstLine: 6 },
      global: { plugins: [createPinia()] },
    })
    await flushPromises()
    await waitFor(20)
    expect(mocked.ParseBases).toHaveBeenCalled()
    expect(mocked.BasesKeys).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 'session-1', folder: 'Systems/FCD' }))
    expect(wrapper.text()).toContain('Доступные ключи (3)')
    expect(wrapper.emitted('preview')?.at(-1)?.[0]).toMatchObject({ valid: true })
    expect(wrapper.emitted('preview')!.at(-1)![0].text).toContain('FROM "Systems/FCD"')
    // Switch the first column to a formula: empty name/expression shows an error with full-document coordinates.
    const columnType = wrapper.find('[aria-label="Тип колонки 1"]')
    await columnType.setValue('formula')
    await waitFor()
    expect(wrapper.find('.bases-builder-error').exists()).toBe(true)
    expect(wrapper.find('.bases-builder-error').text()).toContain('строка 6')
    // Fill a valid formula and label: preview becomes valid again.
    await wrapper.find('[aria-label="Формула колонки 1"]').setValue('rps * 60')
    await wrapper.find('[aria-label="Имя формулы колонки 1"]').setValue('rpm')
    await waitFor()
    expect(wrapper.findAll('.bases-builder-error')).toHaveLength(0)
    expect(wrapper.emitted('preview')!.at(-1)![0].text).toContain('rps * 60 AS rpm')
    // Change folder and verify keys reload from the new scope.
    const folder = wrapper.find('.bases-builder-folder input')
    await folder.setValue('Systems/FCD/Sub')
    await waitFor(420)
    expect(mocked.BasesKeys).toHaveBeenLastCalledWith(expect.objectContaining({ folder: 'Systems/FCD/Sub' }))
    // Add and hide/reorder condition/order/total controls.
    await wrapper.findAll('button').find(button => button.text() === 'Добавить условие')!.trigger('click')
    await wrapper.find('[aria-label="Поле условия 1"]').setValue('status')
    await wrapper.find('[aria-label="Значение условия 1"]').setValue('production')
    await wrapper.findAll('button').find(button => button.text() === 'Добавить сортировку')!.trigger('click')
    await wrapper.find('[aria-label="Ключ сортировки 1"]').setValue('rpm')
    await wrapper.find('[aria-label="Направление сортировки 1"]').setValue('DESC')
    await wrapper.findAll('button').find(button => button.text() === 'Добавить итог')!.trigger('click')
    await waitFor()
    const preview = wrapper.emitted('preview')!.at(-1)![0]
    expect(preview.valid).toBe(true)
    expect(preview.text).toContain('WHERE status = "production"')
    expect(preview.text).toContain('ORDER BY rpm DESC')
    expect(preview.text).toContain('TOTALS COUNT(*)')
    // Apply emits canonical text; a new valid definition includes all settings.
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.emitted('apply')?.[0]?.[0]?.text).toContain('TOTALS COUNT(*)')
    // Cancel emits cancel without apply.
    const cancelWrapper = mount(BasesBuilder, {
      props: { sessionId: 'session-1', definition, firstLine: 6 },
      global: { plugins: [createPinia()] },
    })
    await flushPromises()
    const cancelButton = cancelWrapper.findAll('button').find(button => button.text() === 'Отмена')
    await cancelButton!.trigger('click')
    expect(cancelWrapper.emitted('cancel')).toBeTruthy()
    wrapper.unmount()
    cancelWrapper.unmount()
  })
})
