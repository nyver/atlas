// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { bindings } from '../src/bridge'
import TemplateDialog from '../src/features/templates/TemplateDialog.vue'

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

const templates = [
  { id: 'builtin:adr', name: 'ADR.md', title: 'ADR', source: 'builtin', revision: 'builtin-r' },
  { id: 'file-1', name: 'ADR.md', title: 'ADR', source: 'file', path: 'Templates/ADR.md', revision: 'r1' },
]

const prepared = (owner = 'Анна') => ({
  template: templates[1],
  inspection: {
    variables: ['date', 'name', 'folder', 'selection', 'yaml.owner'],
    yamlKeys: ['owner'], usesSelection: true, usesDate: true, usesName: true, usesFolder: true,
  },
  fields: [{ key: 'owner', value: owner, available: true }],
})

function noteResult(path = 'Проекты/API/Очередь.md') {
  return {
    node: { id: 'new-note', name: 'Очередь.md', path, kind: 'note', readOnly: false },
    revision: 'new-revision', created: true,
  }
}

async function setup(
  props: Partial<{ sessionId: string; sourceText: string; selection: string; parentPath: string }> = {},
  prepareImpl?: () => Promise<{ value: unknown }>,
) {
  mocked.ListTemplates.mockResolvedValue({ value: templates })
  if (prepareImpl) mocked.PrepareTemplate.mockImplementation(prepareImpl)
  else mocked.PrepareTemplate.mockResolvedValue({ value: prepared() })
  const wrapper = mount(TemplateDialog, {
    props: {
      sessionId: 's1', sourceText: '---\nowner: Анна\n---\n# Источник\n', selection: 'см. {{name}}',
      parentPath: 'Проекты/API', ...props,
    },
    attachTo: document.body,
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

describe('TemplateDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
    for (const name of ['ListTemplates', 'PrepareTemplate', 'CreateFromTemplate', 'CopyTemplate', 'SaveFile', 'CreateNote']) {
      mocked[name].mockReset()
    }
  })

  it('показывает образцы, снимок выделения и поля активного буфера', async () => {
    const wrapper = await setup()
    const options = wrapper.findAll('select[aria-label="Шаблон"] option')
    expect(options.map(option => option.text())).toEqual(['ADR — встроенный', 'ADR — Templates/ADR.md'])
    expect((wrapper.find('select[aria-label="Шаблон"]').element as HTMLSelectElement).value).toBe('builtin:adr')
    expect(mocked.PrepareTemplate).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', templateId: 'builtin:adr', sourceText: '---\nowner: Анна\n---\n# Источник\n',
    }))
    await wrapper.find('select[aria-label="Шаблон"]').setValue('file-1')
    await flushPromises()
    expect(mocked.PrepareTemplate).toHaveBeenLastCalledWith(expect.objectContaining({ templateId: 'file-1' }))
    expect(wrapper.text()).toContain('Источник: Файл: Templates/ADR.md')
    expect((wrapper.find('textarea[aria-label="Выделение из активной заметки"]').element as HTMLTextAreaElement).value)
      .toBe('см. {{name}}')
    expect((wrapper.find('input[aria-label="Свойство owner"]').element as HTMLInputElement).value).toBe('Анна')
    expect(wrapper.text()).toContain('Значение взято из активного буфера.')
    wrapper.unmount()
  })

  it('отправляет ручные замены и закрывается после создания', async () => {
    mocked.CreateFromTemplate.mockResolvedValue({ value: noteResult() })
    const wrapper = await setup()
    await wrapper.find('select[aria-label="Шаблон"]').setValue('file-1')
    await flushPromises()
    await wrapper.find('input[aria-label="Имя"]').setValue('Очередь')
    await wrapper.find('input[aria-label="Папка"]').setValue('Проекты/API')
    await wrapper.find('input[aria-label="Свойство owner"]').setValue('Лев')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.CreateFromTemplate).toHaveBeenCalledTimes(1)
    expect(mocked.CreateFromTemplate).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', templateId: 'file-1', expectedRevision: 'r1', parentPath: 'Проекты/API',
      name: 'Очередь', selection: 'см. {{name}}', yamlValues: { owner: 'Лев' },
    }))
    expect(wrapper.emitted('created')?.[0]?.[0]).toMatchObject({ node: { path: 'Проекты/API/Очередь.md' } })
    expect(wrapper.emitted('close')).toBeTruthy()
    expect(mocked.SaveFile).not.toHaveBeenCalled()
    expect(mocked.CreateNote).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('показывает ошибку шаблона с местом и не даёт создать файл', async () => {
    const wrapper = await setup({}, () => Promise.reject(new Error('Ошибка шаблона: строка 2, столбец 1: неизвестная переменная {{nmae}}.')))
    const alert = wrapper.find('[role="alert"]')
    expect(alert.text()).toContain('строка 2')
    expect((wrapper.find('button[type="submit"]').element as HTMLButtonElement).disabled).toBe(true)
    await wrapper.find('form').trigger('submit')
    expect(mocked.CreateFromTemplate).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('сохраняет ввод после отказа и позволяет повторить', async () => {
    mocked.CreateFromTemplate.mockRejectedValueOnce(new Error('Это имя уже занято.'))
    const wrapper = await setup()
    await wrapper.find('input[aria-label="Имя"]').setValue('Занятая')
    await wrapper.find('input[aria-label="Свойство owner"]').setValue('Лев')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toContain('Это имя уже занято.')
    expect(wrapper.emitted('close')).toBeFalsy()
    expect((wrapper.find('input[aria-label="Имя"]').element as HTMLInputElement).value).toBe('Занятая')
    expect((wrapper.find('input[aria-label="Свойство owner"]').element as HTMLInputElement).value).toBe('Лев')
    expect((wrapper.find('textarea[aria-label="Выделение из активной заметки"]').element as HTMLTextAreaElement).value)
      .toBe('см. {{name}}')
    mocked.CreateFromTemplate.mockResolvedValueOnce({ value: noteResult() })
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.CreateFromTemplate).toHaveBeenCalledTimes(2)
    expect(mocked.CreateFromTemplate.mock.calls[1][0]).toMatchObject({
      name: 'Занятая', yamlValues: { owner: 'Лев' },
    })
    expect(wrapper.emitted('created')).toBeTruthy()
    wrapper.unmount()
  })

  it('отменяет без записи, возвращает фокус и заново читает снимок при открытии', async () => {
    const trigger = document.createElement('button')
    trigger.textContent = 'Вызов'
    document.body.appendChild(trigger)
    trigger.focus()
    const first = await setup()
    const dialog = first.find('dialog')
    await dialog.trigger('cancel')
    expect(first.emitted('close')).toBeTruthy()
    expect(mocked.CreateFromTemplate).not.toHaveBeenCalled()
    first.unmount()
    expect(document.activeElement).toBe(trigger)

    mocked.PrepareTemplate.mockResolvedValue({ value: prepared('Борис') })
    const second = mount(TemplateDialog, {
      props: {
        sessionId: 's1', sourceText: '---\nowner: Борис\n---\n', selection: 'новое выделение', parentPath: '',
      },
      attachTo: document.body,
    })
    await flushPromises()
    await nextTick()
    expect(mocked.PrepareTemplate).toHaveBeenLastCalledWith(expect.objectContaining({
      sourceText: '---\nowner: Борис\n---\n',
    }))
    expect((second.find('input[aria-label="Свойство owner"]').element as HTMLInputElement).value).toBe('Борис')
    expect((second.find('textarea[aria-label="Выделение из активной заметки"]').element as HTMLTextAreaElement).value)
      .toBe('новое выделение')
    second.unmount()
  })

  it('сохраняет копию шаблона и обновляет список', async () => {
    mocked.CopyTemplate.mockResolvedValue({ value: noteResult('Templates/ADR (2).md') })
    const wrapper = await setup()
    mocked.ListTemplates.mockResolvedValue({
      value: [...templates, { id: 'file-2', name: 'ADR (2).md', title: 'ADR (2)', source: 'file', path: 'Templates/ADR (2).md', revision: 'r2' }],
    })
    await wrapper.findAll('button').find(button => button.text() === 'Сохранить копию')!.trigger('click')
    await flushPromises()
    expect(mocked.CopyTemplate).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 's1', templateId: 'builtin:adr' }))
    expect(wrapper.text()).toContain('Копия шаблона сохранена: Templates/ADR (2).md')
    expect(wrapper.emitted('copied')).toBeTruthy()
    expect(wrapper.findAll('select option').map(option => option.text())).toContain('ADR (2) — Templates/ADR (2).md')
    expect(mocked.CreateFromTemplate).not.toHaveBeenCalled()
    wrapper.unmount()
  })
})
