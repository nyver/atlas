import { copyFileSync, mkdirSync } from 'node:fs'
import { dirname } from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { expect, test } from '@playwright/test'

const fixture = fileURLToPath(new URL('./fixtures/note.html', import.meta.url))

test('standalone note HTML opens from a moved file without network, scripts or source paths', async ({ browser }, testInfo) => {
  const moved = testInfo.outputPath('moved', 'single.html')
  mkdirSync(dirname(moved), { recursive: true })
  copyFileSync(fixture, moved)
  const context = await browser.newContext({ offline: true })
  try {
    const page = await context.newPage()
    const requests: string[] = []
    const consoleErrors: string[] = []
    page.on('request', request => requests.push(request.url()))
    page.on('console', message => {
      if (message.type() === 'error') consoleErrors.push(message.text())
    })
    await page.goto(pathToFileURL(moved).href)
    await expect(page.getByRole('heading', { name: 'Перенесённая заметка' })).toBeVisible()
    await expect(page.locator('table')).toBeVisible()
    await expect(page.getByText('Подпись плана')).toBeVisible()
    await expect(page.getByText('Соседняя подпись')).toBeVisible()
    await expect(page.getByText('внешний')).toBeVisible()
    const probe = await page.evaluate(() => {
      const image = document.querySelector('img')
      const activeLinks = Array.from(document.querySelectorAll('a')).map(link => link.getAttribute('href') ?? '')
      return {
        scriptCount: document.querySelectorAll('script').length,
        executed: (window as unknown as { __noteExecuted?: boolean }).__noteExecuted === true,
        imageLoaded: !!image && image.complete && image.naturalWidth > 0,
        imageWidth: image?.getAttribute('width'),
        activeLinks,
        sourcePaths: document.documentElement.outerHTML.includes('file://') || document.documentElement.outerHTML.includes('src="pic.png"'),
        toolbarCount: document.querySelectorAll('.topbar, .document-toolbar, .statusbar').length,
      }
    })
    expect(probe.scriptCount).toBe(0)
    expect(probe.executed).toBe(false)
    expect(probe.imageLoaded).toBe(true)
    expect(probe.imageWidth).toBe('240')
    expect(probe.activeLinks.every(href => href.startsWith('#'))).toBe(true)
    expect(probe.activeLinks.length).toBeGreaterThan(0)
    expect(probe.sourcePaths).toBe(false)
    expect(probe.toolbarCount).toBe(0)
    await page.getByRole('link', { name: 'переход к разделу' }).click()
    expect(decodeURIComponent(page.url())).toContain('#раздел-назначения')
    await expect(page.locator('#раздел-назначения')).toBeVisible()
    expect(consoleErrors.filter(message => /Content Security Policy|Refused/iu.test(message))).toEqual([])
    expect(requests.every(url => url.startsWith('file:'))).toBe(true)
  } finally {
    await context.close()
  }
})
