// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings, BridgeError } from '../src/bridge'
import QuickCaptureDialog from '../src/features/capture/QuickCaptureDialog.vue'
import { useWorkspace, type Tab } from '../src/features/workspace/store'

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

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

function tabFor(store: ReturnType<typeof useWorkspace>, overrides: Partial<Tab> = {}): Tab {
  const tab: Tab = {
    key: 'tab-1', docKey: 'document:test:target', path: 'Daily/2026-12-20.md', fileId: 'target',
    base: {
      fileId: 'target', path: 'Daily/2026-12-20.md', text: 'база\n', revision: 'r1',
      bom: false, eol: 'LF', finalNewline: true, readOnly: false,
    } as Tab['base'],
    editSeq: 0, dirty: false, mode: 'edit', saving: false, missing: false, uncertain: false, external: false,
    previewScroll: 0, editorScroll: 0, cursor: 0, selectionAnchor: 0, ...overrides,
  }
  store.tabs.push(tab)
  return store.tabs[store.tabs.length - 1]
}

function setupMocks() {
  mocked.ListDir.mockResolvedValue(ok({ items: [], nextCursor: '', skipped: 0 }))
  mocked.PrepareCapture.mockImplementation(async (request?: Record<string, unknown>) => {
    if (request?.destination === 'today') {
      return ok({ destination: 'today', path: 'Daily/2026-12-20.md', exists: false })
    }
    return ok({
      destination: 'inbox',
      path: `Inbox/2026-12-20_14-35-09-${request?.operationId}.md`,
      exists: false,
    })
  })
  mocked.CaptureText.mockImplementation(async (request?: Record<string, unknown>) => {
    const path = request?.destination === 'today'
      ? 'Daily/2026-12-20.md'
      : `Inbox/2026-12-20_14-35-09-${request?.operationId}.md`
    return ok({
      node: { id: 'created', name: path.split('/').at(-1), path, kind: 'note', readOnly: false },
      revision: 'r-new', created: true,
    })
  })
  mocked.GetOperation.mockResolvedValue(ok({ status: 'unknown' }))
}

async function mountDialog(props: Partial<{
  sessionId: string; defaultDestination: string; settingsProblem: string
}> = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useWorkspace()
  store.active = { sessionId: 's1', rootId: 'root' } as never
  const trigger = document.createElement('button')
  trigger.textContent = 'Захват'
  document.body.appendChild(trigger)
  trigger.focus()
  const wrapper = mount(QuickCaptureDialog, {
    props: { sessionId: 's1', defaultDestination: 'inbox', ...props },
    global: { plugins: [pinia] },
    attachTo: document.body,
  })
  await flushPromises()
  await nextTick()
  return { wrapper, store, trigger }
}

