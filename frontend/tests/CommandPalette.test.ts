// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import CommandPalette from '../src/features/commands/CommandPalette.vue'
import type { PaletteCommand } from '../src/features/commands/catalog'

const items: PaletteCommand[] = [
  { id: 'document.save', title: 'Сохранить заметку', keywords: 'save', shortcut: 'Ctrl+S', category: 'Документ', available: true },
  { id: 'refactor.replace', title: 'Глобальная замена текста', keywords: 'regex замена', category: 'Инструменты', available: true },
  { id: 'search.names', title: 'Переход по имени', keywords: 'найти', shortcut: 'Ctrl+P', category: 'Поиск', available: false, reason: 'Откройте базу.' },
]

async function mountPalette(run = vi.fn().mockResolvedValue({ ok: true })) {
  const trigger = document.createElement('button')
  document.body.appendChild(trigger)
  trigger.focus()
  const wrapper = mount(CommandPalette, {
    attachTo: document.body,
    props: { items, contextToken: 'token-1', run },
  })
  await flushPromises()
  await nextTick()
  return { wrapper, trigger, run }
}

describe('CommandPalette', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
  })

  it('фильтрует без учёта регистра, перемещается стрелками и запускает выбранную команду', async () => {
    const run = vi.fn().mockResolvedValue({ ok: true })
    const { wrapper } = await mountPalette(run)
    const input = wrapper.get('input')
    expect(document.activeElement).toBe(input.element)
    await input.setValue('ЗАМЕН')
    const options = wrapper.findAll('[role="option"]')
    expect(options).toHaveLength(1)
    expect(options[0]!.text()).toContain('Глобальная замена')
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(run).toHaveBeenCalledWith('refactor.replace', 'token-1')
    expect(wrapper.emitted('close')).toBeTruthy()
  })

  it('перемещает выбор стрелками и не выполняет недоступную команду', async () => {
    const run = vi.fn().mockResolvedValue({ ok: true })
    const { wrapper } = await mountPalette(run)
    const input = wrapper.get('input')
    await input.trigger('keydown', { key: 'ArrowDown' })
    await input.trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(run).toHaveBeenCalledWith('refactor.replace', 'token-1')
    run.mockClear()
    const disabled = wrapper.findComponent(CommandPalette)
    expect(disabled.exists()).toBe(true)
    const two = await mountPalette(run)
    await two.wrapper.get('input').setValue('переход')
    await two.wrapper.get('input').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(run).not.toHaveBeenCalled()
  })

  it('показывает причину недоступности, пустой результат и закрывает по Esc', async () => {
    const { wrapper, trigger } = await mountPalette()
    await wrapper.get('input').setValue('переход')
    const disabled = wrapper.get('[role="option"]')
    expect(disabled.attributes('disabled')).toBeDefined()
    expect(disabled.text()).toContain('Откройте базу.')
    await wrapper.get('input').setValue('нет-такой-команды')
    expect(wrapper.text()).toContain('Команды не найдены.')
    await wrapper.get('input').trigger('keydown', { key: 'Escape' })
    expect(wrapper.emitted('close')).toBeTruthy()
    wrapper.unmount()
    expect(document.activeElement).toBe(trigger)
  })

  it('оставляет палитру открытой и показывает ошибку при отказе выполнения', async () => {
    const run = vi.fn().mockResolvedValue({ ok: false, message: 'Контекст изменился.' })
    const { wrapper } = await mountPalette(run)
    await wrapper.get('input').trigger('keydown', { key: 'Enter' })
    await flushPromises()
    expect(wrapper.text()).toContain('Контекст изменился.')
    expect(wrapper.emitted('close')).toBeFalsy()
  })
})
