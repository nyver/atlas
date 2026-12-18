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
    links: string[]
    holdLink: boolean
    recoverDraft?: boolean
  }
}

async function setup(page: Page, initialText = '# Учебная база\n\nЛокальная заметка.\n') {
  await page.addInitScript(initial => {
    const browser = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: 'note', fts5: true,
      layout: { tabs: [] as unknown[], missing: [], activeId: '', sidebarWidth: 280 },
    }
    let text = initial
    let revision = 'r1'
    let cleanup = 0
    browser.atlas = { saves: [], drafts: [], finished: false, failSave: false, cancelled: false, queries: [], opens: [], links: [], holdLink: false }
    const readFile = (request?: Record<string, unknown>) => request?.fileId === 'other'
      ? ok({ fileId: 'other', path: 'Другая.md', text: '# Другая\n', revision: 'r2', eol: 'LF', readOnly: true, finalNewline: true })
      : ok({
      fileId: 'note', path: '00 Главная.md', text: browser.atlas.external ?? text,
      revision: browser.atlas.external ? 'external' : revision, bom: false, eol: 'LF', readOnly: false, finalNewline: true,
    })
    browser.go = { app: { App: {
      ChooseVault: () => browser.atlas.cancelled ? ok({ cancelled: true }) : ok({ session, cancelled: false }),
      RecentProfiles: () => ok(cleanup === 2 ? [] : [{
        vaultId: 'vault', name: 'Учебная база', lastOpened: '2026-12-16T00:00:00Z', forgetPending: cleanup === 1,
      }]),
      CloseVault: () => ok({}),
      SaveLayout: request => {
        Object.assign(session.layout, request?.layout)
        return ok({})
      },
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
      ListDrafts: () => ok({
        drafts: browser.atlas.recoverDraft ? [{
          draft: { id: 'draft', path: '00 Главная.md', text: '# Учебная база\n\nТекст из черновика', editSeq: 2, baseRevision: revision },
          disk: readFile().value, status: 'ready',
        }] : [],
        uncertain: [], unreadable: 0,
      }),
      ListDir: () => ok({ items: [
        { id: 'note', path: '00 Главная.md', name: '00 Главная.md', kind: 'note', readOnly: false },
        { id: 'other', path: 'Другая.md', name: 'Другая.md', kind: 'note', readOnly: true },
      ], nextCursor: '', skipped: 0 }),
      PutDraft: request => {
        browser.atlas.drafts.push(String(request?.text))
        return ok({})
      },
      ReadFile: readFile,
      RefreshFile: readFile,
      ImportImage: () => ok({ attachment: { link: '98%20Вложения/Контур.png' } }),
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
      ResolveDocumentLink: async request => {
        const target = String(request?.target)
        browser.atlas.links.push(target)
        while (browser.atlas.holdLink) await new Promise(resolve => setTimeout(resolve, 20))
        const candidate = { node: { id: 'note', kind: 'note', path: '00 Главная.md' }, line: 3, revision }
        if (target === 'Цель#Раздел') return ok({ state: 'resolved', candidates: [candidate] })
        if (target === 'Выбор') return ok({ state: 'ambiguous', candidates: [
          candidate, { node: { id: 'other', kind: 'note', path: 'Другая.md' }, line: 0, revision: 'r2' },
        ] })
        return ok({ state: 'missing', candidates: [] })
      },
      Backlinks: () => ok({
        properties: { tags: ['calendar'], status: 'Принято' }, revision,
        headings: [{ title: 'Учебная база', line: 1, level: 1 }],
        backlinks: [{ fileId: 'note', path: '00 Главная.md', revision, line: 3, label: 'Обратная ссылка',
          target: 'Главная', relation: 'wiki', state: 'resolved', snippet: '', wiki: true }],
        problems: [{ path: '00 Главная.md', target: 'Пропущенная цель', line: 3, state: 'missing' }],
        outgoing: [{ path: '00 Главная.md', target: 'Пропущенная цель', line: 3, state: 'missing',
          label: '', revision, relation: 'wiki', snippet: '', wiki: true }],
        tags: ['calendar'], incomingCursor: '', outgoingCursor: '', generation: 1, partial: false,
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
  }, initialText)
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

test('live preview preserves selection and undo while switching modes and tabs', async ({ page }) => {
  await setup(page)
  const live = page.getByRole('button', { name: 'Живой предпросмотр', exact: true })
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await live.press('Enter')
  await expect(editor).toBeFocused()
  await editor.press('Control+End')
  await page.keyboard.insertText('Правки')
  await editor.press('Shift+Home')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(source).toBeFocused()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await page.getByRole('button', { name: 'Другая.md', exact: true }).click()
  await expect(live).toHaveCount(0)
  await page.locator('.tabs').getByRole('button', { name: /^00 Главная\.md/ }).click()
  await live.click()
  await expect(editor).toBeFocused()
  await page.keyboard.insertText('Замена')
  await expect(editor).toContainText('Замена')
  await expect(editor).not.toContainText('Правки')
  await editor.press('Control+z')
  await expect(editor).toContainText('Правки')
  await editor.press('Control+y')
  await expect(editor).toContainText('Замена')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
})

test('reopening a workspace restores live preview', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })).toBeVisible()
})

test('live preview reveals formatting, the table source and current YAML properties', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await setup(page, '---\nkind: pattern\naliases: [DLQ, Очередь]\n---\n# Учебная база\n\n> [!note] Задача\n> **Текст**\n\n| Ключ | Значение |\n| --- | --- |\n| a | b |\n\nВвод 🌿')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  await expect(page.locator('.live-heading')).toHaveText('Учебная база')
  await expect(page.locator('.live-callout-title')).toHaveText('Задача')
  await expect(page.locator('.live-strong')).toHaveText('Текст')
  await page.getByRole('cell', { name: 'a', exact: true }).click()
  await expect(page.locator('.cm-activeLine')).toHaveText('| a | b |')
  await expect(page.getByRole('table')).toHaveCount(0)
  await editor.press('Control+End')
  await expect(page.getByRole('table')).toBeVisible()
  await editor.press('Control+Shift+Home')
  await expect(page.getByRole('table')).toHaveCount(0)
  await editor.press('Control+c')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toContain('| --- | --- |')
  await editor.press('Control+End')

  await expect(page.getByText('DLQ, Очередь', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Править YAML' }).click()
  await expect(page.locator('.cm-activeLine')).toHaveText('---')
  await editor.press('ArrowDown')
  await editor.press('End')
  await page.keyboard.insertText('-draft')
  await editor.press('Control+End')
  await expect(page.getByText('pattern-draft', { exact: true })).toBeVisible()
  await editor.press('Backspace')
  await expect(page.locator('.cm-activeLine')).toHaveText('Ввод ')
  await editor.press('Control+z')
  await expect(page.locator('.cm-activeLine')).toHaveText('Ввод 🌿')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
})

test('live preview keeps invalid YAML and untrusted markup inert', async ({ page }) => {
  const requests: string[] = []
  await page.route('https://example.test/**', route => {
    requests.push(route.request().url())
    return route.abort()
  })
  await setup(page, '---\nkind: [unclosed\n---\n# Учебная база\n\n![Внешняя](https://example.test/file.png)\n\n<img src="https://example.test/inline.png">\n\nВвод')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await expect(page.getByText('Ошибка или неподдерживаемая конструкция в заголовке YAML.')).toBeVisible()
  await expect(editor).toContainText('kind: [unclosed')
  await editor.press('Control+End')
  await page.keyboard.insertText(' готов')
  await expect(editor).toContainText('Ввод готов')
  await expect(editor.locator('img[src]')).toHaveCount(0)
  expect(requests).toEqual([])
})

test('live preview preserves composed text while formatting the surrounding lines', async ({ page, context }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  const cdp = await context.newCDPSession(page)
  await cdp.send('Input.imeSetComposition', { text: 'に', selectionStart: 1, selectionEnd: 1 })
  await cdp.send('Input.imeSetComposition', { text: '日本', selectionStart: 2, selectionEnd: 2 })
  await cdp.send('Input.insertText', { text: '日本' })
  await expect(page.locator('.cm-activeLine')).toHaveText('日本')
  await expect(page.locator('.live-heading')).toHaveText('Учебная база')
})

test('live preview distinguishes editing a link from following it', async ({ page }) => {
  await setup(page, '# Учебная база\n\n## Раздел\n\n[[Цель#Раздел|Перейти]] [[Выбор|Варианты]] [[Нет|Отсутствует]]\n\nИтог')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  const link = page.locator('.live-document-link').getByText('Перейти', { exact: true })
  await link.click()
  await expect(page.locator('.cm-activeLine')).toContainText('[[Цель#Раздел|Перейти]]')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.links)).toEqual([])
  await editor.press('Control+Enter')
  await expect(page.locator('.cm-activeLine')).toHaveText('## Раздел')
  await page.locator('.live-document-link').getByText('Варианты', { exact: true }).click({ modifiers: ['Control'] })
  await expect(page.getByRole('region', { name: 'Цели ссылки' })).toContainText('Другая.md')
  await page.getByRole('button', { name: 'Отмена', exact: true }).click()
  await page.locator('.live-document-link').getByText('Отсутствует', { exact: true }).click({ modifiers: ['Control'] })
  await expect(page.getByText('Цель ссылки отсутствует.')).toBeVisible()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLink = true })
  await link.click({ modifiers: ['Control'] })
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.links.length)).toBe(4)
  await page.getByRole('navigation', { name: 'Файлы базы' }).getByRole('button', { name: 'Другая.md' }).click()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLink = false })
  await expect(page.locator('.active-tab')).toContainText('Другая.md')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.opens)).toEqual([3])
})

