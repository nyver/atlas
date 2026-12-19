import { expect, test, type Page } from '@playwright/test'

type VisualWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  visual: { jobs: string[]; stopped: string[]; opened: string[]; release: boolean; sessions: number
    requests: Record<string, unknown>[]; saves: string[] }
}

async function open(page: Page, initial?: string) {
  await page.addInitScript(initial => {
    const w = window as unknown as VisualWindow
    w.visual = { jobs: [], stopped: [], opened: [], release: false, sessions: 0, requests: [], saves: [] }
    const ok = (value: unknown) => ({ ok: true, value })
    let text = initial ?? '# Визуализация\n\n![Контур](Контур.svg)\n\n![[Большой.svg|96]]\n\n![Пропал](Нет.svg)\n\n![[Поток.mmd]]\n\n```mermaid\nflowchart LR\nA-->B\n```\n\n```puml\nA -> B\n```\n'
    let revision = 'r1'
    const items = [
      { id: 'note', kind: 'note', name: 'Главная.md', path: 'Главная.md' },
      { id: 'svg', kind: 'image', name: 'Контур.svg', path: 'Контур.svg' },
      { id: 'large', kind: 'image', name: 'Большой.svg', path: 'Большой.svg' },
      { id: 'mermaid', kind: 'source', name: 'Поток.mmd', path: 'Поток.mmd' },
      { id: 'plantuml', kind: 'source', name: 'Схема.puml', path: 'Схема.puml' },
    ]
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII='
    const pick = () => ok({ session: { sessionId: `s${++w.visual.sessions}`, vaultId: 'v', rootId: 'r', name: 'База',
      initialFileId: 'note', fts5: false, layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 } } })
    const read = (req?: Record<string, unknown>) => {
      const node = items.find(item => item.id === req?.fileId)
      return ok({ fileId: node?.id, path: node?.path, text: node?.id === 'plantuml' ? 'Alice -> Bob: Привет\n' : node?.kind === 'source' ? 'flowchart LR\nA-->B\n' : text,
        revision, bom: false, eol: 'LF', readOnly: false, finalNewline: true })
    }
    let mode = 'bundled'
    const renderSettings = () => ok({ java: '', jar: '', graphviz: '', version: '1.2026.10', javaVersion: '21.0.13.1',
      graphvizVersion: '16.1.2', unavailable: false, available: mode === 'bundled', mode, problem: '' })
    w.go = { app: { App: {
      ChooseVault: pick, RecentProfiles: () => ok([]), ListDir: () => ok({ items, nextCursor: '', skipped: 0 }),
      ReadFile: req => { w.visual.opened.push(String(req?.fileId)); return read(req) },
      RefreshFile: read, PutDraft: () => ok({}), DiscardBuffer: () => ok({}), SaveLayout: () => ok({}),
      OperationsJournal: () => ok([]),
      CloseVault: () => ok({}),
      SaveFile: req => {
        text = String(req?.text)
        w.visual.saves.push(text)
        revision += '-saved'
        return ok({ fileId: req?.fileId, revision, editSeq: req?.editSeq, indexState: 'pendingRescan' })
      },
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      ResolveVisual: req => {
        const node = items.find(item => item.path === decodeURIComponent(String(req?.target)))
        return node ? ok(node) : { ok: false, error: { code: 'FILE_MISSING', message: 'Файл или папка больше недоступны.', retryable: true } }
      },
      RenderDiagram: async req => {
        w.visual.requests.push({ ...req })
        const source = String(req?.source)
        w.visual.jobs.push(`${req?.sessionId}:${req?.engine}:${req?.fileId}:${source}`)
        if (source.includes('Задержка') && !source.includes('Ошибка')) {
          while (!w.visual.release) await new Promise(resolve => setTimeout(resolve, 25))
        }
        const response = { jobId: req?.jobId, editSeq: req?.editSeq, sourceHash: req?.sourceHash, line: 0 }
        if (req?.fileId === 'large') return ok({ ...response, diagnostic: { code: 'LIMIT', message: 'Превышен допустимый размер или лимит предпросмотра.', retryable: false } })
        if (source.includes('Ошибка')) return ok({ ...response, line: Number(req?.firstLine || 1) + 2, diagnostic: { code: 'RENDER_SYNTAX', message: 'Проверьте синтаксис схемы.', retryable: false } })
        if (source.includes('Таймаут') && !w.visual.release) return ok({ ...response, diagnostic: { code: 'TIMEOUT', message: 'Таймаут схемы.', retryable: true } })
        if (source.includes('Лимит')) return ok({ ...response, diagnostic: { code: 'LIMIT', message: 'Лимит схемы.', retryable: false } })
        if (source.includes('Комплект') && mode === 'external') return ok({ ...response, diagnostic: { code: 'RENDER_BUNDLE', message: 'Комплект недоступен.', retryable: false } })
        return ok({ ...response, asset: { mime: 'image/png', base64: png, width: 180, height: 80, revision } })
      },
      CancelPreview: req => { w.visual.stopped.push(String(req?.jobId)); return ok({}) },
      RendererSettings: renderSettings,
      SetRendererMode: request => { mode = String(request?.mode); return renderSettings() },
      VerifyRendererTools: renderSettings,
    } } }
  }, initial)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Визуализация' })).toBeVisible()
}

