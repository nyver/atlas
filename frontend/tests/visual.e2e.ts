import { expect, test, type Page } from '@playwright/test'

type VisualWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  visual: { jobs: string[]; stopped: string[]; opened: string[]; release: boolean; sessions: number }
}

async function open(page: Page) {
  await page.addInitScript(() => {
    const w = window as unknown as VisualWindow
    w.visual = { jobs: [], stopped: [], opened: [], release: false, sessions: 0 }
    const ok = (value: unknown) => ({ ok: true, value })
    const text = '# Визуализация\n\n![Контур](Контур.svg)\n\n![[Большой.svg|96]]\n\n![Пропал](Нет.svg)\n\n![[Поток.mmd]]\n\n```mermaid\nflowchart LR\nA-->B\n```\n\n```puml\nA -> B\n```\n'
    const items = [
      { id: 'note', kind: 'note', name: 'Главная.md', path: 'Главная.md' },
      { id: 'svg', kind: 'image', name: 'Контур.svg', path: 'Контур.svg' },
      { id: 'large', kind: 'image', name: 'Большой.svg', path: 'Большой.svg' },
      { id: 'mermaid', kind: 'source', name: 'Поток.mmd', path: 'Поток.mmd' },
    ]
    const png = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII='
    const pick = () => ok({ session: { sessionId: `s${++w.visual.sessions}`, vaultId: 'v', rootId: 'r', name: 'База',
      initialFileId: 'note', fts5: false, layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 } } })
    const read = (req?: Record<string, unknown>) => {
      const node = items.find(item => item.id === req?.fileId)
      return ok({ fileId: node?.id, path: node?.path, text: node?.kind === 'source' ? 'flowchart LR\nA-->B\n' : text,
        revision: 'r1', bom: false, eol: 'LF', readOnly: false, finalNewline: true })
    }
    w.go = { app: { App: {
      ChooseVault: pick, RecentProfiles: () => ok([]), ListDir: () => ok({ items, nextCursor: '', skipped: 0 }),
      ReadFile: req => { w.visual.opened.push(String(req?.fileId)); return read(req) },
      RefreshFile: read, PutDraft: () => ok({}), DiscardBuffer: () => ok({}), SaveLayout: () => ok({}),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      ResolveVisual: req => {
        const node = items.find(item => item.path === decodeURIComponent(String(req?.target)))
        return node ? ok(node) : { ok: false, error: { code: 'FILE_MISSING', message: 'Файл или папка больше недоступны.', retryable: true } }
      },
      RenderDiagram: async req => {
        const source = String(req?.source)
        w.visual.jobs.push(`${req?.sessionId}:${req?.engine}:${req?.fileId}:${source}`)
        if (source.includes('Задержка') && !source.includes('Ошибка')) {
          while (!w.visual.release) await new Promise(resolve => setTimeout(resolve, 25))
        }
        const response = { jobId: req?.jobId, editSeq: req?.editSeq, sourceHash: req?.sourceHash, line: 0 }
        if (req?.fileId === 'large') return ok({ ...response, diagnostic: { code: 'LIMIT', message: 'Превышен допустимый размер или лимит предпросмотра.', retryable: false } })
        if (source.includes('Ошибка')) return ok({ ...response, line: 3, diagnostic: { code: 'RENDER_SYNTAX', message: 'Проверьте синтаксис схемы.', retryable: false } })
        return ok({ ...response, asset: { mime: 'image/png', base64: png, width: 1, height: 1, revision: 'r1' } })
      },
      CancelPreview: req => { w.visual.stopped.push(String(req?.jobId)); return ok({}) },
      RendererSettings: () => ok({ java: '', jar: '', graphviz: '', version: '', unavailable: false }),
    } } }
  })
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
  await expect(page.getByText('Есть правки', { exact: true })).toBeVisible()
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
