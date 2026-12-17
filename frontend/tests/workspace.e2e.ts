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
    let cleanup = 0
    browser.atlas = { saves: [], drafts: [], finished: false, failSave: false, cancelled: false, queries: [], opens: [] }
    const readFile = () => ok({
      fileId: 'note', path: '00 Главная.md', text: browser.atlas.external ?? text,
      revision: browser.atlas.external ? 'external' : revision, bom: false, eol: 'LF', readOnly: false, finalNewline: true,
    })
    browser.go = { app: { App: {
      ChooseVault: () => browser.atlas.cancelled ? ok({ cancelled: true }) : ok({ session, cancelled: false }),
      RecentProfiles: () => ok(cleanup === 2 ? [] : [{
        vaultId: 'vault', name: 'Учебная база', lastOpened: '2026-12-16T00:00:00Z', forgetPending: cleanup === 1,
      }]),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      DiscardBuffer: () => ok({}),
      PreviewForget: () => ok({
        vaultId: 'vault', name: 'Учебная база', confirmationId: 'confirm-' + cleanup, unreadable: 0,
        drafts: cleanup === 0 ? ['Оставшийся черновик.md'] : [], recovery: [],
        forgetPending: cleanup === 1, filesRemain: cleanup === 0, credentialsRemain: true,
      }),
      CancelForget: () => ok({}),
      ForgetVault: request => {
        if (request?.confirmationId !== 'confirm-' + cleanup) return { ok: false }
        cleanup++
        return ok({ complete: cleanup === 2, remaining: cleanup === 1 ? ['credentials'] : [] })
      },
      Diagnostics: () => ok({
        application: '0.2.0', engines: [{ name: 'Java', state: 'unavailable' }], cacheBytes: 0, renderPending: 0, warnings: [],
        index: { indexed: 1, stale: 0, skipped: 1, failed: 0, pending: 0, lastSuccess: '2026-12-17T12:00:00Z',
          bytes: 42000, issues: [{ path: 'Длинная заметка.md', reason: 'UNSUPPORTED' }], code: '' },
      }),
      PrepareDiagnosticReport: request => ok({
        id: 'report', text: JSON.stringify({ indexed: 1, ...(request?.includePaths ? { path: 'Длинная заметка.md' } : {}) }),
      }),
      SaveDiagnosticReport: () => ok({ cancelled: false }),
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
  await expect(page.getByRole('button', { name: 'Учебная база', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Учебная база' })).toBeVisible()
}

test('T16 asks to close dirty buffers and previews, cancels and retries profile cleanup', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await page.getByRole('textbox', { name: 'Исходник заметки' }).press('End')
  await page.keyboard.insertText('Правки перед закрытием')
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  const modal = page.getByRole('dialog')
  await expect(modal.getByRole('heading', { name: 'Несохранённые вкладки' })).toBeVisible()
  await modal.getByRole('button', { name: 'Отбросить выбранные' }).click()
  const forget = page.getByRole('button', { name: 'Забыть базу Учебная база' })
  await forget.click()
  await expect(modal.getByText('Оставшийся черновик.md')).toBeVisible()
  await expect(modal.getByRole('button', { name: 'Отмена' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(forget).toBeFocused()
  await forget.click()
  await modal.getByRole('button', { name: 'Удалить данные профиля' }).click()
  await expect(page.getByRole('alert')).toContainText('ключи моделей')
  await page.getByRole('button', { name: 'Повторить очистку Учебная база' }).click()
  await expect(modal.getByText(/Служебные файлы удалены/)).toBeVisible()
  await modal.getByRole('button', { name: 'Удалить данные профиля' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeFocused()
  await expect(page.getByRole('heading', { name: 'Недавние базы' })).toHaveCount(0)
})

test('diagnostic report hides paths by default and supports keyboard cancellation', async ({ page }) => {
  await setup(page)
  const trigger = page.getByRole('button', { name: 'Диагностика' })
  await trigger.click()
  const dialog = page.getByRole('dialog', { name: 'Диагностика' })
  await expect(dialog.getByText('Длинная заметка.md')).toBeVisible()
  const include = dialog.getByRole('checkbox', { name: 'Включить относительные пути в отчёт' })
  await expect(include).not.toBeChecked()
  await dialog.getByRole('button', { name: 'Просмотреть отчёт' }).click()
  const preview = dialog.getByLabel('Предварительный просмотр отчёта')
  await expect(preview).toHaveText('{"indexed":1}')
  await dialog.getByRole('button', { name: 'Отменить экспорт' }).click()
  await expect(preview).toHaveCount(0)
  await include.check()
  await dialog.getByRole('button', { name: 'Просмотреть отчёт' }).click()
  await expect(preview).toContainText('Длинная заметка.md')
  await page.keyboard.press('Escape')
  await expect(trigger).toBeFocused()
})

for (const viewport of [{ width: 1024, height: 720 }, { width: 1440, height: 940 }]) {
  for (const scale of [1, 1.25, 1.5]) {
    test(`workspace keyboard actions at ${viewport.width}×${viewport.height} and device scale ${scale}`, async ({ browser, baseURL }) => {
      const context = await browser.newContext({ baseURL, viewport, deviceScaleFactor: scale })
      try {
        const page = await context.newPage()
        await setup(page)
        const diagnostics = page.getByRole('button', { name: 'Диагностика' })
        await expect(diagnostics).toBeInViewport()
        await diagnostics.press('Enter')
        await expect(page.getByRole('dialog', { name: 'Диагностика' })).toBeVisible()
        await page.keyboard.press('Escape')
        await expect(diagnostics).toBeFocused()
        const search = page.getByRole('button', { name: 'Поиск', exact: true })
        await expect(search).toBeInViewport()
        await search.press('Enter')
        await expect(page.getByRole('textbox', { name: 'Запрос поиска' })).toBeFocused()
        await page.keyboard.press('Escape')
        await expect(search).toBeFocused()
      } finally {
        await context.close()
      }
    })
  }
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
