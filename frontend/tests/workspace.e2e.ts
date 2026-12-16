import { expect, test, type Page } from '@playwright/test'

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlas: {
    saves: string[]
    drafts: string[]
    finished: boolean
    failSave: boolean
    cancelled: boolean
    external?: string
    queries: string[]
    opens: number[]
  }
}

async function setup(page: Page) {
  await page.addInitScript(() => {
    const browser = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: 'note', fts5: true,
      layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 },
    }
    let text = '# Учебная база\n\nЛокальная заметка.\n'
    let revision = 'r1'
    browser.atlas = { saves: [], drafts: [], finished: false, failSave: false, cancelled: false, queries: [], opens: [] }
    const readFile = () => ok({
      fileId: 'note', path: '00 Главная.md', text: browser.atlas.external ?? text,
      revision: browser.atlas.external ? 'external' : revision, bom: false, eol: 'LF', readOnly: false, finalNewline: true,
    })
    browser.go = { app: { App: {
      ChooseVault: () => browser.atlas.cancelled ? ok({ cancelled: true }) : ok({ session, cancelled: false }),
      RecentProfiles: () => ok([{ vaultId: 'vault', name: 'Учебная база', lastOpened: '2026-12-16T00:00:00Z' }]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      ListDir: () => ok({ items: [{ id: 'note', path: '00 Главная.md', name: '00 Главная.md', kind: 'note', readOnly: false }], nextCursor: '', skipped: 0 }),
      PutDraft: request => {
        browser.atlas.drafts.push(String(request?.text))
        return ok({})
      },
      ReadFile: readFile,
      RefreshFile: readFile,
      JobStatus: () => ok({
        jobId: 'test-job', state: 'ready', available: true, partial: false, running: false,
        scanned: 1, indexed: 1, failed: 0, skipped: 0, generation: 1, seq: 1, code: '',
      }),
      Search: request => {
        browser.atlas.queries.push(String(request?.query))
        return ok({
          items: [{
            fileId: 'note', title: 'Учебная база', path: '00 Главная.md', line: 3, heading: '',
            revision, snippet: 'Локальная заметка.', totalMatchingSections: 1, highlights: [{ start: 10, end: 17 }],
          }],
          requestId: request?.requestId, nextCursor: '', generation: 1, partial: false,
        })
      },
      OpenIndexed: request => {
        browser.atlas.opens.push(Number(request?.line))
        return ok({ node: { id: 'note', path: '00 Главная.md', kind: 'note' }, changed: false, line: request?.line })
      },
      Backlinks: () => ok({
        properties: { tags: ['calendar'], status: 'Принято' }, revision,
        headings: [{ title: 'Учебная база', line: 1, level: 1 }],
        backlinks: [{ fileId: 'note', path: '00 Главная.md', revision, line: 3, label: 'Обратная ссылка' }],
        problems: [{ path: '00 Главная.md', target: 'Пропущенная цель', line: 3, state: 'missing' }],
      }),
      SaveFile: async request => {
        browser.atlas.saves.push(String(request?.text))
        while (!browser.atlas.finished) await new Promise(resolve => setTimeout(resolve, 20))
        if (browser.atlas.failSave) return { ok: false, error: { code: 'READ_ONLY', message: 'Запись запрещена.', retryable: false } }
        revision += '-saved'
        text = String(request?.text)
        return ok({ fileId: 'note', revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
    } } }
  })
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Учебная база' })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Учебная база' })).toBeVisible()
}

test('T03 keeps newer input while the saved edit sequence is in flight', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('Правка №1 🌱')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Сохранение…' })).toBeDisabled()
  await source.press('Control+End')
  await page.keyboard.insertText(' и №2')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  await expect(page.getByText('Есть правки', { exact: true })).toBeVisible()
  await expect(source).toContainText('Правка №1 🌱 и №2')
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.drafts)).toContainEqual(
    '# Учебная база\n\nЛокальная заметка.\nПравка №1 🌱 и №2',
  )
  const [submitted] = await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)
  expect(submitted).not.toContain('№2')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Сохранено', { exact: true })).toBeVisible()
})

test('T03 shows a refused write and keeps the editor buffer', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('Черновик')
  await page.evaluate(() => {
    const state = (window as unknown as MockWindow).atlas
    state.finished = true
    state.failSave = true
  })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Запись запрещена.')).toBeVisible()
  await expect(source).toContainText('Черновик')
})

test('T04 compares an external edit with the dirty buffer', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.press('Control+End')
  await page.keyboard.insertText('Правки автора')
  await page.evaluate(() => {
    (window as unknown as MockWindow).atlas.external = 'Версия другого редактора'
    window.dispatchEvent(new Event('focus'))
  })
  await expect(page.getByText('Файл изменился на диске')).toBeVisible()
  await page.getByText('Сравнить версии').click()
  await expect(page.getByText('Версия другого редактора', { exact: true })).toBeVisible()
  await expect(source).toContainText('Правки автора')
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled()
  await page.getByRole('button', { name: 'Продолжить с моими правками' }).click()
  await expect(source).toContainText('Правки автора')
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeEnabled()
})

test('A3 searches and opens the indexed source line with the keyboard', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Поиск', exact: true }).click()
  const search = page.getByRole('textbox', { name: 'Запрос поиска' })
  await expect(search).toBeFocused()
  await search.fill('tag:calendar заметка')
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.queries)).toContain('tag:calendar заметка')
  await expect(page.locator('.search-result mark')).toHaveText('заметка')
  await search.press('ArrowDown')
  await search.press('Enter')
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(page.locator('.cm-activeLine')).toContainText('Локальная заметка.')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.opens)).toEqual([3])
})

test('A3 shows properties, backlinks and unresolved targets', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Сведения', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Сведения о документе' })
  await expect(panel.getByText('calendar', { exact: true })).toBeVisible()
  await expect(panel.getByText('Обратная ссылка', { exact: true })).toBeVisible()
  await expect(panel.getByText('Цель отсутствует', { exact: true })).toBeVisible()
  await panel.getByRole('button', { name: '00 Главная.md · 3' }).click()
  await expect(page.locator('.cm-activeLine')).toContainText('Локальная заметка.')
})