test('T08 shows a Markdown resource, an inaccessible file and an oversized SVG', async ({ page }) => {
  await open(page)
  await expect(page.getByRole('img', { name: 'Контур', exact: true })).toBeVisible()
  await expect(page.getByRole('img', { name: 'Поток.mmd', exact: true })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.opened)).not.toContain('mermaid')
  await expect(page.getByRole('img', { name: 'Схема 1', exact: true })).toBeVisible()
  await expect(page.getByRole('img', { name: 'Схема 2', exact: true })).toBeVisible()
  await expect(page.getByText('Файл или папка больше недоступны.')).toBeVisible()
  await expect(page.getByText('Превышен допустимый размер или лимит предпросмотра.')).toBeVisible()
  await page.getByRole('button', { name: 'Контур.svg', exact: true }).click()
  await expect(page.getByRole('img', { name: 'Контур.svg', exact: true })).toBeVisible()
})

test('T08 debounces edits and keeps dirty text when an obsolete preview finishes', async ({ page }) => {
  await open(page)
  await page.getByRole('button', { name: 'Поток.mmd', exact: true }).click()
  await expect(page.getByRole('img', { name: 'Поток.mmd', exact: true })).toBeVisible()
  const code = page.getByRole('button', { name: 'Код', exact: true })
  await code.focus()
  await page.keyboard.press('Enter')
  await expect(code).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByText('flowchart LR', { exact: false })).toBeVisible()
  await page.getByRole('button', { name: 'Схема', exact: true }).click()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.press('Control+End')
  await page.keyboard.insertText('Задержка')
  await expect(page.getByText('Предпросмотр устарел')).toBeVisible()
  await expect(page.getByText('Построение предпросмотра…')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.jobs.some(job => job.includes('Задержка')))).toBe(false)
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.jobs.some(job => job.includes('Задержка')))).toBe(true)
  await page.keyboard.insertText('\nОшибка')
  await expect(page.getByText('Проверьте синтаксис схемы.')).toBeVisible()
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.release = true })
  await expect(page.getByRole('button', { name: 'Строка 3' })).toBeVisible()
  await expect(editor).toContainText('Ошибка')
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.stopped.length)).toBeGreaterThan(0)
  await page.getByRole('button', { name: 'Строка 3' }).click()
  await expect(editor).toBeFocused()
  const settings = page.getByRole('button', { name: 'Рендереры', exact: true })
  await settings.focus()
  await page.keyboard.press('Enter')
  await expect(page.getByRole('dialog', { name: 'Настройки рендереров' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(settings).toBeFocused()
})

test('T08 drops a pending preview on profile switch', async ({ page }) => {
  await open(page)
  await page.getByRole('button', { name: 'Поток.mmd', exact: true }).click()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  await page.getByRole('textbox', { name: 'Исходник заметки' }).press('Control+End')
  await page.keyboard.insertText('Задержка')
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.jobs.some(job => job.includes('Задержка')))).toBe(true)
  await page.getByRole('button', { name: 'Открыть папку', exact: true }).click()
  await page.getByRole('button', { name: 'Отбросить выбранные' }).click()
  await expect(page.getByRole('heading', { name: 'Визуализация' })).toBeVisible()
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.release = true })
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped.length)).toBeGreaterThan(0)
  await expect(page.getByRole('textbox', { name: 'Исходник заметки' })).toHaveCount(0)
})

