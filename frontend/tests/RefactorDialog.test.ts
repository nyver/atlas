// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings } from '../src/bridge'
import RefactorDialog from '../src/features/refactor/RefactorDialog.vue'
import { useRefactor } from '../src/features/refactor/store'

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

const plan = () => ({
  planId: 'plan-1', operation: 'replace', fileCount: 3, readyCount: 2, unavailableCount: 1, editCount: 4,
  files: [
    { path: 'A.md', revision: 'r1', state: 'ready', editCount: 2 },
    { path: 'B.md', revision: 'r2', state: 'ready', editCount: 2 },
    { path: 'C.md', revision: 'r3', state: 'unavailable', reason: 'conflict', editCount: 0 },
  ],
})
const unified = (text: string) => [
  'diff --git a/A.md b/A.md', '--- a/A.md', '+++ b/A.md', '@@ -1,1 +1,1 @@', '-old', `+${text}`,
].join('\n')

async function setup(options: { delegate?: boolean; planId?: string } = {}) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useRefactor()
  const trigger = document.createElement('button')
  trigger.textContent = 'trigger'
  document.body.appendChild(trigger)
  trigger.focus()
  store.plan = plan() as never
  store.planId = options.planId ?? 'plan-1'
  store.status = 'ready'
  mocked.RefactorDiff.mockResolvedValue({ value: { path: 'A.md', diff: unified('new'), offset: 0, limit: 2000, totalLines: 6, nextOffset: 6, more: false } })
  mocked.RefactorApply.mockResolvedValue({ value: { planId: 'plan-1', operation: 'replace', state: 'applied', applied: ['A.md', 'B.md'], skipped: [], rolledBack: [] } })
  mocked.RefactorResume.mockResolvedValue({ value: { planId: 'plan-1', operation: 'replace', state: 'applied', applied: ['A.md', 'B.md'], skipped: [], rolledBack: [] } })
  mocked.RefactorRollback.mockResolvedValue({ value: { planId: 'plan-1', operation: 'replace', state: 'rolled_back', applied: [], skipped: [], rolledBack: ['A.md'] } })
  const wrapper = mount(RefactorDialog, {
    global: { plugins: [pinia] }, attachTo: document.body,
    props: { open: true, sessionId: 's1', title: 'Замена', confirmLabel: 'Заменить', delegate: options.delegate },
  })
  await flushPromises()
  await nextTick()
  return { wrapper, store, trigger }
}

describe('RefactorDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
  })

  it('показывает файлы, причины недоступности и diff, загружая следующую страницу', async () => {
    const { wrapper } = await setup()
    expect(wrapper.find('.refactor-summary').text()).toContain('Файлов: 3')
    expect(wrapper.find('.refactor-summary').text()).toContain('Правок: 4')
    expect(wrapper.text()).toContain('C.md')
    expect(wrapper.text()).toContain('файл изменился')
    expect(wrapper.text()).toContain('+new')
    expect(mocked.RefactorDiff).toHaveBeenCalledWith(expect.objectContaining({ planId: 'plan-1', path: 'A.md', offset: 0 }))
    mocked.RefactorDiff.mockResolvedValueOnce({ value: { path: 'B.md', diff: unified('b'), offset: 0, limit: 2000, totalLines: 6, nextOffset: 6, more: true } })
    await wrapper.findAll('button[role="option"]')[1]!.trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('+b')
    const more = wrapper.find('.refactor-more')
    expect(more.exists()).toBe(true)
    mocked.RefactorDiff.mockResolvedValueOnce({ value: { path: 'B.md', diff: '+extra', offset: 6, limit: 2000, totalLines: 7, nextOffset: 7, more: false } })
    await more.trigger('click')
    await flushPromises()
    expect(mocked.RefactorDiff).toHaveBeenLastCalledWith(expect.objectContaining({ path: 'B.md', offset: 6 }))
    expect(wrapper.text()).toContain('+b')
    expect(wrapper.text()).toContain('+extra')
    wrapper.unmount()
  })

  it('навигируется с клавиатуры и возвращает фокус при закрытии', async () => {
    const { wrapper, trigger } = await setup()
    const options = wrapper.findAll('button[role="option"]')
    expect(document.activeElement).toBe(options[0]!.element)
    await options[0]!.trigger('keydown', { key: 'ArrowDown' })
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.findAll('button[role="option"]')[1]!.element)
    expect(wrapper.find('h3').text()).toBe('B.md')
    await wrapper.find('button[role="option"]').trigger('keydown', { key: 'End' })
    await flushPromises()
    expect(document.activeElement).toBe(wrapper.findAll('button[role="option"]')[2]!.element)
    await wrapper.find('.dialog-actions button').trigger('click')
    expect(wrapper.emitted('close')).toBeTruthy()
    wrapper.unmount()
    expect(document.activeElement).toBe(trigger)
  })

  it('отменяет план при размонтировании', async () => {
    const { wrapper, store } = await setup()
    wrapper.unmount()
    await flushPromises()
    expect(mocked.RefactorCancel).toHaveBeenCalledWith({ sessionId: 's1', planId: 'plan-1' })
    expect(store.planId).toBe('')
    expect(store.plan).toBeUndefined()
  })

  it('требует явно исключить конфликтный файл и применяет план', async () => {
    const { wrapper } = await setup()
    const confirm = wrapper.find('button[type="submit"]')
    expect(confirm.attributes('disabled')).toBeDefined()
    await wrapper.find('input[type="checkbox"][aria-label="Исключить C.md"]').setValue(true)
    expect(confirm.attributes('disabled')).toBeUndefined()
    await wrapper.find('form').trigger('submit')
    await flushPromises()
    expect(mocked.RefactorApply).toHaveBeenCalledWith({ sessionId: 's1', planId: 'plan-1', exclude: ['C.md'] })
    expect(wrapper.text()).toContain('Операция применена.')
    expect(wrapper.text()).toContain('Применено файлов: 2')
    wrapper.unmount()
  })

  it('в режиме делегирования подтверждает без применения и показывает частичный конфликт', async () => {
    const { wrapper } = await setup({ delegate: true })
    await wrapper.find('input[type="checkbox"][aria-label="Исключить C.md"]').setValue(true)
    await wrapper.find('form').trigger('submit')
    expect(wrapper.emitted('confirm')?.[0]).toEqual([['C.md']])
    expect(mocked.RefactorApply).not.toHaveBeenCalled()
    wrapper.unmount()
  })

  it('при частичном сбое предлагает откат и продолжение с конкретного файла', async () => {
    const { wrapper, store } = await setup()
    store.status = 'conflict'
    store.report = {
      planId: 'plan-1', operation: 'replace', state: 'partial', applied: ['A.md'], skipped: [],
      failed: { path: 'B.md', reason: 'conflict' }, rolledBack: [],
    } as never
    store.error = 'сбой записи'
    await nextTick()
    expect(wrapper.text()).toContain('B.md')
    const buttons = wrapper.findAll('.dialog-actions button')
    const resume = buttons.find(button => button.text() === 'Продолжить с файла')
    const rollback = buttons.find(button => button.text() === 'Откатить изменения')
    expect(resume).toBeTruthy()
    expect(rollback).toBeTruthy()
    await resume!.trigger('click')
    await flushPromises()
    expect(mocked.RefactorResume).toHaveBeenCalledWith(expect.objectContaining({ planId: 'plan-1', fromPath: 'B.md' }))
    wrapper.unmount()
  })
})
