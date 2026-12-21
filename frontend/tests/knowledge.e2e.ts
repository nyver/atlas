import { expect, test, type Page } from '@playwright/test'
import { documentCommand, overviewCommand, projectCommand, setDocumentMode } from './menuHelpers'

type Mock = {
  graph: string
  generation: number
  session: number
  tags: string
  calls: { method: string; args: Record<string, unknown> }[]
}

async function setup(page: Page, fts5 = true) {
  await page.addInitScript(fts5 => {
    const target = window as unknown as {
      knowledge: Mock
      go: { app: { App: Record<string, (req: Record<string, unknown>) => unknown> } }
    }
    const mock: Mock = { graph: fts5 ? 'limited' : 'failure', generation: 1, session: 0, tags: 'ready', calls: [] }
    target.knowledge = mock
    const ok = (value: unknown) => ({ ok: true, value })
    const refused = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: true } })
    const note = { id: 'one', path: 'Первая/Запись.md', kind: 'note', name: 'Запись.md' }
    const other = { id: 'two', path: 'Вторая/Запись.md', kind: 'note', name: 'Запись.md' }
    const folder = { id: 'first', path: 'Первая', name: 'Первая', kind: 'directory' }
    const layout = { tabs: [], missing: [], activeId: '', sidebarWidth: 280 }
    let text = '---\ntags: [kafka]\n---\n# Запись\n## Раздел\n## Раздел\n[[Цель]]\n[[Выбор]]\n[[Без секции#Нет]]\n[Адрес](https://example.test)\n'
    const data = (id: string) => ({
      fileId: id, path: (id === 'one' ? note : other).path, readOnly: false, revision: 'r' + mock.generation,
      eol: 'LF', finalNewline: true, bom: false, text: id === 'one' ? text : '# Запись\n## Цель\n[[Запись]]\n',
    })
    const link = (id: string, line: number, label: string, raw: string, state: string, wiki = true) => ({
      fileId: id, path: data(id).path, revision: 'r' + mock.generation, line, label, target: raw, state,
      relation: wiki ? 'wiki' : 'markdown', snippet: '', wiki,
    })
    const methods: typeof target.go.app.App = {
      ChooseVault: () => ok({ session: {
        sessionId: 'session' + ++mock.session, vaultId: 'fixture', rootId: 'root', initialFileId: 'one',
        name: 'Учебная база', fts5, layout,
      } }),
      RecentProfiles: () => ok([]),
      ReadFile: req => ok(data(String(req.fileId))),
      RefreshFile: req => ok(data(String(req.fileId))),
      ListDir: req => ok({ items: req.dirId === 'first' ? [note] : [folder, other], nextCursor: '', skipped: 0 }),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      OperationsJournal: () => ok([]),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      SaveFile: req => {
        text = String(req.text)
        mock.generation++
        return ok({ fileId: 'one', revision: 'r' + mock.generation, editSeq: req.editSeq, indexState: 'pendingRescan' })
      },
      JobStatus: () => ok({ jobId: 'index', available: true, state: 'ready', running: false, partial: false, code: '',
        generation: mock.generation, seq: mock.generation, scanned: 2, indexed: 2, skipped: 0, failed: 0 }),
      CancelOverview: () => ok({}),
      KnowledgeGraph: async req => {
        const mode = mock.graph
        if (mode === 'hold') await new Promise(resolve => setTimeout(resolve, 600))
        if (mode === 'failure') return refused('INDEX_UNAVAILABLE', 'Индекс недоступен.')
        const nodes = [{ fileId: 'one', title: 'Запись', path: note.path }, { fileId: 'two', title: 'Запись', path: other.path }]
        const scoped = req.scopeId === 'first'
        return ok({
          generation: mock.generation, partial: false, limited: mode === 'limited' && !scoped,
          nodes: mode === 'empty' ? [] : scoped ? nodes.slice(0, 1) : nodes,
          edges: scoped || mode === 'empty' ? [] : [{ fromId: 'one', toId: 'two' }],
        })
      },
      TagCloud: req => !fts5 ? refused('INDEX_UNAVAILABLE', 'Индекс недоступен.') : ok({
        generation: mock.generation, partial: false,
        items: mock.tags === 'empty' ? [] : req.cursor ? [{ key: 'other', documents: 1 }] :
          [{ key: 'kafka', documents: 2 }, { key: 'kafka/client', documents: 1 }],
        nextCursor: mock.tags === 'empty' || req.cursor ? '' : 'next',
      }),
      Search: req => ok({
        requestId: req.requestId, generation: mock.generation, partial: false, nextCursor: '',
        items: req.exactTag === 'kafka' ? [{
          fileId: 'one', title: 'Запись', path: note.path, revision: 'r' + mock.generation, line: 4, heading: '',
          totalMatchingSections: 1, snippet: '', highlights: [],
        }] : [],
      }),
      Backlinks: req => {
        if (!fts5) return refused('INDEX_UNAVAILABLE', 'Индекс недоступен.')
        const id = String(req.fileId)
        return ok({
          generation: mock.generation, partial: false, revision: 'r' + mock.generation, properties: {},
          tags: id === 'one' ? ['kafka'] : [],
          headings: id === 'one' ? [{ title: 'Запись', level: 1, line: 4 },
            { title: 'Раздел', level: 2, line: 5 }, { title: 'Раздел', level: 2, line: 6 },
            ...(mock.generation > 1 ? [{ title: 'Новый', level: 2, line: 11 }] : [])] : [{ title: 'Запись', level: 1, line: 1 }],
          backlinks: id === 'one' ? [link('two', 3, 'Из другой', 'Запись', 'resolved')] : [],
          outgoing: id === 'one' ? [link('one', 7, 'Цель', 'Цель', 'resolved'),
            link('one', 8, 'Выбор', 'Выбор', 'ambiguous'),
            link('one', 9, 'Без секции', 'Без секции#Нет', 'missing_anchor'),
            link('one', 10, 'Адрес', 'https://example.test', 'blocked', false)] : [],
          problems: [], incomingCursor: '', outgoingCursor: id === 'one' ? 'out-next' : '',
        })
      },
      NoteLinksPage: () => ok({ generation: mock.generation, partial: false, revision: 'r' + mock.generation,
        nextCursor: '', items: [link('one', 10, 'Отсутствует', 'Missing', 'missing')] }),
      ResolveDocumentLink: req => {
        const candidate = { node: other, line: 2, revision: 'r' + mock.generation }
        if (req.target === 'Выбор') return ok({ state: 'ambiguous', candidates: [
          candidate, { node: note, line: 0, revision: 'r' + mock.generation },
        ] })
        if (req.target === 'Без секции#Нет') return ok({ state: 'missing_anchor', candidates: [{ ...candidate, line: 0 }] })
        return ok({ state: 'resolved', candidates: [candidate] })
      },
      OpenIndexed: req => ok({ node: req.fileId === 'one' ? note : other, changed: false, line: req.line }),
    }
    target.go = { app: { App: Object.fromEntries(Object.entries(methods).map(([method, handler]) => [method, async (args = {}) => {
      mock.calls.push({ method, args })
      return handler(args)
    }])) } }
  }, fts5)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('button', { name: 'Проект', exact: true })).toBeVisible()
}