const sequence = [
  '# Визуализация', '', '```mermaid', 'sequenceDiagram', '  participant A as Учёт',
  '  participant B as Брокер', '  A->>B: Операция', '```', '', 'Конец',
].join('\n')

async function liveEditor(page: Page) {
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  return page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
}

test('live Mermaid reuses the saved and dirty render path, preserves undo and saves source', async ({ page }) => {
  await open(page, sequence)
  const editor = await liveEditor(page)
  const diagram = editor.getByRole('img', { name: 'Mermaid', exact: true })
  await expect(diagram).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)))
    .toMatchObject({ fileId: 'note', revision: 'r1', dirty: false, firstLine: 4, source: expect.stringContaining('Учёт') })
  await diagram.click()
  await expect(editor).toBeFocused()
  await expect(editor).toContainText('sequenceDiagram')
  await expect(editor).toContainText('```mermaid')
  await editor.press('ArrowDown')
  await editor.press('End')
  for (let i = 0; i < 4; i++) await editor.press('Backspace')
  await page.keyboard.insertText('Заказы')
  await editor.press('Control+End')
  await expect(diagram).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)))
    .toMatchObject({ dirty: true, revision: '', source: expect.stringContaining('Заказы') })
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.saves)).toEqual([])
  await editor.press('Control+z')
  await expect(editor).not.toContainText('Заказы')
  await editor.press('Control+y')
  await expect(editor).toContainText('Заказы')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(page.getByRole('textbox', { name: 'Исходник заметки' })).toContainText('Заказы')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.saves))
    .toEqual([sequence.replace('Учёт', 'Заказы')])
  await page.getByRole('button', { name: 'Закрыть базу', exact: true }).click()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect(page.getByRole('textbox', { name: 'Исходник заметки' })).toContainText('Заказы')
})

test('live PlantUML edits and renders beside Mermaid with the same buffer', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  const text = sequence + '\n\n```puml\nAlice -> Bob: Привет\n```\n\nФинал'
  await open(page, text)
  const editor = await liveEditor(page)
  const plant = editor.getByRole('img', { name: 'PlantUML', exact: true })
  await expect(editor.getByRole('img', { name: 'Mermaid', exact: true })).toBeVisible()
  await expect(plant).toBeVisible()
  await plant.click()
  await expect(editor).toContainText('```puml')
  await expect(editor).toBeFocused()
  await editor.press('End')
  await page.keyboard.insertText(' мир')
  await editor.press('Control+End')
  await expect(plant).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.filter(r => r.engine === 'plantuml').at(-1)))
    .toMatchObject({ dirty: true, source: expect.stringContaining('Привет мир') })
  await editor.press('Control+z')
  await expect(editor).not.toContainText('Привет мир')
  await editor.press('Control+y')
  await expect(editor).toContainText('Привет мир')
  await editor.press('Control+a')
  await editor.press('Control+c')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(text.replace('Привет', 'Привет мир'))
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.saves)).toEqual([text.replace('Привет', 'Привет мир')])
})