describe('QuickCaptureDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.show = function show() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
    for (const name of ['ListDir', 'PrepareCapture', 'CaptureText', 'GetOperation', 'SaveFile']) {
      mocked[name].mockReset()
    }
    setupMocks()
  })

  it('фокусирует поле, блокирует пустой ввод и отправляет одну операцию с разовым назначением', async () => {
    const { wrapper, store, trigger } = await mountDialog()
    const textarea = wrapper.find('textarea[aria-label="Текст захвата"]')
    expect(document.activeElement).toBe(textarea.element)
    const submit = wrapper.find('button[type="submit"]')
    expect((submit.element as HTMLButtonElement).disabled).toBe(true)
    await textarea.setValue('   \n  ')
    expect((submit.element as HTMLButtonElement).disabled).toBe(true)
    await textarea.setValue('первая строка\nвторая строка')
    expect((submit.element as HTMLButtonElement).disabled).toBe(false)
    await wrapper.find('select[aria-label="Назначение"]').setValue('today')
    await textarea.trigger('keydown', { key: 'Enter', ctrlKey: true })
    await flushPromises()
    expect(mocked.PrepareCapture).toHaveBeenCalledTimes(1)
    expect(mocked.CaptureText).toHaveBeenCalledTimes(1)
    const prepare = mocked.PrepareCapture.mock.calls[0][0]
    const capture = mocked.CaptureText.mock.calls[0][0]
    expect(prepare).toMatchObject({ sessionId: 's1', destination: 'today' })
    expect(capture).toMatchObject({
      sessionId: 's1', destination: 'today', text: 'первая строка\nвторая строка',
    })
    expect(capture.operationId).toBe(prepare.operationId)
    expect(wrapper.emitted('close')).toBeTruthy()
    expect(store.notice).toContain('Захват сохранён: Daily/2026-12-20.md')
    expect(store.notesSettings?.settings.captureDestination).toBeUndefined()
    wrapper.unmount()
    expect(document.activeElement).toBe(trigger)
  })

  it('не отправляет повторно во время отправки', async () => {
    const { wrapper } = await mountDialog()
    const pending = deferred<{ value: unknown }>()
    mocked.CaptureText.mockReturnValueOnce(pending.promise)
    await wrapper.find('textarea').setValue('текст')
    await wrapper.find('textarea').trigger('keydown', { key: 'Enter', ctrlKey: true })
    await flushPromises()
    expect(wrapper.emitted('sending')?.[0]?.[0]).toBe(true)
    const button = wrapper.find('button[type="submit"]')
    expect((button.element as HTMLButtonElement).disabled).toBe(true)
    await button.trigger('click')
    await wrapper.find('textarea').trigger('keydown', { key: 'Enter', ctrlKey: true })
    expect(mocked.PrepareCapture).toHaveBeenCalledTimes(1)
    expect(mocked.CaptureText).toHaveBeenCalledTimes(1)
    pending.resolve(ok({
      node: { id: 'created', name: 'x.md', path: 'Inbox/x.md', kind: 'note', readOnly: false },
      revision: 'r', created: true,
    }))
    await flushPromises()
    expect(wrapper.emitted('sending')?.[1]?.[0]).toBe(false)
    wrapper.unmount()
  })

  it('сохраняет ввод при отказе и повторяет с новым ID', async () => {
    const { wrapper } = await mountDialog()
    mocked.CaptureText.mockRejectedValueOnce(new Error('Это имя уже занято.'))
    await wrapper.find('textarea').setValue('важный текст')
    await wrapper.find('select').setValue('inbox')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toContain('Это имя уже занято.')
    expect(wrapper.emitted('close')).toBeFalsy()
    expect((wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('важный текст')
    expect((wrapper.find('select').element as HTMLSelectElement).value).toBe('inbox')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.CaptureText).toHaveBeenCalledTimes(2)
    const first = mocked.CaptureText.mock.calls[0][0]
    const second = mocked.CaptureText.mock.calls[1][0]
    expect(first.operationId).not.toBe(second.operationId)
    expect(wrapper.emitted('close')).toBeTruthy()
    wrapper.unmount()
  })

  it('обновляет чистую целевую вкладку и блокирует изменённую, ячейку и незавершённое сохранение', async () => {
    const { wrapper, store } = await mountDialog({ defaultDestination: 'today' })
    const tab = tabFor(store)
    mocked.PrepareCapture.mockResolvedValue(ok({
      destination: 'today', path: tab.path, exists: true, fileId: 'target', revision: 'r1',
    }))
    mocked.CaptureText.mockResolvedValue(ok({
      node: { id: 'target', name: '2026-12-20.md', path: tab.path, kind: 'note', readOnly: false },
      revision: 'r2', created: false,
    }))
    const textarea = wrapper.find('textarea')
    await textarea.setValue('добавка')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(store.tabs).toHaveLength(1)
    expect(store.tabs[0].base.revision).toBe('r2')
    expect(store.tabs[0].base.text).toBe('база\n\nдобавка')
    expect(store.activeKey).toBe('')
    expect(wrapper.emitted('close')).toBeTruthy()
    wrapper.unmount()

    const second = await mountDialog({ defaultDestination: 'today' })
    second.store.tabs.splice(0)
    const dirtyTab = tabFor(second.store, { dirty: true })
    mocked.PrepareCapture.mockResolvedValue(ok({
      destination: 'today', path: dirtyTab.path, exists: true, fileId: 'target', revision: 'r1',
    }))
    mocked.CaptureText.mockClear()
    await second.wrapper.find('textarea').setValue('второй')
    await second.wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.CaptureText).not.toHaveBeenCalled()
    expect(second.wrapper.find('[role="alert"]').text()).toContain('несохранённые правки')
    expect((second.wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('второй')
    dirtyTab.dirty = false
    dirtyTab.pendingCell = { table: {} as never, row: 0, column: 0, value: 'x', composing: false }
    await second.wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.CaptureText).not.toHaveBeenCalled()
    expect(second.wrapper.find('[role="alert"]').text()).toContain('ячейки')
    dirtyTab.pendingCell = undefined
    dirtyTab.saving = true
    await second.wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(second.wrapper.find('[role="alert"]').text()).toContain('завершения сохранения')
    dirtyTab.saving = false
    mocked.CaptureText.mockResolvedValue(ok({
      node: { id: 'target', name: '2026-12-20.md', path: dirtyTab.path, kind: 'note', readOnly: false },
      revision: 'r3', created: false,
    }))
    await second.wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.CaptureText).toHaveBeenCalledTimes(1)
    expect(second.wrapper.emitted('close')).toBeTruthy()
    second.wrapper.unmount()
  })

  it('сверяет сохранённый и неопределённый результат после потери ответа', async () => {
    const { wrapper, store } = await mountDialog({ defaultDestination: 'today' })
    const tab = tabFor(store)
    mocked.PrepareCapture.mockResolvedValue(ok({
      destination: 'today', path: tab.path, exists: true, fileId: 'target', revision: 'r1',
    }))
    mocked.CaptureText.mockRejectedValueOnce(new BridgeError('BRIDGE_UNAVAILABLE', 'Связь с приложением прервалась.', true))
    mocked.GetOperation.mockResolvedValueOnce(ok({
      status: 'saved',
      receipt: { fileId: 'target', revision: 'r2', editSeq: 0, indexState: 'pendingRescan', path: tab.path, created: false },
    }))
    await wrapper.find('textarea').setValue('потерянный ответ')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.GetOperation).toHaveBeenCalledTimes(1)
    expect(mocked.CaptureText).toHaveBeenCalledTimes(1)
    expect(wrapper.emitted('close')).toBeTruthy()
    expect(store.tabs[0].base.revision).toBe('r2')
    expect(store.tabs[0].base.text).toBe('база\n\nпотерянный ответ')
    wrapper.unmount()

    const uncertain = await mountDialog({ defaultDestination: 'today' })
    uncertain.store.tabs.splice(0)
    const tab2 = tabFor(uncertain.store)
    mocked.PrepareCapture.mockResolvedValue(ok({
      destination: 'today', path: tab2.path, exists: true, fileId: 'target', revision: 'r1',
    }))
    mocked.CaptureText.mockRejectedValueOnce(new BridgeError('BRIDGE_UNAVAILABLE', 'Связь с приложением прервалась.', true))
    mocked.GetOperation.mockResolvedValueOnce(ok({
      status: 'uncertain',
      receipt: { fileId: 'target', revision: 'r2', editSeq: 0, indexState: '', path: tab2.path, created: false },
    }))
    await uncertain.wrapper.find('textarea').setValue('неизвестный исход')
    await uncertain.wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(uncertain.wrapper.find('[role="alert"]').text()).toContain('не определён')
    expect(uncertain.wrapper.find('[role="alert"]').text()).toContain(tab2.path)
    expect((uncertain.wrapper.find('textarea').element as HTMLTextAreaElement).value).toBe('неизвестный исход')
    expect((uncertain.wrapper.find('textarea').element as HTMLTextAreaElement).readOnly).toBe(true)
    expect(mocked.CaptureText).toHaveBeenCalledTimes(2)
    mocked.GetOperation.mockResolvedValueOnce(ok({
      status: 'saved',
      receipt: { fileId: 'target', revision: 'r2', editSeq: 0, indexState: '', path: tab2.path, created: false },
    }))
    await uncertain.wrapper.findAll('button').find(button => button.text() === 'Сверить результат')!.trigger('click')
    await flushPromises()
    expect(mocked.GetOperation).toHaveBeenCalledTimes(3)
    expect(mocked.CaptureText).toHaveBeenCalledTimes(2)
    expect(uncertain.wrapper.emitted('close')).toBeTruthy()
    uncertain.wrapper.unmount()
  })

  it('предлагает нормализацию смешанных переносов и отменяет с возвратом фокуса', async () => {
    const { wrapper, trigger } = await mountDialog({ defaultDestination: 'today' })
    mocked.CaptureText.mockRejectedValueOnce(new BridgeError('NORMALIZATION_REQUIRED', 'Выберите окончания строк LF или CRLF.', false))
    await wrapper.find('textarea').setValue('смешанный файл')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('Сохранить с LF')
    expect(wrapper.text()).toContain('Сохранить с CRLF')
    expect((wrapper.find('button[type="submit"]').element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.findAll('button').find(button => button.text() === 'Сохранить с CRLF')!.trigger('click')
    await flushPromises()
    expect(mocked.CaptureText).toHaveBeenCalledTimes(2)
    expect(mocked.CaptureText.mock.calls[1][0]).toMatchObject({ normalizeEol: 'CRLF', text: 'смешанный файл' })
    expect(wrapper.emitted('close')).toBeTruthy()
    wrapper.unmount()
    expect(document.activeElement).toBe(trigger)

    const cancelled = await mountDialog({ defaultDestination: 'inbox' })
    await cancelled.wrapper.find('textarea').setValue('черновик')
    await cancelled.wrapper.find('textarea').trigger('keydown', { key: 'Escape' })
    await flushPromises()
    expect(cancelled.wrapper.emitted('close')).toBeTruthy()
    expect(mocked.CaptureText).toHaveBeenCalledTimes(2)
    cancelled.wrapper.unmount()
    expect(document.activeElement).toBe(cancelled.trigger)
  })

  it('требует явного выбора назначения при ошибке чтения настроек', async () => {
    mocked.PrepareCapture.mockClear()
    const { wrapper } = await mountDialog({ defaultDestination: '', settingsProblem: 'Настройки профиля повреждены.' })
    expect(wrapper.find('[role="alert"]').text()).toContain('Настройки профиля повреждены.')
    const select = wrapper.find('select[aria-label="Назначение"]')
    expect((select.element as HTMLSelectElement).value).toBe('')
    await wrapper.find('textarea').setValue('текст')
    expect((wrapper.find('button[type="submit"]').element as HTMLButtonElement).disabled).toBe(true)
    wrapper.unmount()
  })
})