async function graphMode(page: Page, mode: string) {
  await page.evaluate(value => {
    (window as unknown as { knowledge: Mock }).knowledge.graph = value
  }, mode)
}

test('graph shows directed links, filters its scope and opens an exact path by keyboard', async ({ page }) => {
  const overviewTrigger = page.getByRole('button', { name: 'Обзор', exact: true })
  await setup(page)
  await overviewCommand(page, 'Граф связей')
  const graph = page.getByRole('region', { name: 'Граф связей' })
  await expect(graph.getByText('Показана часть графа.', { exact: false })).toBeVisible()
  await expect(graph.getByRole('button', { name: /Первая\/Запись\.md.*0 вход.*1 исход/ })).toBeVisible()
  await expect(graph.getByRole('button', { name: /Вторая\/Запись\.md.*1 вход.*0 исход/ })).toBeVisible()
  await graph.getByRole('button', { name: 'Увеличить' }).click()
  await graph.getByRole('button', { name: 'Вписать' }).click()
  await graph.getByLabel('Область').selectOption('first')
  await expect(graph.getByRole('button', { name: /Вторая\/Запись/ })).toHaveCount(0)
  await expect(graph.getByRole('button', { name: /Первая\/Запись/ })).toBeVisible()
  await graph.locator('canvas').click()
  await expect(page.locator('.document-path')).toHaveText('Первая/Запись.md')
  await overviewCommand(page, 'Граф связей')
  await graph.getByRole('button', { name: 'Закрыть граф' }).click()
  await expect(overviewTrigger).toBeFocused()
  await overviewTrigger.press('Enter')
  await page.getByRole('menuitemradio', { name: 'Граф связей', exact: true }).press('Enter')
  const reopened = page.getByRole('region', { name: 'Граф связей' })
  await expect(reopened).toBeVisible()
  await reopened.getByRole('button', { name: /Вторая\/Запись/ }).press('Enter')
  await expect(page.locator('.document-path')).toHaveText('Вторая/Запись.md')
})

