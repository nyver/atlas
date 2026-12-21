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
    holdLayout?: boolean
    layoutStarted?: boolean
  }
}

async function setup(page: Page, initialText = '# Учебная база\n\nЛокальная заметка.\n', autoSave = false) {
  await page.addInitScript(({ initial, autoSave }) => {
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
      AutoSaveSettings: () => ok({ enabled: autoSave, delaySeconds: 2 }),
      ChooseVault: () => browser.atlas.cancelled ? ok({ cancelled: true }) : ok({ session, cancelled: false }),
      RecentProfiles: () => ok(cleanup === 2 ? [] : [{
        vaultId: 'vault', name: 'Учебная база', lastOpened: '2026-12-16T00:00:00Z', forgetPending: cleanup === 1,
      }]),
      CloseVault: () => ok({}),
      SaveLayout: async request => {
        browser.atlas.layoutStarted = true
        while (browser.atlas.holdLayout) await new Promise(resolve => setTimeout(resolve, 20))
        Object.assign(session.layout, request?.layout)
        return ok({})
      },
      OperationsJournal: () => ok([]),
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
      RestoreDraft: () => ok({
        draft: { id: 'draft', path: '00 Главная.md', text: '# Учебная база\n\nТекст из черновика', editSeq: 2, baseRevision: revision },
        disk: readFile().value, status: browser.atlas.external ? 'conflict' : 'restore',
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
  }, { initial: initialText, autoSave })
  await page.goto('/')
  await expect(page.getByRole('button', { name: 'Учебная база', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Учебная база' })).toBeVisible()
}

test('closing a vault pauses autosave until cancel or discard', async ({ page }) => {
  await page.clock.install()
  await setup(page, undefined, true)
  await page.evaluate(() => {
    const browser = window as unknown as MockWindow
    browser.atlas.finished = true
  })
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  const modal = page.getByRole('dialog')
  const saves = () => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length)
  for (const discard of [false, true]) {
    await source.press('End')
    await page.keyboard.insertText('Правки перед закрытием')
    await page.getByRole('button', { name: 'Закрыть базу' }).click()
    await expect(modal.getByRole('heading', { name: 'Несохранённые вкладки' })).toBeVisible()
    await page.clock.fastForward(3000)
    expect(await saves()).toBe(discard ? 1 : 0)
    await modal.getByRole('button', { name: discard ? 'Отбросить выбранные' : 'Отмена' }).click()
    await expect(modal).toBeHidden()
    await page.clock.fastForward(3000)
    await expect.poll(saves).toBe(1)
  }
})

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
  await page.getByRole('button', { name: 'Править Markdown' }).click()
  await expect(page.locator('.cm-activeLine')).toHaveText('| Ключ | Значение |')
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

test('highlights code fences and keeps the new app icon local in each document mode', async ({ page }) => {
  const outside: string[] = []
  page.on('request', request => { if (!request.url().startsWith('http://127.0.0.1:4173/')) outside.push(request.url()) })
  const text = '# Учебная база\n\n```java\npublic void main() {\n  int count = 3;\n}\n```\n\n```python\nreturn 3\n```\n\nКонец'
  await setup(page, text)
  const icon = page.locator('img.brand-mark')
  await expect(icon).toBeVisible()
  expect(await icon.evaluate((image: HTMLImageElement) => image.naturalWidth)).toBeGreaterThan(0)
  await expect(page.locator('.code-language')).toHaveText(['Java', 'Python'])
  await expect(page.locator('.code-fence .tok-keyword').first()).toHaveText('public')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await expect(page.locator('.live-code-language')).toHaveText(['Java', 'Python'])
  await page.locator('.cm-content .tok-keyword').filter({ hasText: 'public' }).click()
  await expect(page.locator('.cm-content')).toContainText('```java')
  await page.getByRole('textbox', { name: 'Живой предпросмотр заметки' }).press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['Java', 'Python'])
  await page.locator('.live-code-language').first().click()
  const liveEditor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await liveEditor.press('Home')
  await liveEditor.press('Shift+End')
  await page.keyboard.insertText('```js')
  await liveEditor.press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['JavaScript', 'Python'])
  await liveEditor.press('Control+z')
  await liveEditor.press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['Java', 'Python'])
  await liveEditor.press('Control+y')
  await liveEditor.press('Control+End')
  await expect(page.locator('.live-code-language')).toHaveText(['JavaScript', 'Python'])
  await liveEditor.press('Control+z')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(page.locator('.cm-content .tok-keyword').filter({ hasText: 'public' })).toBeVisible()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  await expect(page.locator('.code-language')).toHaveText(['Java', 'Python'])
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
  expect(outside).toEqual([])
})

test('edits cells and rows and columns, and saves the active cell with Ctrl+S', async ({ page }) => {
  await setup(page, '# Учебная база\n\n| Вход | Значение |\n| --- | :---: |\n| A · 3 | Принять 3 |\n| B · 5 | Принять 5 |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await expect(page.getByRole('table')).toBeVisible()
  await page.getByRole('button', { name: 'A · 3', exact: true }).click()
  const edit = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await expect(edit).toBeFocused()
  await edit.fill('A | 4')
  await edit.press('Tab')
  await expect(page.getByRole('textbox', { name: 'Правка ячейки 2, 2' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Действия строки 1', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Дублировать строку', exact: true }).click()
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toHaveCount(2)
  await expect(page.getByRole('button', { name: 'A | 4', exact: true }).last()).toBeFocused()
  await page.keyboard.press('Control+z')
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toHaveCount(1)
  await page.keyboard.press('Control+y')
  await expect(page.getByRole('button', { name: 'A | 4', exact: true })).toHaveCount(2)
  await page.getByRole('button', { name: 'Действия столбца 2', exact: true }).click()
  await page.getByRole('menuitem', { name: 'Добавить столбец справа', exact: true }).click()
  await expect(page.getByRole('columnheader')).toHaveCount(3)
  await page.getByRole('button', { name: 'Вход', exact: true }).click()
  const header = page.getByRole('textbox', { name: 'Правка ячейки 1, 1' })
  await header.fill('Источник')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.finished = true })
  await header.dispatchEvent('keydown', { bubbles: true, cancelable: true, ctrlKey: true, code: 'Unidentified', key: 's' })
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length)).toBe(1)
  const saved = await page.evaluate(() => (window as unknown as MockWindow).atlas.saves[0])
  expect(saved).toContain('| Источник | Значение |  |')
  expect(saved.match(/A \\\| 4/g)).toHaveLength(2)
  expect(saved).toContain('\n\nКонец')
  await expect(page.getByRole('button', { name: 'Источник', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Править Markdown' }).click()
  await expect(page.getByRole('table')).toHaveCount(0)
  await expect(page.locator('.cm-content')).toContainText('A \\| 4')
  await page.getByRole('button', { name: 'Закрыть 00 Главная.md' }).click()
  await page.getByRole('button', { name: '00 Главная.md', exact: true }).click()
  await expect(page.locator('.document table')).toContainText('Источник')
  await expect(page.locator('.document table')).toContainText('A | 4')
})

test('creates a table and retains rejected input until corrected or cancelled', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Вставить таблицу', exact: true }).click()
  await expect(page.getByRole('table')).toBeVisible()
  await expect(page.getByRole('columnheader')).toHaveCount(2)
  await page.getByRole('button', { name: 'Пустая ячейка 2, 1', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await input.fill('Первая\nВторая')
  await input.press('Enter')
  await expect(page.getByRole('alert')).toContainText('Значение нельзя сохранить')
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await expect(input).toHaveValue('Первая\nВторая')
  await input.fill('Исправлено')
  await input.press('Enter')
  await expect(page.getByRole('button', { name: 'Исправлено', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Чтение', exact: true }).click()
  await expect(page.locator('.document table')).toContainText('Исправлено')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Исправлено', exact: true })).toBeVisible()
})

test('preserves pending table input across disk conflicts, drafts and failed saves', async ({ page }) => {
  const original = '# Учебная база\n\n| Вход | Значение |\n| --- | --- |\n| A | B |\n\nКонец'
  await setup(page, original)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'A', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await input.fill('Новое значение')
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeEnabled()
  await page.evaluate(text => {
    (window as unknown as MockWindow).atlas.external = text
    window.dispatchEvent(new Event('focus'))
  }, original.replace('Конец', 'Новая версия на диске'))
  await expect(page.getByRole('region', { name: 'Конфликт версий' })).toBeVisible()
  await expect(input).toHaveValue('Новое значение')
  await page.getByRole('button', { name: 'Продолжить с моими правками' }).click()
  await expect(page.getByRole('button', { name: 'Новое значение' })).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.drafts)).toContain(original.replace('| A | B |', '| Новое значение | B |'))
  await page.evaluate(() => {
    const mock = (window as unknown as MockWindow).atlas
    mock.finished = true
    mock.failSave = true
  })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Запись запрещена.')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Новое значение' })).toBeVisible()
  await page.getByRole('button', { name: 'Другая.md', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Вставить таблицу' })).toHaveCount(0)
  await page.locator('.tabs').getByRole('button', { name: /^00 Главная\.md/ }).click()
  await expect(page.getByRole('button', { name: 'Новое значение' })).toBeVisible()
})

test('supports row and column context menus and keeps the table usable at a narrow width', async ({ page }) => {
  await page.setViewportSize({ width: 900, height: 720 })
  await setup(page, '# Учебная база\n\n| A | B | C |\n| --- | --- | --- |\n| First | 1 | x |\n| Second | 2 | y |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'First', exact: true }).click({ button: 'right' })
  await expect(page.getByRole('menuitem', { name: 'Переместить строку вверх' })).toBeDisabled()
  await page.getByRole('menuitem', { name: 'Переместить строку вниз' }).click()
  await expect(page.locator('.live-table tbody tr').first()).toContainText('Second')
  await page.getByRole('button', { name: 'First', exact: true }).press('Shift+F10')
  await page.getByRole('menuitem', { name: 'Добавить строку сверху' }).click()
  await expect(page.locator('.live-table tbody tr')).toHaveCount(3)
  await page.getByRole('button', { name: 'Действия строки 2' }).click()
  await page.getByRole('menuitem', { name: 'Удалить строку' }).click()
  await expect(page.locator('.live-table tbody tr')).toHaveCount(2)
  await page.getByRole('button', { name: 'Действия столбца 2' }).click()
  await page.getByRole('menuitem', { name: 'Выровнять по центру' }).click()
  await expect(page.getByRole('columnheader').nth(1)).toHaveCSS('text-align', 'center')
  await page.getByRole('button', { name: 'Действия столбца 2' }).click()
  await page.getByRole('menuitem', { name: 'Переместить столбец влево' }).click()
  await expect(page.getByRole('columnheader').first()).toContainText('B')
  await page.getByRole('button', { name: 'Действия столбца 1' }).click()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: 'Действия столбца 1' })).toBeFocused()
  await expect(page.getByRole('button', { name: 'Вставить таблицу' })).toBeInViewport()
})

test('preserves composed input and confirms the current cell before a table command', async ({ page, context }) => {
  await setup(page, '# Учебная база\n\n| A | B |\n| --- | --- |\n| x | y |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'x', exact: true }).click()
  const input = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await input.press('Control+a')
  const cdp = await context.newCDPSession(page)
  await cdp.send('Input.imeSetComposition', { text: 'に', selectionStart: 1, selectionEnd: 1 })
  await cdp.send('Input.imeSetComposition', { text: '日本', selectionStart: 2, selectionEnd: 2 })
  await cdp.send('Input.insertText', { text: '日本🌿' })
  await expect(input).toHaveValue('日本🌿')
  await page.getByRole('button', { name: 'Действия строки 1' }).click()
  await page.getByRole('menuitem', { name: 'Дублировать строку' }).click()
  await expect(page.getByRole('button', { name: '日本🌿', exact: true })).toHaveCount(2)
  await page.getByRole('button', { name: '日本🌿', exact: true }).first().click()
  await page.getByRole('textbox', { name: 'Правка ячейки 2, 1' }).fill('Сохранить при смене вкладки')
  await page.getByRole('button', { name: 'Другая.md', exact: true }).click()
  await page.locator('.tabs').getByRole('button', { name: /^00 Главная\.md/ }).click()
  await expect(page.getByRole('button', { name: 'Сохранить при смене вкладки' })).toBeVisible()
})

test('all table menu commands work through pointer and keyboard and undo in one step', async ({ page }) => {
  await setup(page, '# Учебная база\n\n| A | B | C |\n| --- | :---: | --- |\n| Первый | 1 | x |\n| Второй | 2 | y |\n| Третий | 3 | z |\n\nКонец')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const grid = page.locator('.live-table table')
  const snapshot = () => grid.evaluate(table => Array.from(table.querySelectorAll('tr'), row =>
    Array.from(row.querySelectorAll('th,td'), cell => [cell.querySelector('.table-cell-value')?.textContent, (cell as HTMLElement).style.textAlign])))
  const original = await snapshot()
  const actions = [
    ['Действия строки 2', 'Добавить строку сверху'], ['Действия строки 2', 'Добавить строку снизу'],
    ['Действия строки 2', 'Переместить строку вверх'], ['Действия строки 2', 'Переместить строку вниз'],
    ['Действия строки 2', 'Дублировать строку'], ['Действия строки 2', 'Удалить строку'],
    ['Действия столбца 2', 'Добавить столбец слева'], ['Действия столбца 2', 'Добавить столбец справа'],
    ['Действия столбца 2', 'Переместить столбец влево'], ['Действия столбца 2', 'Переместить столбец вправо'],
    ['Действия столбца 2', 'Дублировать столбец'], ['Действия столбца 2', 'Удалить столбец'],
    ['Действия столбца 2', 'Выровнять по левому краю'], ['Действия столбца 1', 'Выровнять по центру'],
    ['Действия столбца 2', 'Выровнять по правому краю'], ['Действия столбца 2', 'Сбросить выравнивание'],
  ]
  for (const [trigger, action] of actions) {
    for (const keyboard of [false, true]) {
      const menu = page.getByRole('button', { name: trigger, exact: true })
      if (keyboard) await menu.press('Enter')
      else await menu.click()
      const item = page.getByRole('menuitem', { name: action, exact: true })
      if (keyboard) await item.press('Enter')
      else await item.click()
      await expect.poll(snapshot).not.toEqual(original)
      await expect(page.locator('.table-cell-value:focus')).toHaveCount(1)
      await page.keyboard.press('Control+z')
      await expect.poll(snapshot).toEqual(original)
    }
  }
})

test('discards an obsolete table menu after external refresh and keeps highlighted code inert', async ({ page }) => {
  const outside: string[] = []
  page.on('request', request => { if (!request.url().startsWith('http://127.0.0.1:4173/')) outside.push(request.url()) })
  const original = '# Учебная база\n\n| A | B |\n| --- | --- |\n| x | y |\n\n```html\n<img src="https://example.test/x">\n<script>window.atlasInjected = true</script>\n```\n\nКонец'
  await setup(page, original)
  await expect(page.locator('.document .code-fence')).toContainText('<img src="https://example.test/x">')
  await expect(page.locator('.document .code-fence img')).toHaveCount(0)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'Действия строки 1' }).click()
  await expect(page.getByRole('menu')).toBeVisible()
  await page.evaluate(text => {
    (window as unknown as MockWindow).atlas.external = text
    window.dispatchEvent(new Event('focus'))
  }, original.replace('| x | y |', '| Новая | версия |'))
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Новая', exact: true })).toBeVisible()
  expect(await page.evaluate(() => 'atlasInjected' in window)).toBe(false)
  expect(outside).toEqual([])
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
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
})

