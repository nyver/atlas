import { expect, test, type Page } from '@playwright/test'
import { insertCommand, setDocumentMode } from './menuHelpers'

type ImageWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  image: {
    text: string
    revision: string
    saves: string[]
    assetCalls: number
    assetBase64: string
    imports: number
    deletes: number
  }
}

const tinyPng = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII='

async function setup(page: Page, initialText: string) {
  await page.addInitScript(initial => {
    const tiny = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII='
    const w = window as unknown as ImageWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'База', vaultId: 'vault', initialFileId: 'note', fts5: false,
      layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
    }
    w.image = { text: initial, revision: 'r1', saves: [], assetCalls: 0, assetBase64: tiny, imports: 0, deletes: 0 }
    const items = [{ id: 'note', name: '00 Главная.md', path: '00 Главная.md', kind: 'note', readOnly: false }]
    const read = () => ok({
      fileId: 'note', path: '00 Главная.md', text: w.image.text, revision: w.image.revision,
      bom: false, eol: 'LF', readOnly: false, finalNewline: true,
    })
    w.go = { app: { App: {
      ChooseVault: () => ok({ cancelled: false, session }),
      RecentProfiles: () => ok([]),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      DiscardBuffer: () => ok({}),
      PutDraft: () => ok({}),
      OperationsJournal: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      ListDir: () => ok({ items, nextCursor: '', skipped: 0 }),
      ReadFile: read,
      RefreshFile: read,
      SaveFile: request => {
        w.image.text = String(request?.text ?? '')
        w.image.saves.push(w.image.text)
        w.image.revision += '-saved'
        return ok({ fileId: 'note', revision: w.image.revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
      AutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      AttachmentSettings: () => ok({
        settings: { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] },
        example: '98 Вложения/Заметка-2026-12-20-0123456789ab.png',
        defaults: { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] },
      }),
      JobStatus: () => ok({
        jobId: 'job', state: 'ready', available: true, partial: false, running: false,
        scanned: 1, indexed: 1, failed: 0, skipped: 0, generation: 1, seq: 1, code: '',
      }),
      ResolveVisual: () => ok({ id: 'img', kind: 'image', name: 'План.png', path: '98 Вложения/План.png', readOnly: false }),
      ReadAsset: () => {
        w.image.assetCalls++
        return ok({ mime: 'image/png', base64: w.image.assetBase64, width: 10, height: 10, revision: 'asset-r1' })
      },
      ImportAttachment: () => { w.image.imports++; return ok({ cancelled: true }) },
      DeleteNode: () => { w.image.deletes++; return ok({ removed: [], remaining: [] }) },
    } } }
  }, initialText)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Заметка' })).toBeVisible()
}

test('image parameters affect one occurrence, render literal captions, scale in a narrow split pane and survive reopen', async ({ page }) => {
  await setup(page, '# Заметка\n\n![План](98%20Вложения/План.png)\n\n![[План.png|320]]')
  const preview = page.locator('.preview-scroll')
  await expect(preview.locator('.visual-preview img')).toHaveCount(2)
  await expect(preview.locator('.visual-caption')).toHaveCount(0)
  const initial = await preview.locator('.visual-preview img').evaluateAll(images => images.map(image => image.getAttribute('width')))
  expect(initial).toEqual(['10', '320'])

  await preview.locator('.visual-preview img').first().click()
  const dialog = page.getByRole('dialog', { name: 'Параметры изображения' })
  await expect(dialog).toBeVisible()
  const width = dialog.getByLabel('Ширина, px')
  const caption = dialog.getByLabel('Подпись')
  await expect(width).toHaveValue('')
  await expect(caption).toHaveValue('')
  await width.fill('480')
  await caption.fill('Рис. 1 — "план" <b>Этаж</b>')
  await dialog.getByRole('button', { name: 'Применить' }).click()
  await expect(dialog).toHaveCount(0)

  await setDocumentMode(page, 'Правка')
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  const source = await page.locator('.cm-content').innerText()
  const lines = source.split('\n').map(line => line.trim()).filter(Boolean)
  expect(lines[1]).toContain('![План](98%20Вложения/План.png)<!--atlas-image {"width":480,"caption":')
  expect(lines[1]).toContain('\\u003cb\\u003eЭтаж\\u003c/b\\u003e')
  expect(lines[1]).not.toContain('`')
  expect(lines[2]).toBe('![[План.png|320]]')
  await expect(editor).toContainText('План')

  await setDocumentMode(page, 'Рядом')
  const splitPreview = page.locator('.preview-scroll')
  await expect(splitPreview.locator('.visual-caption')).toHaveText('Рис. 1 — "план" <b>Этаж</b>')
  await expect(splitPreview.locator('.visual-caption b')).toHaveCount(0)
  await expect(splitPreview.locator('.visual-preview img').first()).toHaveAttribute('width', '480')
  await expect(splitPreview.locator('.visual-preview img').nth(1)).toHaveAttribute('width', '320')
  await expect(splitPreview.locator('.visual-caption')).toHaveCount(1)

  await page.setViewportSize({ width: 1200, height: 800 })
  await expect.poll(async () => {
    const image = await splitPreview.locator('.visual-preview img').first().boundingBox()
    const pane = await splitPreview.boundingBox()
    return image && pane && image.width <= pane.width && image.width < 470
  }).toBe(true)
  await page.setViewportSize({ width: 1700, height: 900 })
  await expect.poll(async () => {
    const image = await splitPreview.locator('.visual-preview img').first().boundingBox()
    return image?.width ?? 0
  }).toBeGreaterThan(470)
  const wideWidth = await splitPreview.locator('.visual-preview img').first().evaluate(image => image.getBoundingClientRect().width)
  expect(wideWidth).toBeLessThanOrEqual(481)

  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as ImageWindow).image.saves.length)).toBe(1)
  const savedText = await page.evaluate(() => (window as unknown as ImageWindow).image.saves[0])
  expect(savedText).toContain('<!--atlas-image {"width":480,"caption":')
  expect(savedText).toContain('![[План.png|320]]')
  await page.getByRole('button', { name: 'Закрыть 00 Главная.md' }).click()
  await page.locator('.tree-row[data-node-id="note"]').click()
  await expect(page.locator('.preview-scroll .visual-preview img')).toHaveCount(2)
  await page.locator('.preview-scroll .visual-preview img').first().click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByLabel('Ширина, px')).toHaveValue('480')
  await expect(dialog.getByLabel('Подпись')).toHaveValue('Рис. 1 — "план" <b>Этаж</b>')

  await dialog.getByRole('button', { name: 'Сбросить' }).click()
  await dialog.getByRole('button', { name: 'Применить' }).click()
  await setDocumentMode(page, 'Правка')
  const resetSource = await page.locator('.cm-content').innerText()
  expect(resetSource).toContain('![План](98%20Вложения/План.png)')
  expect(resetSource).not.toContain('atlas-image')
  expect(resetSource).toContain('![[План.png|320]]')
  await page.locator('.cm-content').click()
  await page.keyboard.press('Control+z')
  const undone = await page.locator('.cm-content').innerText()
  expect(undone).toContain('atlas-image')
  expect(undone).toContain('"width":480')
  expect(await page.evaluate(() => (window as unknown as ImageWindow).image.assetBase64)).toBe(tinyPng)
  expect(await page.evaluate(() => (window as unknown as ImageWindow).image.imports)).toBe(0)
  expect(await page.evaluate(() => (window as unknown as ImageWindow).image.deletes)).toBe(0)
})