test('graph retries failures and discards a late answer from the previous workspace', async ({ page }) => {
  await setup(page)
  await graphMode(page, 'failure')
  await overviewCommand(page, 'Граф связей')
  await expect(page.getByRole('alert')).toContainText('Индекс недоступен.')
  await graphMode(page, 'empty')
  await page.getByRole('button', { name: 'Повторить' }).click()
  await expect(page.getByText('В этой области нет индексированных документов.')).toBeVisible()
  await page.getByRole('button', { name: 'Закрыть граф' }).click()
  await graphMode(page, 'hold')
  await overviewCommand(page, 'Граф связей')
  await expect(page.getByText('Загрузка графа…')).toBeVisible()
  await projectCommand(page, 'Открыть папку')
  await expect(page.getByRole('region', { name: 'Граф связей' })).toHaveCount(0)
  await graphMode(page, 'empty')
  await overviewCommand(page, 'Граф связей')
  await expect(page.getByText('В этой области нет индексированных документов.')).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as { knowledge: Mock }).knowledge.calls.some(
    call => call.method === 'CancelOverview' && call.args.sessionId === 'session1',
  ))).toBe(true)
})

test('overview and note details explain an unavailable index', async ({ page }) => {
  await setup(page, false)
  await overviewCommand(page, 'Граф связей')
  await expect(page.getByRole('region', { name: 'Граф связей' }).getByRole('alert')).toContainText('Индекс недоступен.')
  await overviewCommand(page, 'Облако тегов')
  await expect(page.getByRole('region', { name: 'Облако тегов' }).getByRole('alert')).toContainText('Индекс недоступен.')
  await page.getByRole('button', { name: 'Закрыть облако' }).click()
  await expect(page.getByRole('button', { name: 'Обзор', exact: true })).toBeFocused()
  await documentCommand(page, 'Сведения')
  const panel = page.getByRole('complementary', { name: 'Сведения о документе' })
  await expect(panel.getByRole('alert')).toContainText('Индекс недоступен.')
  await panel.getByRole('button', { name: 'Повторить' }).click()
  await expect(panel.getByRole('alert')).toContainText('Индекс недоступен.')
})