test('live PlantUML opens renderer settings and refreshes after changing mode', async ({ page }) => {
  await open(page, '# Визуализация\n\n```plantuml\nAlice -> Bob: Комплект\n```\n\nКонец')
  const editor = await liveEditor(page)
  await expect(editor.getByRole('img', { name: 'PlantUML' })).toBeVisible()
  await page.getByRole('button', { name: 'Рендереры' }).click()
  const dialog = page.getByRole('dialog', { name: 'Настройки рендереров' })
  await expect(dialog.getByText('PlantUML 1.2026.10')).toBeVisible()
  await dialog.getByRole('radio', { name: 'Внешние инструменты' }).check()
  await expect(dialog.getByText('Java', { exact: true })).toBeVisible()
  await dialog.getByRole('button', { name: 'Закрыть' }).click()
  await expect(editor.getByText('Комплект недоступен.')).toBeVisible()
  await editor.getByRole('button', { name: 'Настройки рендереров' }).click()
  await dialog.getByRole('radio', { name: 'Встроенный комплект' }).check()
  await dialog.getByRole('button', { name: 'Закрыть' }).click()
  await expect(editor.getByRole('img', { name: 'PlantUML' })).toBeVisible()
})

test('standalone PlantUML and wiki attachment use current source', async ({ page }) => {
  await open(page, '# Визуализация\n\n![[Схема.puml]]\n\n```plantuml\nAlice -> Bob\n```\n')
  await expect(page.getByRole('img', { name: 'Схема.puml', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Схема.puml', exact: true }).click()
  await expect(page.getByRole('img', { name: 'Схема.puml', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Рядом', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.press('Control+End')
  await page.keyboard.insertText('Bob -> Alice: Ответ')
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)))
    .toMatchObject({ fileId: 'plantuml', engine: 'plantuml', dirty: true, source: expect.stringContaining('Ответ') })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.saves.at(-1))).toContain('Bob -> Alice: Ответ')
})

test('PlantUML diagnostics after YAML reveal the source while Mermaid stays visible', async ({ page }) => {
  await open(page, '---\ntitle: Учёт\n---\n\n# Визуализация\n\n```puml\n@startuml\nAlice -> Bob\nОшибка\n@enduml\n```\n\n```mermaid\nflowchart LR\nA-->B\n```\n\nКонец')
  const editor = await liveEditor(page)
  await expect(editor.getByRole('img', { name: 'Mermaid' })).toBeVisible()
  const diagram = editor.locator('.live-plantuml')
  await expect(diagram.getByText('Проверьте синтаксис схемы.')).toBeVisible()
  await diagram.getByRole('button', { name: 'Строка 10' }).click()
  await expect(editor).toContainText('Ошибка')
  await expect(editor).toBeFocused()
  await editor.press('End')
  for (let i = 0; i < 6; i++) await editor.press('Backspace')
  await page.keyboard.insertText('Bob -> Alice')
  await editor.press('Control+End')
  await expect(editor.getByRole('img', { name: 'PlantUML' })).toBeVisible()
})

test('live Mermaid supports keyboard entry from both directions and source selection', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await open(page, sequence)
  const editor = await liveEditor(page)
  await expect(editor.getByRole('img')).toBeVisible()
  await editor.getByRole('button', { name: 'Править Mermaid' }).focus()
  await page.keyboard.press('Enter')
  await expect(editor).toBeFocused()
  await expect(editor).toContainText('sequenceDiagram')
  await page.getByRole('button', { name: 'Рендереры' }).focus()
  await expect(editor).toContainText('```mermaid')
  await editor.press('Control+Home')
  await editor.press('ArrowDown')
  await editor.press('ArrowDown')
  await expect(editor).toContainText('sequenceDiagram')
  await editor.press('Control+End')
  await expect(editor.getByRole('img')).toBeVisible()
  await editor.press('ArrowUp')
  await editor.press('ArrowUp')
  await expect(editor).toContainText('sequenceDiagram')
  await editor.press('Control+Home')
  await editor.press('ArrowDown')
  await editor.press('Shift+ArrowDown')
  await expect(editor).toContainText('```mermaid')
  await editor.press('Control+a')
  await editor.press('Control+c')
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(sequence)
})

