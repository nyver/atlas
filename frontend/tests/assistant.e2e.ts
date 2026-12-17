import { expect, test, type Page } from '@playwright/test'

interface AssistantMock {
  failure: boolean
  seq: number
  status: string
  text: string
  questions: Record<string, unknown>[]
  navigation: number[]
  publish: (topic: string, sessionId: string, seq: number, text: string) => void
}

type MockWindow = Window & {
  mock: AssistantMock
  runtime: Record<string, unknown>
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
}

async function setup(page: Page) {
  await page.addInitScript(() => {
    const app = window as unknown as MockWindow
    const events = new Map<string, Set<(event: unknown) => void>>()
    app.runtime = {
      EventsOnMultiple(name: string, fn: (event: unknown) => void) {
        const listeners = events.get(name) ?? new Set()
        listeners.add(fn)
        events.set(name, listeners)
        return () => listeners.delete(fn)
      },
    }
    app.mock = {
      failure: false, seq: 0, status: 'running', text: '', questions: [], navigation: [],
      publish: (topic, sessionId, seq, text) => {
        events.get(topic)?.forEach(listener => listener({ sessionId, jobId: 'request', topic, seq, data: { text } }))
      },
    }
    const ok = (value: unknown) => ({ ok: true, value })
    const node = { id: 'note', path: '00 Главная.md', name: 'Главная', kind: 'note', readOnly: false }
    const document = { fileId: node.id, path: node.path, text: '# Учебная база\n\nТочный источник.\n',
      revision: 'r1', eol: 'LF', bom: false, readOnly: false, finalNewline: true }
    const source = { id: 'S1', path: document.path, revision: document.revision, heading: 'Учебная база',
      text: 'Точный источник.', firstLine: 3, lastLine: 3, column: 1, endColumn: 17, editSeq: 0, draft: false }
    let session = 0
    app.go = { app: { App: {
      ChooseVault: () => ok({ session: {
        sessionId: 'session' + ++session, vaultId: 'vault' + session, name: 'Учебная база ' + session,
        rootId: 'root', initialFileId: 'note', fts5: true,
        layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
      } }),
      RecentProfiles: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      ListDir: () => ok({ items: [node], nextCursor: '', skipped: 0 }),
      ReadFile: () => ok(document),
      RefreshFile: () => ok(document),
      SaveLayout: () => ok({}),
      ModelSettings: () => ok({ baseUrl: 'http://127.0.0.1:8080/v1', mode: 'LOCAL_ONLY', model: 'training',
        contextTokens: 8192, outputTokens: 1024, hasSecret: false }),
      GitSettings: () => ok({ trusted: false }),
      PrepareQuestion: request => {
        app.mock.questions.push({ ...request })
        if (app.mock.failure) return { ok: false, error: { code: 'NO_EVIDENCE', message: 'В базе нет подтверждения.', retryable: true } }
        return ok({ planId: 'plan', digest: 'digest', model: 'training', sources: [source], total: 1, partial: false, expiresAt: 1234 })
      },
      Send: () => ok({ requestId: 'request' }),
      AnswerSnapshot: () => ok({ requestId: 'request', seq: app.mock.seq, text: app.mock.text, status: app.mock.status,
        citedIds: app.mock.status === 'complete' ? ['S1'] : [], unknownIds: app.mock.status === 'complete' ? ['S99'] : [],
        code: '', retryAfter: '', finishReason: '' }),
      OpenCitation: () => ok({ source, state: 'current', currentRevision: 'r1', line: 3, column: 1, endLine: 3, endColumn: 17, fileId: node.id }),
      OpenIndexed: request => {
        app.mock.navigation.push(Number(request?.line))
        return ok({ node, line: request?.line, changed: false })
      },
    } } }
  })
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Учебная база' })).toBeVisible()
}

test('A6 recovers a missing delta and opens only a recorded source', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  let externalRequests = 0
  await page.route('https://outside.invalid/**', route => {
    externalRequests++
    return route.abort()
  })
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const question = page.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Вопрос по учебной базе')
  await question.press('Enter')
  await expect(page.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 2
    mock.text = 'Одна порция текста.'
    mock.publish('answer.delta', 'session1', 2, 'Дубликат')
  })
  await expect(page.getByText('Одна порция текста.', { exact: true })).toBeVisible()
  await expect(page.getByText('Дубликат')).toHaveCount(0)
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 3
    mock.status = 'complete'
    mock.text = 'Источник [S1] и [S99]. ![Картинка](https://outside.invalid/tracker) <img src="https://outside.invalid/html">'
    mock.publish('answer.done', 'session1', 3, '')
  })
  await expect(page.getByRole('button', { name: '[S99]', exact: true })).toHaveCount(0)
  await expect(page.getByText('Неизвестные ссылки S99.')).toBeVisible()
  await page.getByRole('button', { name: '[S1]', exact: true }).click()
  await expect(page.getByRole('region', { name: 'Цитата' }).getByText('Точный источник.')).toBeVisible()
  await page.getByRole('button', { name: 'Перейти к источнику' }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).mock.navigation)).toEqual([3])
  expect(externalRequests).toBe(0)
})

test('A6 keeps the question after refusal and drops the previous vault stream', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 720 })
  await setup(page)
  await page.evaluate(() => window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyA', key: 'Ф', ctrlKey: true, shiftKey: true })))
  const panel = page.getByRole('complementary', { name: 'Локальный ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await expect(question).toBeFocused()
  await page.evaluate(() => { (window as unknown as MockWindow).mock.failure = true })
  await question.fill('Вопрос без доказательств')
  await question.dispatchEvent('keydown', { key: 'Enter', code: 'Enter', isComposing: true })
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.questions)).toHaveLength(0)
  await question.press('Enter')
  await expect(panel.getByRole('alert')).toHaveText('В базе нет подтверждения.')
  await expect(question).toHaveValue('Вопрос без доказательств')
  await page.evaluate(() => { (window as unknown as MockWindow).mock.failure = false })
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await page.getByRole('button', { name: 'Открыть папку', exact: true }).click()
  await expect(panel).toHaveCount(0)
  await page.evaluate(() => (window as unknown as MockWindow).mock.publish('answer.delta', 'session1', 1, 'Чужой ответ'))
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  await expect(question).toHaveValue('')
  await expect(panel.getByText('Чужой ответ')).toHaveCount(0)
  await question.press('Escape')
  await expect(page.getByRole('button', { name: 'Ассистент', exact: true })).toBeFocused()
})
