// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { bindings } from '../src/bridge'
import AutoSaveSettings from '../src/features/settings/AutoSaveSettings.vue'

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
let stored = { enabled: false, delaySeconds: 5 }

async function setup() {
  const wrapper = mount(AutoSaveSettings, { attachTo: document.body, props: { sessionId: 's1' } })
  await flushPromises()
  await nextTick()
  return wrapper
}

describe('AutoSaveSettings', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    stored = { enabled: false, delaySeconds: 5 }
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
    mocked.AutoSaveSettings.mockImplementation(async () => ({ value: { ...stored } }))
    mocked.SetAutoSaveSettings.mockImplementation(async (request: { enabled: boolean; delaySeconds: number }) => {
      stored = { enabled: request.enabled, delaySeconds: request.delaySeconds }
      return { value: { ...stored } }
    })
  })

  it('включает автосохранение, сохраняет задержку и восстанавливает её при повторном открытии', async () => {
    const first = await setup()
    const toggle = first.find('input[type="checkbox"]')
    const delay = first.find('input[type="number"]')
    expect((toggle.element as HTMLInputElement).checked).toBe(false)
    expect((delay.element as HTMLInputElement).value).toBe('5')
    await toggle.setValue(true)
    await delay.setValue(12)
    await first.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.SetAutoSaveSettings).toHaveBeenCalledWith(expect.objectContaining({ sessionId: 's1', enabled: true, delaySeconds: 12 }))
    expect(first.text()).toContain('Настройки автосохранения сохранены.')
    expect(first.emitted('saved')?.[0]).toEqual([{ enabled: true, delaySeconds: 12 }])
    first.unmount()

    const second = await setup()
    expect((second.find('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(true)
    expect((second.find('input[type="number"]').element as HTMLInputElement).value).toBe('12')
    second.unmount()
  })

  it('сохраняет введённые значения при отказе моста', async () => {
    const wrapper = await setup()
    mocked.SetAutoSaveSettings.mockRejectedValueOnce(new Error('Задержка вне диапазона.'))
    await wrapper.find('input[type="checkbox"]').setValue(true)
    await wrapper.find('input[type="number"]').setValue(45)
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(wrapper.find('[role="alert"]').text()).toBe('Задержка вне диапазона.')
    expect((wrapper.find('input[type="checkbox"]').element as HTMLInputElement).checked).toBe(true)
    expect((wrapper.find('input[type="number"]').element as HTMLInputElement).value).toBe('45')
    expect(wrapper.emitted('saved')).toBeUndefined()
    wrapper.unmount()
  })
})