test('live diagrams render distant PlantUML blocks only near the viewport', async ({ page }) => {
  const text = sequence + '\n\n' + Array.from({ length: 250 }, (_, i) => 'Абзац ' + i + '\n').join('\n') +
    '\n```plantuml\nFar --> Block\n```\n\nХвост'
  await open(page, text)
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.requests = [] })
  const editor = await liveEditor(page)
  await expect(editor.getByRole('img', { name: 'Mermaid' }).first()).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.requests.some(
    request => String(request.source).includes('Far --> Block')))).toBe(false)
  await editor.press('Control+End')
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.some(
    request => String(request.source).includes('Far --> Block')))).toBe(true)
})

const scrollingDiagrams = sequence + '\n\n```puml\nAlice -> Bob: Привет\n```\n\n' +
  Array.from({ length: 250 }, (_, i) => `Абзац ${i}\n`).join('\n')

test('reading mode reuses rendered diagrams when scrolling back', async ({ page }) => {
  await open(page, scrollingDiagrams)
  const preview = page.locator('.preview-scroll')
  const pictures = preview.getByRole('img')
  const requestCount = () => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.length)
  await expect(pictures).toHaveCount(2)
  await expect(pictures.last()).toBeInViewport()
  expect(await requestCount()).toBe(2)
  await preview.evaluate(element => { element.scrollTop = element.scrollHeight })
  await expect(pictures.first()).not.toBeInViewport()
  // Allow the visibility observers to report the offscreen state.
  await page.waitForTimeout(100)
  await preview.evaluate(element => { element.scrollTop = 0 })
  await expect(pictures.first()).toBeInViewport()
  // A redundant request would start after the 500 ms debounce.
  await page.waitForTimeout(750)
  expect(await requestCount()).toBe(2)
})

test('live diagrams reuse rendered pictures after their widgets are removed during scrolling', async ({ page }) => {
  await open(page, scrollingDiagrams)
  const editor = await liveEditor(page)
  const pictures = editor.getByRole('img')
  const requestCount = () => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.length)
  await expect(pictures).toHaveCount(2)
  const initialCount = await requestCount()
  await editor.press('Control+End')
  await expect(editor.locator('.live-diagram')).toHaveCount(0)
  await editor.press('Control+Home')
  await expect(pictures).toHaveCount(2)
  await expect(pictures.first()).toBeInViewport()
  await page.waitForTimeout(750)
  expect(await requestCount()).toBe(initialCount)
})

