// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import RefactorCommands from '../src/features/refactor/RefactorCommands.vue'
import { useWorkspace } from '../src/features/workspace/store'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {},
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

const emptyPlan = {
  planId: 'plan-1', operation: 'replace', files: [], fileCount: 0, readyCount: 0, unavailableCount: 0, editCount: 0,
}

function deferred<T>() {
  let resolve!: (value: T) => void
  let reject!: (reason?: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

async function setup(props: Record<string, unknown> = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  useWorkspace().active = { sessionId: 's1', rootId: 'root' } as never
  mocked.RefactorPreview.mockResolvedValue({ value: emptyPlan })
  mocked.ListBrokenLinks.mockResolvedValue({ value: [] })
  const wrapper = mount(RefactorCommands, { global: { plugins: [pinia] }, attachTo: document.body, props })
  await flushPromises()
  await nextTick()
  return wrapper
}

describe('RefactorCommands forms', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
  })

  it('глобальная замена показывает загрузку и передаёт выражение в план', async () => {
    const wrapper = await setup()
    const pending = deferred<{ value: unknown }>()
    mocked.RefactorPreview.mockReturnValueOnce(pending.promise)
    await wrapper.find('input[aria-label="Регулярное выражение"]').setValue('(\\w+)-')
    await wrapper.find('input[aria-label="Замена"]').setValue('$1:')
    await wrapper.find('form').trigger('submit')
    expect(wrapper.text()).toContain('Построение плана…')
    pending.resolve({ value: emptyPlan })
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', operation: 'replace', pattern: '(\\w+)-', replacement: '$1:',
    }))
    expect(wrapper.emitted('previewed')?.[0]?.[0]).toMatchObject({ title: 'Глобальная замена текста', confirmLabel: 'Заменить' })
    wrapper.unmount()
  })

  it('переименование тега и заголовка отправляют свои поля', async () => {
    const wrapper = await setup()
    await wrapper.find('select').setValue('rename_tag')
    await wrapper.find('input[aria-label="Старый тег"]').setValue('old')
    await wrapper.find('input[aria-label="Новый тег"]').setValue('new')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      sessionId: 's1', operation: 'rename_tag', oldTag: 'old', newTag: 'new',
    }))
    await wrapper.find('select').setValue('rename_heading')
    await wrapper.find('input[aria-label="Файл"]').setValue('Цель.md')
    await wrapper.find('input[aria-label="Старый заголовок"]').setValue('Старый')
    await wrapper.find('input[aria-label="Новый заголовок"]').setValue('Новый')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      sessionId: 's1', operation: 'rename_heading', path: 'Цель.md', oldHeading: 'Старый', newHeading: 'Новый',
    }))
    wrapper.unmount()
  })

  it('массовые YAML-свойства поддерживают установку и удаление', async () => {
    const wrapper = await setup()
    await wrapper.find('select').setValue('set_property')
    await wrapper.find('textarea[aria-label="Файлы"]').setValue('A.md\nB.md\n')
    await wrapper.find('input[aria-label="Свойство"]').setValue('status')
    await wrapper.find('input[aria-label="Значение"]').setValue('Принято')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      operation: 'set_property', paths: ['A.md', 'B.md'], property: 'status', value: 'Принято', remove: false,
    }))
    await wrapper.find('select').setValue('remove_property')
    await wrapper.find('input[aria-label="Свойство"]').setValue('owner')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      operation: 'remove_property', property: 'owner', remove: true, value: '',
    }))
    wrapper.unmount()
  })

  it('поиск битых ссылок показывает загрузку, пустоту, ошибку и исправляет выбранные', async () => {
    const wrapper = await setup()
    const pending = deferred<{ value: unknown }>()
    mocked.ListBrokenLinks.mockReturnValueOnce(pending.promise)
    await wrapper.find('select').setValue('fix_links')
    await nextTick()
    expect(wrapper.text()).toContain('Поиск битых ссылок…')
    pending.resolve({ value: [] })
    await flushPromises()
    expect(wrapper.text()).toContain('Битых ссылок нет.')

    await wrapper.find('select').setValue('rename_tag')
    mocked.ListBrokenLinks.mockRejectedValueOnce(new Error('индекс недоступен'))
    await wrapper.find('select').setValue('fix_links')
    await flushPromises()
    expect(wrapper.text()).toContain('индекс недоступен')

    mocked.ListBrokenLinks.mockResolvedValueOnce({
      value: [
        { sourcePath: 'A.md', revision: 'r1', line: 1, raw: 'Нет.md', relation: 'markdown', wiki: false, state: 'missing' },
        { sourcePath: 'B.md', revision: 'r2', line: 2, raw: 'Нет', relation: 'wiki', wiki: true, state: 'missing' },
      ],
    })
    await wrapper.findAll('button').find(button => button.text() === 'Повторить')!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('A.md:1')
    const checks = wrapper.findAll('.broken-item input[type="checkbox"]')
    expect(checks).toHaveLength(2)
    await checks[0]!.setValue(true)
    await wrapper.find('input[aria-label="Новая цель"]').setValue('Цель.md')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      operation: 'fix_links',
      fixes: [expect.objectContaining({ sourcePath: 'A.md', line: 1, raw: 'Нет.md', newTarget: 'Цель.md' })],
    }))
    wrapper.unmount()
  })

  it('открывает операцию replace по запросу палитры', async () => {
    const wrapper = await setup({ initialOperation: 'replace' })
    expect((wrapper.find('select').element as HTMLSelectElement).value).toBe('replace')
    await wrapper.find('input[aria-label="Регулярное выражение"]').setValue('(\\w+)-(\\d+)')
    await wrapper.find('input[aria-label="Замена"]').setValue('$2:$1')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenCalledWith(expect.objectContaining({
      operation: 'replace', pattern: '(\\w+)-(\\d+)', replacement: '$2:$1',
    }))
    wrapper.unmount()
  })

  it('не строит план при конфликте отдельного окна', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const workspace = useWorkspace()
    workspace.active = {
      sessionId: 's1', rootId: 'root', fts5: true,
      layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 },
    } as never
    mocked.ReadFile.mockResolvedValueOnce({
      value: {
        fileId: 'f1', path: 'Заметка.md', revision: 'sha256:' + 'a'.repeat(64), text: 'текст',
        bom: false, eol: 'LF', finalNewline: true, readOnly: false, readOnlyReason: '',
      },
    })
    const tab = await workspace.openFile('f1')
    if (!tab) throw new Error('tab not opened')
    Object.assign(workspace.editorWindows, {
      w1: { windowId: 'w1', documentId: 'd1', fileId: 'f1', path: 'Заметка.md', editSeq: 0 },
    })
    let resolveState: (() => void) | undefined
    mocked.RequestEditorWindowInput.mockImplementationOnce(async (request: { actionId: string }) => {
      resolveState = () => {
        void workspace.receiveEditorWindowEvent({
          topic: 'editorwindow.inputstate', sessionId: 's1', windowId: 'w1', documentId: 'd1',
          actionId: request.actionId,
          inputState: {
            windowId: 'w1', documentId: 'd1', actionId: request.actionId, revision: tab.base.revision,
            editSeq: 0, dirty: true, conflict: true,
          } as never,
        })
      }
      return { value: {} }
    })
    mocked.ListBrokenLinks.mockResolvedValue({ value: [] })
    const wrapper = mount(RefactorCommands, { global: { plugins: [pinia] }, attachTo: document.body })
    await flushPromises()
    await wrapper.find('input[aria-label="Регулярное выражение"]').setValue('текст')
    await wrapper.find('form').trigger('submit')
    resolveState?.()
    await flushPromises()
    expect(wrapper.text()).toContain('неразрешённый конфликт')
    expect(mocked.RefactorPreview).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('показывает ошибку построения плана и не закрывает форму', async () => {
    const wrapper = await setup()
    mocked.RefactorPreview.mockRejectedValueOnce(new Error('Проверьте выражение'))
    await wrapper.find('input[aria-label="Регулярное выражение"]').setValue('[')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toContain('Проверьте выражение')
    expect(wrapper.emitted('previewed')).toBeFalsy()
    wrapper.unmount()
  })

  it('извлекает один диапазон и отправляет UTF-16 границы и папку назначения', async () => {
    const pinia = createPinia()
    setActivePinia(pinia)
    const workspace = useWorkspace()
    workspace.active = {
      sessionId: 's1', rootId: 'root', fts5: true,
      layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 },
    } as never
    mocked.ReadFile.mockResolvedValueOnce({
      value: {
        fileId: 'f1', path: 'Заметка.md', revision: 'sha256:' + 'a'.repeat(64), text: 'Текст заметки',
        bom: false, eol: 'LF', finalNewline: true, readOnly: false, readOnlyReason: '',
      },
    })
    const tab = await workspace.openFile('f1')
    if (!tab) throw new Error('tab not opened')
    tab.selectionAnchor = 6
    tab.cursor = 13
    mocked.RefactorPreview.mockResolvedValueOnce({ value: emptyPlan })
    const wrapper = mount(RefactorCommands, { global: { plugins: [pinia] }, attachTo: document.body, props: { initialOperation: 'extract' } })
    await flushPromises()
    await nextTick()
    expect(wrapper.text()).toContain('Выделено символов: 7')
    await wrapper.find('input[aria-label="Имя новой заметки"]').setValue('Выдержка')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      sessionId: 's1', operation: 'extract', nodeId: 'f1', start: 6, end: 13, targetDirId: 'root', name: 'Выдержка',
    }))
    wrapper.unmount()
  })

  it('объединяет заметки в указанном порядке и сохраняет поля при ошибке', async () => {
    const wrapper = await setup({ initialOperation: 'merge' })
    await wrapper.find('textarea[aria-label="Заметки для объединения"]').setValue('B.md\nA.md\nC.md')
    await wrapper.find('input[aria-label="Имя новой заметки"]').setValue('Сборник')
    mocked.RefactorPreview.mockRejectedValueOnce(new Error('Цель ссылки неоднозначна'))
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.text()).toContain('Цель ссылки неоднозначна')
    expect((wrapper.find('textarea[aria-label="Заметки для объединения"]').element as HTMLTextAreaElement).value)
      .toBe('B.md\nA.md\nC.md')
    expect((wrapper.find('input[aria-label="Имя новой заметки"]').element as HTMLInputElement).value).toBe('Сборник')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorPreview).toHaveBeenLastCalledWith(expect.objectContaining({
      sessionId: 's1', operation: 'merge', targetDirId: 'root', name: 'Сборник',
      sources: [{ path: 'B.md' }, { path: 'A.md' }, { path: 'C.md' }],
    }))
    wrapper.unmount()
  })
})