test('live preview inserts an image link as one undoable edit', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  await page.keyboard.insertText('Подпись ')
  await page.getByRole('button', { name: 'Вставить изображение' }).click()
  await page.getByRole('button', { name: 'Выбрать файл' }).click()
  const image = '![Изображение](98%20Вложения/Контур.png)'
  await expect(editor).toContainText(image)
  await editor.press('Control+z')
  await expect(editor).not.toContainText(image)
  await expect(editor).toContainText('Подпись ')
  await editor.press('Control+y')
  await expect(editor).toContainText(image)
})

test('restoring a draft keeps the active live preview mode', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.recoverDraft = true })
  await page.getByRole('button', { name: 'Восстановление' }).click()
  await page.getByRole('button', { name: 'Восстановить в редакторе' }).click()
  await expect(page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })).toContainText('Текст из черновика')
  await expect(page.getByText('Есть правки', { exact: true })).toBeVisible()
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
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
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
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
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
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Поиск', exact: true }).click()
  const search = page.getByRole('textbox', { name: 'Запрос поиска' })
  await expect(search).toBeFocused()
  await search.fill('tag:calendar заметка')
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.queries)).toContain('tag:calendar заметка')
  await expect(page.locator('.search-result mark')).toHaveText('заметка')
  await search.press('ArrowDown')
  await search.press('Enter')
  await expect(page.getByRole('dialog')).not.toBeVisible()
  await expect(page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })).toBeFocused()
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