test('image params validate bounds, support keyboard escape and reset, preserve input on conflict and undo legacy reset', async ({ page }) => {
  await setup(page, '# Заметка\n\n![План](98%20Вложения/План.png)\n\n![[Фото.png|320]]')
  await setDocumentMode(page, 'Правка')
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.click()
  await page.keyboard.press('Control+Home')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  const trigger = page.locator('.document-panel .insert-menu-toggle')
  await trigger.focus()
  await trigger.press('Enter')
  const insertMenu = page.getByRole('menu', { name: 'Вставка', exact: true })
  await expect(insertMenu).toBeVisible()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  const dialog = page.getByRole('dialog', { name: 'Параметры изображения' })
  await expect(dialog).toBeVisible()
  const width = dialog.getByLabel('Ширина, px')
  for (const invalid of ['0', '1200.5', '1201', '-1', 'abc']) {
    await width.fill(invalid)
    await dialog.getByRole('button', { name: 'Применить' }).click()
    await expect(dialog.getByRole('alert')).toContainText('целым числом от 1 до 1200')
    await expect(width).toHaveValue(invalid)
  }
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(trigger).toBeFocused()
  expect(await page.locator('.cm-content').innerText()).not.toContain('atlas-image')

  await trigger.press('Enter')
  await expect(insertMenu).toBeVisible()
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('ArrowDown')
  await page.keyboard.press('Enter')
  await expect(dialog).toBeVisible()
  await width.fill('500')
  await dialog.getByLabel('Подпись').fill('Новая')
  await page.evaluate(() => (document.querySelector('dialog.image-params-dialog') as HTMLDialogElement).close())
  await page.locator('.cm-content').click()
  await page.keyboard.press('Control+End')
  await page.keyboard.insertText('!')
  await expect(page.locator('.cm-content')).toContainText('!')
  await page.evaluate(() => (document.querySelector('dialog.image-params-dialog') as HTMLDialogElement).showModal())
  await dialog.getByRole('button', { name: 'Применить' }).click()
  await expect(dialog.getByRole('alert')).toContainText('Исходная вставка или буфер изменились')
  await expect(width).toHaveValue('500')
  await expect(dialog.getByLabel('Подпись')).toHaveValue('Новая')
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toHaveCount(0)
  const conflicted = await page.locator('.cm-content').innerText()
  expect(conflicted).toContain('!')
  expect(conflicted).not.toContain('atlas-image')

  const wikiLine = page.locator('.cm-line', { hasText: '![[Фото.png|320]]' })
  await wikiLine.click()
  await page.keyboard.press('Home')
  await insertCommand(page, 'Параметры изображения')
  await expect(dialog).toBeVisible()
  await expect(width).toHaveValue('320')
  await dialog.getByRole('button', { name: 'Сбросить' }).click()
  await expect(width).toHaveValue('')
  await expect(dialog.getByLabel('Подпись')).toHaveValue('')
  await dialog.getByRole('button', { name: 'Применить' }).click()
  await expect(page.locator('.cm-content')).not.toContainText('|320]]')
  await expect(page.locator('.cm-content')).toContainText('![[Фото.png]]')
  await page.locator('.cm-content').click()
  await page.keyboard.press('Control+z')
  await expect(page.locator('.cm-content')).toContainText('![[Фото.png|320]]')
})