test('live diagrams map diagnostics after YAML and keep other diagrams usable', async ({ page }) => {
  const text = '---\ntitle: Учёт\n---\n\n' + sequence.replace('Операция', 'Ошибка') +
    '\n\n```puml\nAlice -> Bob: Таймаут\n```\n\n```plantuml\nAlice -> Bob: Лимит\n```\n\n' +
    '```mermaid\nflowchart LR\nGood --> Node\n```\n\nКонец'
  await open(page, text)
  const editor = await liveEditor(page)
  const errorBlock = editor.locator('.live-mermaid').first()
  await expect(errorBlock).toContainText('Проверьте синтаксис схемы.')
  await expect(errorBlock).toContainText('Ошибка')
  await expect(errorBlock.getByRole('button', { name: 'Строка 10' })).toBeVisible()
  await editor.press('Control+Home')
  for (let i = 0; i < 4; i++) await editor.press('ArrowDown')
  await editor.press('Home')
  await page.keyboard.insertText('Новый абзац\n\n')
  await editor.press('Control+End')
  await errorBlock.getByRole('button', { name: 'Строка 12' }).click()
  await expect(editor).toBeFocused()
  await expect(editor).toContainText('```mermaid')
  const selectionLine = await page.evaluate(() => window.getSelection()?.anchorNode?.parentElement?.closest('.cm-line')?.textContent)
  expect(selectionLine).toContain('participant B')
  await editor.press('ArrowDown')
  await editor.press('End')
  for (let i = 0; i < 6; i++) await editor.press('Backspace')
  await page.keyboard.insertText('Готово')
  await editor.press('Control+End')
  await expect(editor.locator('.live-mermaid').first().getByRole('img')).toBeVisible()
  await expect(editor.getByText('Таймаут схемы.')).toBeVisible()
  await expect(editor.getByText('Лимит схемы.')).toBeVisible()
  await expect(editor.locator('.live-mermaid').last().getByRole('img')).toBeVisible()
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.release = true })
  await editor.getByRole('button', { name: 'Повторить' }).click()
  await expect(editor.getByText('Таймаут схемы.')).toHaveCount(0)
  await expect(editor.locator('.live-plantuml').first().getByRole('img')).toBeVisible()
})

for (const [label, fence] of [['Mermaid', sequence.replace('Операция', 'Задержка')],
  ['PlantUML', '# Визуализация\n\n```puml\nAlice -> Bob: Задержка\n```\n\nКонец']]) {
test(`live ${label} cancels obsolete requests on reveal, delete and mode switch`, async ({ page }) => {
  await open(page, fence)
  const pending = () => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)?.jobId)
  await expect.poll(pending).toBeTruthy()
  const editor = await liveEditor(page)
  await expect(editor.getByText('Построение предпросмотра…')).toBeVisible()
  // Wait for the live widget's request (the reading mode also had a delayed job).
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.length)).toBeGreaterThan(1)
  const first = await pending()
  await editor.getByRole('button', { name: `Править ${label}` }).click()
  await expect(editor).toContainText('Задержка')
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped)).toContain(first)
  await editor.press('Control+End')
  await expect.poll(pending).not.toBe(first)
  const second = await pending()
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped)).toContain(second)
  await liveEditor(page)
  await expect.poll(pending).not.toBe(second)
  const third = await pending()
  await editor.press('Control+a')
  await page.keyboard.insertText('Новый текст')
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped)).toContain(third)
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.release = true })
  await expect(editor).toHaveText('Новый текст')
  await expect(editor.getByRole('img')).toHaveCount(0)
})

test(`live ${label} keeps unchanged widgets and cancels pending work on tab and profile switch`, async ({ page }) => {
  await open(page, fence)
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.length)).toBeGreaterThan(0)
  const editor = await liveEditor(page)
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.length)).toBeGreaterThan(1)
  const job = await page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)?.jobId)
  await editor.press('Control+Home')
  await editor.press('ArrowRight')
  await editor.press('ArrowRight')
  await expect(editor.getByText('Построение предпросмотра…')).toBeVisible()
  await page.getByRole('button', { name: 'Поток.mmd', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped)).toContain(job)
  // The pending request was kept during cursor motion.
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.requests.filter(
    request => request.fileId === 'note').length)).toBe(2)
  await page.getByRole('button', { name: 'Главная.md', exact: true }).last().click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.filter(
    request => request.fileId === 'note').length)).toBe(3)
  const next = await page.evaluate(() => (window as unknown as VisualWindow).visual.requests.filter(
    request => request.fileId === 'note').at(-1)?.jobId)
  await page.getByRole('button', { name: 'Открыть папку', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped)).toContain(next)
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.release = true })
  await expect(page.getByRole('heading', { name: 'Визуализация' })).toBeVisible()
  await expect(page.locator('.live-diagram')).toHaveCount(0)
})
}

