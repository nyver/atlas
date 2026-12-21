import { expect, type Locator, type Page } from '@playwright/test'

type AccessibleName = string | RegExp

async function clickMenuItem(menu: Locator, name: AccessibleName) {
  const exact = typeof name === 'string'
  for (const role of ['menuitem', 'menuitemcheckbox', 'menuitemradio'] as const) {
    const item = menu.getByRole(role, { name, exact })
    if (await item.count()) {
      await item.first().click()
      return
    }
  }
  for (const role of ['menuitem', 'menuitemcheckbox', 'menuitemradio'] as const) {
    const item = menu.getByRole(role, { name, exact: false })
    if (await item.count()) {
      await item.first().click()
      return
    }
  }
  throw new Error('Пункт меню не найден: ' + String(name))
}

export async function openProjectMenu(page: Page) {
  const trigger = page.getByRole('button', { name: 'Проект', exact: true })
  await trigger.click()
  const menu = page.getByRole('menu', { name: 'Проект', exact: true })
  await expect(menu).toBeVisible()
  return menu
}

export async function projectCommand(page: Page, name: AccessibleName) {
  const menu = await openProjectMenu(page)
  await clickMenuItem(menu, name)
}

export async function openOverviewMenu(page: Page) {
  await page.getByRole('button', { name: 'Обзор', exact: true }).click()
  const menu = page.getByRole('menu', { name: 'Обзор', exact: true })
  await expect(menu).toBeVisible()
  return menu
}

export async function overviewCommand(page: Page, name: AccessibleName) {
  const menu = await openOverviewMenu(page)
  await clickMenuItem(menu, name)
}

export async function openDocumentMenu(page: Page) {
  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  const menu = page.getByRole('menu', { name: 'Документ', exact: true })
  await expect(menu).toBeVisible()
  return menu
}

export async function documentCommand(page: Page, name: AccessibleName) {
  const menu = await openDocumentMenu(page)
  await clickMenuItem(menu, name)
}

export async function insertCommand(page: Page, name: AccessibleName) {
  const trigger = page.getByRole('button', { name: 'Вставка', exact: true })
  if (await trigger.isVisible().catch(() => false)) {
    await trigger.click()
    const menu = page.getByRole('menu', { name: 'Вставка', exact: true })
    await expect(menu).toBeVisible()
    await clickMenuItem(menu, name)
    return
  }
  const menu = await openDocumentMenu(page)
  await clickMenuItem(menu, name)
}

export async function setDocumentMode(page: Page, name: 'Чтение' | 'Правка' | 'Живой предпросмотр' | 'Рядом') {
  const segment = page.locator('.document-panel .segment').getByRole('button', { name, exact: true })
  if (await segment.isVisible().catch(() => false)) {
    await segment.click()
    return
  }
  const trigger = page.locator('.document-panel .mode-menu-toggle')
  await trigger.click()
  const menu = page.getByRole('menu', { name: 'Режим документа', exact: true })
  await expect(menu).toBeVisible()
  await menu.getByRole('menuitemradio', { name, exact: true }).click()
}

export async function openGitPanel(page: Page) {
  const direct = page.locator('.topbar .git-toggle')
  if (await direct.isVisible().catch(() => false)) {
    await direct.click()
    return
  }
  await projectCommand(page, /^Git(?: ·|$)/)
}
