import { cpSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { expect, test } from '@playwright/test'

const fixture = fileURLToPath(new URL('./fixtures/site', import.meta.url))

test('offline exported site searches from disk, navigates without a server and renders text safely', async ({ browser }, testInfo) => {
  const transferred = testInfo.outputPath('transferred-site')
  cpSync(fixture, transferred, { recursive: true })
  const indexURL = pathToFileURL(join(transferred, 'index.html')).href
  const context = await browser.newContext({ offline: true, javaScriptEnabled: true })
  try {
    const page = await context.newPage()
    const requests: string[] = []
    const consoleErrors: string[] = []
    page.on('request', request => requests.push(request.url()))
    page.on('console', message => {
      if (message.type() === 'error') consoleErrors.push(message.text())
    })
    await page.goto(indexURL)
    await expect(page.getByRole('heading', { name: 'Оглавление' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Первая заметка' })).toBeVisible()
    await expect(page.getByRole('link', { name: 'Вторая заметка' })).toBeVisible()

    const input = page.locator('#site-search')
    await input.fill('Кириллический')
    const results = page.locator('#site-search-results li')
    await expect(results).toHaveCount(1)
    await expect(results.first().locator('a')).toHaveText('Первая заметка')
    await results.first().locator('a').click()
    await expect(page).toHaveURL(/pages\/p-\d+\.html#/)
    await expect(page.getByRole('heading', { name: 'Кириллический раздел' })).toBeVisible()
    await page.getByRole('link', { name: '← К оглавлению' }).click()
    await expect(page).toHaveURL(/index\.html$/)

    await input.fill('Уникальное слово')
    await expect(results).toHaveCount(1)
    await expect(results.first().locator('a')).toHaveText('Вторая заметка')
    await results.first().locator('a').click()
    await expect(page).toHaveURL(/pages\/p-\d+\.html#/)
    await expect(page.getByRole('heading', { name: 'Цели' })).toBeVisible()
    await page.getByRole('link', { name: '← К оглавлению' }).click()
    await expect(page).toHaveURL(/index\.html$/)

    await input.fill('неттакогослова')
    await expect(page.locator('#site-search-status')).toHaveText('Ничего не найдено.')
    await expect(results).toHaveCount(0)

    await input.fill('разметка')
    await expect(results).toHaveCount(1)
    await expect(page.locator('#site-search-results b')).toHaveCount(0)
    await expect(results.first()).toContainText('<b>разметка</b>')
    expect(consoleErrors.filter(message => /Content Security Policy|Refused/iu.test(message))).toEqual([])
    expect(requests.every(url => url.startsWith('file:'))).toBe(true)
  } finally {
    await context.close()
  }

  // The table of contents and page links remain usable when scripts are disabled.
  const noScript = await browser.newContext({ offline: true, javaScriptEnabled: false })
  try {
    const page = await noScript.newPage()
    await page.goto(indexURL)
    const link = page.getByRole('link', { name: 'Первая заметка' })
    await expect(link).toBeVisible()
    await link.click()
    await expect(page.getByRole('heading', { name: 'Первая заметка' })).toBeVisible()
    await expect(page.getByRole('link', { name: '← К оглавлению' })).toBeVisible()
  } finally {
    await noScript.close()
  }
})
