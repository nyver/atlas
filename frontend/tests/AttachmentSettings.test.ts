// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { bindings } from '../src/bridge'
import AttachmentSettings from '../src/features/settings/AttachmentSettings.vue'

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
const defaultSettings = { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] }
let stored = { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] }

function view(settings = stored) {
  return {
    settings,
    defaults: defaultSettings,
    example: settings.folder + '/Заметка-2026-01-02-0123456789ab.png',
  }
}

async function setup(sessionId = 's1') {
  const wrapper = mount(AttachmentSettings, { attachTo: document.body, props: { sessionId } })
  await flushPromises()
  await nextTick()
  return wrapper
}

describe('AttachmentSettings', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    stored = { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] }
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
    mocked.AttachmentSettings.mockImplementation(async () => ({ value: view() }))
    mocked.SetAttachmentSettings.mockImplementation(async (request: { folder: string; template: string }) => {
      stored = { folder: request.folder, template: request.template, folders: [...new Set([...stored.folders, request.folder])] }
      return { value: view() }
    })
    mocked.ResetAttachmentSettings.mockImplementation(async () => {
      stored = { folder: '98 Вложения', template: '{date}-{id}', folders: stored.folders }
      return { value: view() }
    })
    mocked.PreviewAttachmentSettings.mockImplementation(async (request: { folder: string; template: string }) => ({
      value: { example: request.folder + '/' + request.template + '.png' },
    }))
  })

  it('показывает пример, сохраняет значения и восстанавливает их при повторном открытии', async () => {
    const previous = document.createElement('button')
    document.body.appendChild(previous)
    previous.focus()
    const first = await setup()
    expect((first.find('[aria-label="Папка вложений"]').element as HTMLInputElement).value).toBe('98 Вложения')
    await first.find('[aria-label="Папка вложений"]').setValue('Материалы/Фото')
    await first.find('[aria-label="Шаблон имени"]').setValue('{note}-{name}-{date}-{id}')
    await first.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.SetAttachmentSettings).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', folder: 'Материалы/Фото', template: '{note}-{name}-{date}-{id}',
    }))
    expect(first.text()).toContain('Настройки вложений сохранены.')
    first.unmount()
    expect(document.activeElement).toBe(previous)

    const second = await setup()
    expect((second.find('[aria-label="Папка вложений"]').element as HTMLInputElement).value).toBe('Материалы/Фото')
    expect((second.find('[aria-label="Шаблон имени"]').element as HTMLInputElement).value).toBe('{note}-{name}-{date}-{id}')
    second.unmount()
  })

  it('сохраняет введённые значения при ошибке и сбрасывает настройки кнопкой', async () => {
    const wrapper = await setup()
    mocked.SetAttachmentSettings.mockRejectedValueOnce(new Error('Недопустимый шаблон.'))
    await wrapper.find('[aria-label="Папка вложений"]').setValue('../побег')
    await wrapper.find('[aria-label="Шаблон имени"]').setValue('{unknown}')
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toBe('Недопустимый шаблон.')
    expect((wrapper.find('[aria-label="Папка вложений"]').element as HTMLInputElement).value).toBe('../побег')
    expect((wrapper.find('[aria-label="Шаблон имени"]').element as HTMLInputElement).value).toBe('{unknown}')
    expect(wrapper.emitted('saved')).toBeUndefined()

    const reset = wrapper.findAll('button').find(button => button.text() === 'Сбросить')
    await reset!.trigger('click')
    await flushPromises()
    expect(mocked.ResetAttachmentSettings).toHaveBeenCalledWith({ sessionId: 's1' })
    expect((wrapper.find('[aria-label="Папка вложений"]').element as HTMLInputElement).value).toBe('98 Вложения')
    expect((wrapper.find('[aria-label="Шаблон имени"]').element as HTMLInputElement).value).toBe('{date}-{id}')
    wrapper.unmount()
  })

  it('закрывается с клавиатуры, возвращает фокус и игнорирует ответ старой базы', async () => {
    let resolveOld: ((value: unknown) => void) | undefined
    mocked.AttachmentSettings.mockImplementationOnce(() => new Promise(resolve => { resolveOld = resolve }))
    const previous = document.createElement('button')
    document.body.appendChild(previous)
    previous.focus()
    const first = await setup('s1')
    expect(mocked.AttachmentSettings).toHaveBeenCalledWith({ sessionId: 's1' })
    await first.find('dialog').trigger('cancel')
    expect(first.emitted('close')).toHaveLength(1)
    first.unmount()
    expect(document.activeElement).toBe(previous)
    resolveOld?.({ value: view({ folder: 'old', template: '{id}', folders: ['old'] }) })
    await flushPromises()

    mocked.AttachmentSettings.mockImplementationOnce(async () => ({
      value: view({ folder: 'Новая', template: '{note}', folders: ['Новая'] }),
    }))
    const second = await setup('s2')
    expect(mocked.AttachmentSettings).toHaveBeenLastCalledWith({ sessionId: 's2' })
    expect((second.find('[aria-label="Папка вложений"]').element as HTMLInputElement).value).toBe('Новая')
    second.unmount()
  })
})
