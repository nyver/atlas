// @vitest-environment happy-dom
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import CommandMenu from '../src/features/commands/CommandMenu.vue'
import type { ActionMenuSection } from '../src/features/commands/menus'

const sections: ActionMenuSection[] = [
  {
    id: 'first',
    title: 'Первый раздел',
    items: [
      { id: 'one', title: 'Действие один', shortcut: 'Ctrl+1', disabled: false },
      { id: 'two', title: 'Действие два', disabled: true, reason: 'Недоступно сейчас.' },
    ],
  },
  {
    id: 'second',
    title: 'Второй раздел',
    items: [
      { id: 'three', title: 'Действие три', disabled: false, role: 'menuitemradio', checked: true },
      { id: 'four', title: 'Действие четыре', disabled: false, role: 'menuitemcheckbox', checked: false },
    ],
  },
]

function menuElement(menuId = 'test-menu') {
  return document.getElementById(menuId + '-list') as HTMLElement | null
}

function itemElement(id: string, menuId = 'test-menu') {
  return document.getElementById(menuId + '-item-' + id) as HTMLButtonElement | null
}

async function press(element: Element, key: string) {
  const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true })
  element.dispatchEvent(event)
  await nextTick()
  return event
}

async function mountMenu(open = true, menuSections = sections) {
  const wrapper = mount(CommandMenu, {
    attachTo: document.body,
    props: {
      menuId: 'test-menu', label: 'Меню', menuName: 'Меню действий', header: 'Заголовок',
      sections: menuSections, open,
    },
  })
  await flushPromises()
  await nextTick()
  return wrapper
}

describe('CommandMenu', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
  })
  afterEach(() => {
    vi.restoreAllMocks()
  })

  it('связывает кнопку со списком и открывает меню по клику', async () => {
    const wrapper = await mountMenu(false)
    const trigger = wrapper.get('button')
    expect(trigger.attributes('aria-haspopup')).toBe('menu')
    expect(trigger.attributes('aria-expanded')).toBe('false')
    expect(menuElement()).toBeNull()
    await trigger.trigger('click')
    expect(wrapper.emitted('toggle')).toHaveLength(1)
    await wrapper.setProps({ open: true })
    await flushPromises()
    expect(trigger.attributes('aria-expanded')).toBe('true')
    expect(trigger.attributes('aria-controls')).toBe('test-menu-list')
    const menu = menuElement()
    expect(menu).not.toBeNull()
    expect(menu?.getAttribute('role')).toBe('menu')
    expect(menu?.getAttribute('aria-label')).toBe('Меню действий')
    expect(menu?.textContent).toContain('Заголовок')
    expect(menu?.textContent).toContain('Первый раздел')
    wrapper.unmount()
  })

  it('перемещает фокус стрелками, Home и End, отмечает выбранные роли', async () => {
    const wrapper = await mountMenu()
    const one = itemElement('one')!
    const two = itemElement('two')!
    const three = itemElement('three')!
    const four = itemElement('four')!
    expect(document.activeElement).toBe(one)
    expect(one.getAttribute('tabindex')).toBe('0')
    expect(two.getAttribute('aria-disabled')).toBe('true')
    expect(two.getAttribute('aria-describedby')).toBe('test-menu-item-two-reason')
    expect(document.getElementById('test-menu-item-two-reason')?.textContent).toBe('Недоступно сейчас.')
    expect(three.getAttribute('role')).toBe('menuitemradio')
    expect(three.getAttribute('aria-checked')).toBe('true')
    expect(four.getAttribute('role')).toBe('menuitemcheckbox')
    expect(four.getAttribute('aria-checked')).toBe('false')

    await press(one, 'ArrowDown')
    expect(document.activeElement).toBe(two)
    await press(two, 'ArrowDown')
    expect(document.activeElement).toBe(three)
    await press(three, 'End')
    expect(document.activeElement).toBe(four)
    await press(four, 'ArrowDown')
    expect(document.activeElement).toBe(one)
    await press(one, 'ArrowUp')
    expect(document.activeElement).toBe(four)
    await press(four, 'Home')
    expect(document.activeElement).toBe(one)
    wrapper.unmount()
  })

  it('выполняет доступный пункт по Enter и пробелу и не выполняет недоступный', async () => {
    const wrapper = await mountMenu()
    const one = itemElement('one')!
    const two = itemElement('two')!
    await press(one, 'Enter')
    expect(wrapper.emitted('select')).toEqual([['one']])
    await press(one, ' ')
    expect(wrapper.emitted('select')).toEqual([['one'], ['one']])
    await press(one, 'ArrowDown')
    await press(two, 'Enter')
    two.click()
    expect(wrapper.emitted('select')).toEqual([['one'], ['one']])
    wrapper.unmount()
  })

  it('закрывает меню по Esc и Tab, возвращая фокус на кнопку вызова', async () => {
    const wrapper = await mountMenu()
    const trigger = wrapper.get('button').element as HTMLButtonElement
    await press(itemElement('one')!, 'Escape')
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(document.activeElement).toBe(trigger)
    const tab = await press(itemElement('one')!, 'Tab')
    expect(wrapper.emitted('close')).toHaveLength(2)
    expect(document.activeElement).toBe(trigger)
    expect(tab.defaultPrevented).toBe(false)
    wrapper.unmount()
  })

  it('закрывается щелчком снаружи, сохраняя цель щелчка, и не закрывается внутри меню', async () => {
    const wrapper = await mountMenu()
    const outside = document.createElement('button')
    document.body.appendChild(outside)
    outside.addEventListener('pointerdown', () => outside.focus())
    itemElement('one')!.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(wrapper.emitted('close')).toBeUndefined()
    outside.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(wrapper.emitted('close')).toHaveLength(1)
    expect(document.activeElement).toBe(outside)
    wrapper.unmount()
  })

  it('снимает обработчики и наблюдатели при закрытии и размонтировании', async () => {
    const removeDocument = vi.spyOn(document, 'removeEventListener')
    const removeWindow = vi.spyOn(window, 'removeEventListener')
    const disconnect = vi.fn()
    const observe = vi.fn()
    class FakeResizeObserver {
      observe = observe
      disconnect = disconnect
      unobserve = vi.fn()
    }
    vi.stubGlobal('ResizeObserver', FakeResizeObserver)
    const wrapper = await mountMenu()
    expect(observe).toHaveBeenCalled()
    await wrapper.setProps({ open: false })
    await nextTick()
    expect(disconnect).toHaveBeenCalled()
    expect(removeDocument).toHaveBeenCalledWith('pointerdown', expect.any(Function), true)
    expect(removeDocument).toHaveBeenCalledWith('scroll', expect.any(Function), true)
    expect(removeWindow).toHaveBeenCalledWith('resize', expect.any(Function))
    await wrapper.setProps({ open: true })
    await flushPromises()
    const closesBefore = wrapper.emitted('close')?.length ?? 0
    wrapper.unmount()
    expect(removeDocument.mock.calls.length).toBeGreaterThanOrEqual(4)
    expect(removeWindow.mock.calls.length).toBeGreaterThanOrEqual(2)
    expect(disconnect.mock.calls.length).toBeGreaterThanOrEqual(2)
    document.body.dispatchEvent(new Event('pointerdown', { bubbles: true }))
    expect(wrapper.emitted('close')?.length ?? 0).toBe(closesBefore)
    vi.unstubAllGlobals()
  })
})
