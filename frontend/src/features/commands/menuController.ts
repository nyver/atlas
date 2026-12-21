import { ref } from 'vue'
import type { CommandRegistry, CommandResult } from './catalog'

export type MenuId = 'project' | 'overview' | 'insert' | 'document' | 'mode'

export type MenuCloseReason = 'select' | 'escape' | 'outside' | 'context' | 'resize' | 'programmatic'

export interface MenuControllerOptions {
  registry: CommandRegistry
  contextToken: () => string
  menuName: (menu: MenuId) => string
  beforeExecute?: () => Promise<void>
  onDenied?: (message: string) => void
  onClosed?: (menu: MenuId, reason: MenuCloseReason) => void
}

export function createMenuController(options: MenuControllerOptions) {
  const openMenu = ref<MenuId>()
  const menuToken = ref('')

  function open(menu: MenuId) {
    if (openMenu.value === menu) return
    if (openMenu.value) close('programmatic')
    openMenu.value = menu
    menuToken.value = options.contextToken()
  }

  function close(reason: MenuCloseReason = 'programmatic') {
    const menu = openMenu.value
    if (!menu) return
    openMenu.value = undefined
    menuToken.value = ''
    options.onClosed?.(menu, reason)
  }

  function toggle(menu: MenuId) {
    if (openMenu.value === menu) close('programmatic')
    else open(menu)
  }

  function closeIfContextChanged(): boolean {
    if (!openMenu.value) return false
    if (options.contextToken() === menuToken.value) return false
    close('context')
    return true
  }

  async function select(menu: MenuId, id: string): Promise<CommandResult | undefined> {
    if (openMenu.value !== menu) return undefined
    const token = menuToken.value
    const staleMessage = 'Контекст изменился. Откройте меню «' + options.menuName(menu) + '» заново.'
    const check = options.registry.check(id, token, staleMessage)
    if (!check.ok) {
      close('select')
      options.onDenied?.(check.message ?? 'Команда недоступна.')
      return check
    }
    close('select')
    await options.beforeExecute?.()
    const result = await options.registry.execute(id, token, staleMessage)
    if (!result.ok && result.message) options.onDenied?.(result.message)
    return result
  }

  return {
    openMenu,
    menuToken,
    open,
    close,
    toggle,
    closeIfContextChanged,
    select,
    isOpen: (menu: MenuId) => openMenu.value === menu,
  }
}