test('restoring a draft checks changes made after the recovery list was loaded', async ({ page }) => {
  await setup(page)
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.recoverDraft = true })
  await page.getByRole('button', { name: 'Восстановление' }).click()
  const restore = page.getByRole('button', { name: 'Восстановить в редакторе' })
  await expect(restore).toBeVisible()
  await page.evaluate(() => {
    (window as unknown as MockWindow).atlas.external = 'Внешняя версия'
    window.dispatchEvent(new Event('focus'))
  })
  await expect(page.getByText('Версия на диске изменилась. Заметка обновлена.')).toBeVisible()
  await restore.click()
  await expect(page.getByRole('region', { name: 'Конфликт версий' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled()
  await page.keyboard.press('Control+s')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.saves)).toEqual([])
})

test('closing a workspace blocks edits after the confirmation check', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLayout = true })
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await page.waitForFunction(() => (window as unknown as MockWindow).atlas.layoutStarted)
  await expect(page.locator('.workspace')).toHaveAttribute('inert', '')
  await page.locator('.cm-content').evaluate(element => (element as HTMLElement).focus())
  await page.keyboard.insertText('Правки во время закрытия')
  await expect(page.locator('.cm-content')).not.toContainText('Правки во время закрытия')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdLayout = false })
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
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
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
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