test('tag cloud shows document frequency, paginates and opens exact-tag search from both views', async ({ page }) => {
  await setup(page)
  await overviewCommand(page, 'Облако тегов')
  const cloud = page.getByRole('region', { name: 'Облако тегов' })
  const tag = cloud.getByRole('button', { name: '#kafka 2', exact: true })
  const subtag = cloud.getByRole('button', { name: '#kafka/client 1', exact: true })
  await expect(tag).toBeVisible()
  await expect(subtag).toBeVisible()
  expect(parseFloat(await tag.evaluate(element => getComputedStyle(element).fontSize)))
    .toBeGreaterThan(parseFloat(await subtag.evaluate(element => getComputedStyle(element).fontSize)))
  await cloud.getByRole('button', { name: 'Показать ещё теги' }).click()
  await expect(cloud.getByRole('button', { name: '#other 1' })).toBeVisible()
  await tag.press('Enter')
  const dialog = page.getByRole('dialog', { name: 'Поиск по базе' })
  await expect(dialog.getByText('#kafka', { exact: true })).toBeVisible()
  await expect(dialog.getByRole('button', { name: /Первая\/Запись/ })).toBeVisible()
  await dialog.getByRole('button', { name: 'Закрыть поиск' }).click()
  await expect(tag).toBeFocused()
  await page.evaluate(() => {
    const mock = (window as unknown as { knowledge: Mock }).knowledge
    mock.generation++
    mock.tags = 'empty'
  })
  await expect(cloud.getByText('В базе нет тегов.')).toBeVisible({ timeout: 8000 })
  await cloud.getByRole('button', { name: 'Закрыть облако' }).click()
  await documentCommand(page, 'Сведения')
  const panel = page.getByRole('complementary', { name: 'Сведения о документе' })
  await panel.getByRole('button', { name: 'kafka', exact: true }).click()
  await expect(dialog.getByText('#kafka', { exact: true })).toBeVisible()
  await dialog.getByRole('button', { name: /Первая\/Запись/ }).click()
  const calls = await page.evaluate(() => (window as unknown as { knowledge: Mock }).knowledge.calls)
  expect(calls.some(call => call.method === 'Search' && call.args.exactTag === 'kafka' && call.args.scopeId === '')).toBe(true)
  expect(calls.some(call => call.method === 'OpenIndexed' && call.args.exactTag === 'kafka')).toBe(true)
})

test('document details follow both link directions, preserve draft and navigate distinct outline lines', async ({ page }) => {
  await setup(page)
  await documentCommand(page, 'Сведения')
  const panel = page.getByRole('complementary', { name: 'Сведения о документе' })
  const heading = panel.getByRole('button', { name: 'Раздел', exact: true })
  await expect(heading).toHaveCount(2)
  await expect(panel.locator('.outline-tree .outline-tree button')).toHaveCount(2)
  await heading.nth(1).click()
  await expect(page.locator('.cm-activeLine')).toContainText('## Раздел')
  const calls = () => page.evaluate(() => (window as unknown as { knowledge: Mock }).knowledge.calls)
  expect((await calls()).some(call => call.method === 'OpenIndexed' && call.args.line === 6)).toBe(true)
  await panel.getByRole('button', { name: 'Ещё исходящие ссылки' }).click()
  await expect(panel.getByText('Цель отсутствует', { exact: true })).toBeVisible()
  await expect(panel.getByText('Внешний адрес', { exact: true })).toBeVisible()
  await expect(panel.getByRole('button', { name: 'Адрес', exact: true })).toHaveCount(0)
  await panel.getByRole('button', { name: 'Без секции', exact: true }).click()
  await expect(page.getByText('Раздел отсутствует. Открыта заметка.')).toBeVisible()
  await expect(page.locator('.document-path')).toHaveText('Вторая/Запись.md')
  await page.locator('.tabs button[title="Первая/Запись.md"]').click()
  await panel.getByRole('button', { name: 'Выбор', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Цели ссылки' })).toBeVisible()
  await page.getByRole('region', { name: 'Цели ссылки' }).getByRole('button', { name: 'Отмена', exact: true }).click()
  await panel.getByRole('button', { name: 'Вторая/Запись.md · 3' }).click()
  await expect(page.locator('.document-path')).toHaveText('Вторая/Запись.md')
  await page.locator('.tabs button[title="Первая/Запись.md"]').click()
  await panel.getByRole('button', { name: 'Цель', exact: true }).click()
  await expect(page.locator('.document-path')).toHaveText('Вторая/Запись.md')
  await page.locator('.tabs button[title="Первая/Запись.md"]').click()
  await setDocumentMode(page, 'Правка')
  await page.getByRole('textbox', { name: 'Исходник заметки' }).press('Control+End')
  await page.keyboard.insertText('## Новый\n')
  await expect(panel.getByText('Сведения относятся к сохранённой версии.', { exact: false })).toBeVisible()
  await expect(heading.first()).toBeDisabled()
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(panel.getByRole('button', { name: 'Новый', exact: true })).toBeVisible({ timeout: 8000 })
  await panel.getByRole('button', { name: 'Закрыть сведения' }).click()
  await expect(panel).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Документ', exact: true })).toBeFocused()
})