test('fullscreen viewer rerenders on zoom, pans and returns focus on Esc', async ({ page }) => {
  await open(page)
  const block = page.locator('.visual-preview').filter({ has: page.getByRole('img', { name: 'Схема 1', exact: true }) })
  const expand = block.getByRole('button', { name: 'Развернуть' })
  await expect(block.getByRole('img', { name: 'Схема 1', exact: true })).toBeVisible()
  await expand.click()
  const viewer = page.getByRole('dialog', { name: 'Схема 1' })
  await expect(viewer).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)?.scale)).toBeGreaterThan(1)
  const plus = viewer.getByRole('button', { name: 'Увеличить' })
  for (let i = 0; i < 10 && await plus.isEnabled(); i++) await plus.click()
  await expect(plus).toBeDisabled()
  await viewer.getByRole('button', { name: 'Уменьшить' }).click()
  await expect(plus).toBeEnabled()
  const stage = viewer.locator('.diagram-viewer-stage')
  const box = await stage.boundingBox()
  if (!box) throw new Error('stage has no box')
  await page.mouse.move(box.x + box.width / 2, box.y + box.height / 2)
  await page.mouse.wheel(0, -120)
  await expect(plus).toBeDisabled()
  const image = viewer.locator('img')
  const before = await image.getAttribute('style')
  await page.mouse.down()
  await page.mouse.move(box.x + box.width / 2 + 60, box.y + box.height / 2 + 40)
  await page.mouse.up()
  await expect(image).not.toHaveAttribute('style', before ?? '')
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.saves)).toEqual([])
  await page.keyboard.press('Escape')
  await expect(viewer).toBeHidden()
  await expect(expand).toBeFocused()
})

test('fullscreen viewer cancels a pending rerender on close and drops its late result', async ({ page }) => {
  await open(page)
  await page.evaluate(() => {
    const w = window as unknown as VisualWindow
    const original = w.go.app.App.RenderDiagram
    w.go.app.App.RenderDiagram = async req => {
      if (Number(req?.scale) > 1) {
        w.visual.requests.push({ ...req })
        while (!w.visual.release) await new Promise(resolve => setTimeout(resolve, 25))
      }
      return original(req)
    }
  })
  const block = page.locator('.visual-preview').filter({ has: page.getByRole('img', { name: 'Схема 1', exact: true }) })
  await block.getByRole('button', { name: 'Развернуть' }).click()
  const viewer = page.getByRole('dialog', { name: 'Схема 1' })
  await expect(viewer).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)?.scale)).toBeGreaterThan(1)
  const job = await page.evaluate(() => (window as unknown as VisualWindow).visual.requests.at(-1)?.jobId)
  await page.keyboard.press('Escape')
  await expect(viewer).toBeHidden()
  await expect.poll(() => page.evaluate(() => (window as unknown as VisualWindow).visual.stopped)).toContain(job)
  await page.evaluate(() => { (window as unknown as VisualWindow).visual.release = true })
  await page.waitForTimeout(150)
  await expect(viewer).toBeHidden()
  expect(await page.evaluate(() => (window as unknown as VisualWindow).visual.saves)).toEqual([])
})

test('live Mermaid displays inert source and never loads external resources', async ({ page }) => {
  const external: string[] = []
  await page.route('https://example.test/**', route => {
    external.push(route.request().url())
    return route.abort()
  })
  const text = '# Визуализация\n\n```mermaid\nflowchart LR\nA["<img src=https://example.test/x>"]\n' +
    'click A "https://example.test/link"\n```\n\nКонец'
  await open(page, text)
  const editor = await liveEditor(page)
  await editor.getByRole('img', { name: 'Mermaid' }).click()
  await expect(editor).toContainText('https://example.test/link')
  await expect(editor.locator('a, img:not(.cm-widgetBuffer)')).toHaveCount(0)
  expect(external).toEqual([])
})
