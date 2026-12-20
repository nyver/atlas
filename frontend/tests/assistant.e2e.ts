import { expect, test, type Page } from '@playwright/test'

interface AssistantMock {
  failure: boolean
  seq: number
  status: string
  text: string
  questions: Record<string, unknown>[]
  navigation: number[]
  probes: number
  revision: string
  confirmations: Record<string, unknown>[]
  cancellations: string[]
  keys: Record<string, unknown>[]
  refinements: Record<string, unknown>[]
  holdRefine: boolean
  finishRefine?: () => void
  holdConfirmation: boolean
  finishConfirmation?: () => void
  clipboard: string[]
  clipboardFailure: boolean
  holdClipboard: boolean
  finishClipboard?: () => void
  finishRender?: () => void
  requests: number
  requestId: string
  mode: string
  draft: unknown
  draftError: string
  commandsList: unknown[]
  applies: Record<string, unknown>[]
  applyResults: unknown[]
  rejections: string[]
  generations: Record<string, unknown>[]
  stages: string[]
  stagedEdits: unknown[]
  ranges: Record<string, unknown>[]
  publish: (topic: string, sessionId: string, seq: number, text: string) => void
  publishIndex: (sessionId: string) => void
}

type MockWindow = Window & {
  mock: AssistantMock
  runtime: Record<string, unknown>
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
}

async function setup(page: Page, external = false) {
  await page.addInitScript(external => {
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
      failure: false, seq: 0, status: 'running', text: '', questions: [], navigation: [], probes: 0,
      revision: 'r1', confirmations: [], cancellations: [], keys: [], refinements: [], holdRefine: false, holdConfirmation: false,
      clipboard: [], clipboardFailure: false, holdClipboard: false, requests: 0, requestId: 'request',
      mode: 'question', draft: undefined, draftError: '', commandsList: [], applies: [],
      applyResults: [{ path: '00 Главная.md', fileId: 'note', status: 'applied', revision: 'r2' }],
      rejections: [], generations: [], stages: [], stagedEdits: [], ranges: [],
      publish: (topic, sessionId, seq, text) => {
        events.get(topic)?.forEach(listener => listener({ sessionId, jobId: app.mock.requestId, topic, seq, data: { text } }))
      },
      publishIndex: sessionId => {
        events.get('index.ready')?.forEach(listener => listener({ sessionId, jobId: '', topic: 'index.ready', seq: 1,
          data: { jobId: '', state: 'indexed', code: '', available: true, running: false, partial: false,
            scanned: 1, indexed: 1, skipped: 0, failed: 0, generation: 1, seq: 1 } }))
      },
    }
    Object.defineProperty(navigator, 'clipboard', {
      configurable: true,
      value: {
        writeText: async (text: string) => {
          const failure = app.mock.clipboardFailure
          if (app.mock.holdClipboard) await new Promise<void>(resolve => { app.mock.finishClipboard = resolve })
          if (failure) throw new Error('clipboard unavailable')
          app.mock.clipboard.push(text)
        },
      },
    })
    const ok = (value: unknown) => ({ ok: true, value })
    const node = { id: 'note', path: '00 Главная.md', name: 'Главная', kind: 'note', readOnly: false }
    const document = { fileId: node.id, path: node.path, text: '# Учебная база\n\nТочный источник.\n',
      revision: 'r1', eol: 'LF', bom: false, readOnly: false, finalNewline: true }
    const source = { id: 'S1', path: document.path, revision: document.revision, heading: 'Учебная база',
      text: 'Точный источник.', firstLine: 3, lastLine: 3, column: 1, endColumn: 17, editSeq: 0, draft: false }
    const local = { id: 'local', baseUrl: 'http://127.0.0.1:8080/v1', model: 'training',
      contextTokens: 8192, outputTokens: 1024, hasSecret: false }
    const router = { ...local, id: 'router', baseUrl: '', model: 'training/router' }
    let active = external ? router : local
    let mode = external ? 'EXTERNAL_REVIEW' : 'LOCAL_ONLY'
    let externalAllowDirs = external ? ['Учебная'] : []
    let externalDenyPaths: string[] = []
    let planNumber = 0
    const settings = () => ({ ...active, mode, profileId: active.id, profiles: [local, router], externalAllowDirs, externalDenyPaths })
    const failure = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: true } })
    const initialSources = [source, { ...source, id: 'S2', text: 'Дополнительный источник.' }]
    let sources = initialSources
    let planMode = 'question'
    let lastChatId = 'chat-1'
    let chatSequence = 0
    function plan() {
      const json = JSON.stringify({ model: active.model, text: sources.map(item => item.text) })
      const id = ++planNumber
      return ok({ planId: `plan${id}`, digest: `digest${id}`, model: active.model, mode: planMode, sources, total: 2, partial: false,
        chatId: lastChatId, expiresAt: Date.now() + 120000, preview: active.id === 'router' ? { provider: 'OpenRouter', system: 'Инструкция.',
          question: 'Вопрос.', json, bytes: new TextEncoder().encode(json).length, masked: false } : undefined })
    }
    let session = 0
    app.go = { app: { App: {
      ChooseVault: () => ok({ session: {
        sessionId: 'session' + ++session, vaultId: 'vault' + session, name: 'Учебная база ' + session,
        rootId: 'root', initialFileId: 'note', fts5: true,
        layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
      } }),
      RecentProfiles: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      OperationsJournal: () => ok([]),
      ListDir: () => ok({ items: [node], nextCursor: '', skipped: 0 }),
      ReadFile: () => ok(document),
      RefreshFile: () => ok({ ...document, revision: app.mock.revision }),
      SaveLayout: () => ok({}),
      PutDraft: () => ok({}),
      ModelSettings: () => ok(settings()),
      SaveProfile: request => {
        const next = request?.settings as ReturnType<typeof settings>
        active = next.profileId === 'router' ? router : local
        Object.assign(active, { model: next.model })
        mode = next.mode
        externalAllowDirs = next.externalAllowDirs
        externalDenyPaths = next.externalDenyPaths
        return ok(settings())
      },
      SetSecret: request => {
        app.mock.keys.push({ ...request })
        active.hasSecret = !!request?.secret
        return ok(settings())
      },
      Probe: () => {
        app.mock.probes++
        return failure('PROVIDER_AUTH', 'Проверьте ключ OpenRouter.')
      },
      GitSettings: () => ok({ trusted: false }),
      PrepareQuestion: request => {
        app.mock.questions.push({ ...request })
        lastChatId = typeof request?.chatId === 'string' && request.chatId ? request.chatId : lastChatId
        if (app.mock.failure) return failure('NO_EVIDENCE', 'В базе нет подтверждения.')
        sources = request?.scope === 'selection' ? [{ ...source, draft: true }] : active.id === 'router' ? initialSources : [source]
        planMode = typeof request?.mode === 'string' && request.mode ? request.mode : 'question'
        return plan()
      },
      HistoryStatus: () => ok({ available: true, noticeRequired: false, chats: 0 }),
      AcknowledgeHistoryNotice: () => ok({}),
      ListChats: () => ok({ chats: [], nextCursor: '' }),
      NewChat: () => {
        const id = 'chat-' + ++chatSequence
        return ok({ id, version: 1, title: 'Новый чат', pinned: false, createdAt: chatSequence, updatedAt: chatSequence, lastOrdinal: 0 })
      },
      ListChatExchanges: () => ok({ exchanges: [], nextCursor: '' }),
      RenameChat: request => ok({ id: request?.chatId, version: 2, title: request?.title, pinned: false,
        createdAt: 1, updatedAt: 2, lastOrdinal: 0 }),
      PinChat: request => ok({ id: request?.chatId, version: 2, title: 'Новый чат', pinned: !!request?.pinned,
        createdAt: 1, updatedAt: 2, lastOrdinal: 0 }),
      DeleteChat: () => ok({}),
      SearchChats: () => ok({ hits: [], nextCursor: '' }),
      SetAnswerFeedback: () => ok({}),
      SetSourceFeedback: () => ok({}),
      EditOperations: () => ok([]),
      RetrySaveAnswer: () => ok({}),
      Send: () => {
        app.mock.requestId = 'request' + ++app.mock.requests
        return ok({ requestId: app.mock.requestId, chatId: lastChatId, title: 'Новый чат', ordinal: 1 })
      },
      CancelQuestion: request => {
        app.mock.cancellations.push(String(request?.planId))
        return ok({})
      },
      RefinePlan: request => {
        app.mock.refinements.push({ ...request })
        const keep = request?.keepSourceIds as string[]
        sources = sources.filter(item => keep.includes(item.id))
        const next = plan()
        if (app.mock.holdRefine) return new Promise(resolve => { app.mock.finishRefine = () => resolve(next) })
        return next
      },
      ConfirmQuestion: request => {
        app.mock.confirmations.push({ ...request })
        app.mock.requestId = 'request' + ++app.mock.requests
        const requestId = app.mock.requestId
        if (app.mock.holdConfirmation) {
          return new Promise(resolve => { app.mock.finishConfirmation = () => resolve(ok({ requestId, chatId: lastChatId, ordinal: 1 })) })
        }
        return ok({ requestId, chatId: lastChatId, ordinal: 1 })
      },
      AnswerSnapshot: request => ok({ requestId: request?.requestId, seq: app.mock.seq, text: app.mock.text, status: app.mock.status,
        mode: app.mock.mode, draft: app.mock.draft, draftError: app.mock.draftError,
        citedIds: app.mock.status === 'complete' ? ['S1'] : [], unknownIds: app.mock.status === 'complete' ? ['S99'] : [],
        code: '', retryAfter: '', finishReason: '' }),
      ListCommands: () => ok(app.mock.commandsList),
      ApplyEdit: request => {
        app.mock.applies.push({ ...request })
        return ok(app.mock.applyResults)
      },
      RejectEdit: request => {
        app.mock.rejections.push(String(request?.requestId))
        return ok({})
      },
      ConfirmGenerate: request => {
        app.mock.generations.push({ ...request })
        if (request?.name === 'Занято') return failure('NAME_TAKEN', 'Имя занято. Выберите другое.')
        return ok({ node: { id: 'generated', path: 'ADR-Тест.md', name: 'ADR-Тест', kind: 'note', readOnly: false }, revision: 'r2' })
      },
      StageDiagramEdit: request => {
        app.mock.stages.push(String(request?.requestId))
        return ok(app.mock.stagedEdits)
      },
      ValidateDiagram: async request => {
        const code = String(request?.source)
        const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(code))
        const sourceHash = Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
        const response = { jobId: request?.jobId, sourceHash, line: 0 }
        if (code.includes('Ошибка')) return ok({ ...response, diagnostic: { code: 'RENDER_SYNTAX', message: 'Ошибка синтаксиса диаграммы', retryable: false }, line: 2 })
        if (code.includes('Недоступен')) return ok({ ...response, diagnostic: { code: 'RENDER_UNAVAILABLE', message: 'Движок диаграмм недоступен.', retryable: true } })
        return ok({ ...response, asset: { mime: 'image/png', base64: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII=', width: 180, height: 80 } })
      },
      ChangeRange: request => {
        app.mock.ranges.push({ ...request })
        return ok({ files: [{ id: 'S1', path: 'docs/a.md', diff: '--- a/docs/a.md\n+++ b/docs/a.md\n-old\n+new\n' }], total: 1, truncated: false })
      },
      GitHistory: () => ok({ items: [
        { oid: 'a'.repeat(40), parents: [], author: 'Atlas', time: '2026-01-01T00:00:00Z', subject: 'first', path: '' },
        { oid: 'b'.repeat(40), parents: ['a'.repeat(40)], author: 'Atlas', time: '2026-01-02T00:00:00Z', subject: 'second', path: '' },
      ], nextCursor: '' }),
      RenderSnippet: async request => {
        const source = String(request?.source)
        const digest = await crypto.subtle.digest('SHA-256', new TextEncoder().encode(source))
        const sourceHash = Array.from(new Uint8Array(digest), byte => byte.toString(16).padStart(2, '0')).join('')
        const response = { jobId: request?.jobId, sourceHash, line: 0 }
        if (source.includes('Задержка')) await new Promise<void>(resolve => { app.mock.finishRender = resolve })
        if (source.includes('Ошибка')) return ok({ ...response, diagnostic: { code: 'RENDER_SYNTAX', message: 'Ошибка синтаксиса схемы', retryable: false } })
        return ok({ ...response, asset: { mime: 'image/png', base64: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII=', width: 180, height: 80 } })
      },
      CancelPreview: () => ok({}),
      RenderDiagram: request => ok({ jobId: request?.jobId, sourceHash: request?.sourceHash, editSeq: request?.editSeq, line: 0,
        asset: { mime: 'image/png', base64: 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII=', width: 180, height: 80 } }),
      OpenCitation: () => ok({ source, state: 'current', currentRevision: 'r1', line: 3, column: 1, endLine: 3, endColumn: 17, fileId: node.id }),
      OpenIndexed: request => {
        app.mock.navigation.push(Number(request?.line))
        return ok({ node, line: request?.line, changed: false })
      },
    } } }
  }, external)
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

test('a citation remains readable after the backend evicts its answer', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  await page.evaluate(() => {
    const app = window as unknown as MockWindow
    app.mock.status = 'complete'
    app.mock.text = 'Источник [S1].'
    app.mock.seq = 1
    app.go.app.App.OpenCitation = () => ({
      ok: false, error: { code: 'ANSWER_UNAVAILABLE', message: 'Ответ недоступен.', retryable: false },
    })
  })
  const question = page.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Первый вопрос')
  await question.press('Enter')
  await page.getByRole('button', { name: '[S1]', exact: true }).click()
  const citation = page.getByRole('region', { name: 'Цитата' })
  await expect(citation.getByText('Точный источник.')).toBeVisible()
  await expect(citation.getByText(/Ответ вышел из истории сервера/)).toBeVisible()
  await expect(citation.getByRole('button', { name: 'Перейти к источнику' })).toHaveCount(0)
})

test('A6 keeps the question after refusal and drops the previous vault stream', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 720 })
  await setup(page)
  await page.evaluate(() => window.dispatchEvent(new KeyboardEvent('keydown', { code: 'KeyA', key: 'Ф', ctrlKey: true, shiftKey: true })))
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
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

test('A7 requires an allowed policy and explicitly checks the router profile', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  await page.getByRole('button', { name: 'Настройки модели' }).click()
  await page.getByLabel('Профиль модели').selectOption('router')
  const probe = page.getByRole('button', { name: 'Сохранить и проверить подключение' })
  await expect(probe).toBeDisabled()
  const mode = page.getByRole('region', { name: 'Настройки модели' }).getByRole('combobox', { name: /^Режим/ })
  await mode.selectOption('OFF')
  await expect(probe).toBeDisabled()
  await mode.selectOption('EXTERNAL_REVIEW')
  await page.getByLabel('Разрешённые папки').fill('Учебная')
  await page.getByLabel('Исключённые пути').fill('Учебная/Закрыто')
  await page.getByRole('button', { name: 'Сохранить настройки модели' }).click()
  const secret = page.getByLabel('Ключ OpenRouter')
  await secret.fill('synthetic-ui')
  await page.getByRole('button', { name: 'Сохранить ключ' }).click()
  await expect(secret).toHaveValue('')
  await expect(page.getByText('Ключ сохранён.')).toBeVisible()
  const question = page.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Черновик вопроса')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.probes)).toBe(0)
  await probe.click()
  await expect(page.getByText('Проверьте ключ OpenRouter.')).toBeVisible()
  await expect(question).toHaveValue('Черновик вопроса')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.keys[0])).toMatchObject({ profileId: 'router' })
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.probes)).toBe(1)
})

test('A7 cancellation and refinement require a fresh exact confirmation', async ({ page }) => {
  await page.clock.install()
  await setup(page, true)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const question = page.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Учебный вопрос')
  const review = page.getByRole('dialog', { name: 'Передача во внешнюю модель' })
  const confirm = review.getByRole('button', { name: 'Подтвердить и отправить' })
  await question.press('Enter')
  await expect(review.getByRole('button', { name: 'Отмена' })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(question).toBeFocused()
  await question.press('Enter')
  await review.getByRole('checkbox', { name: 'S2' }).click()
  await expect(review.getByRole('checkbox', { name: 'S2' })).toHaveCount(0)
  await review.getByRole('checkbox', { name: 'S1' }).click()
  await expect(confirm).toBeDisabled()
  await expect(review.getByRole('status')).toContainText('хотя бы один')
  await review.getByRole('button', { name: 'Отмена' }).click()
  await expect(question).toBeFocused()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.confirmations)).toHaveLength(0)
  await question.press('Enter')
  await review.getByRole('checkbox', { name: 'S2' }).click()
  await review.getByText('Точное тело JSON').click()
  await expect(review.getByTestId('external-json')).toHaveText('{"model":"training/router","text":["Точный источник."]}')
  await page.evaluate(() => { (window as unknown as MockWindow).mock.holdConfirmation = true })
  await confirm.click()
  await expect(confirm).toBeDisabled()
  await page.clock.fastForward(120001)
  await expect(review).toBeVisible()
  await page.evaluate(() => (window as unknown as MockWindow).mock.finishConfirmation?.())
  await expect(page.getByRole('button', { name: 'Остановить' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.confirmations)).toEqual([
    { sessionId: 'session1', planId: 'plan6', digest: 'digest6' },
  ])
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.status = 'complete'
    mock.seq = 1
    mock.publish('answer.done', 'session1', 1, '')
  })
  await page.getByRole('button', { name: 'Повторить вопрос' }).click()
  await question.press('Enter')
  await expect(review).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.confirmations)).toHaveLength(1)
})

test('A7 cancels a stale selection and ignores a late refined preview', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page, true)
  await page.getByRole('button', { name: 'Правка' }).click()
  await page.locator('.cm-content').click()
  await page.keyboard.press('Control+a')
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  await page.getByRole('complementary', { name: 'Ассистент' }).getByRole('button', { name: 'Спросить о выделении' }).click()
  const question = page.getByRole('textbox', { name: 'Вопрос' })
  const review = page.getByRole('dialog', { name: 'Передача во внешнюю модель' })
  await question.press('Enter')
  await expect(review.getByRole('checkbox', { name: 'S1 · Черновик' })).toBeVisible()
  await page.evaluate(() => {
    (window as unknown as MockWindow).mock.revision = 'r2'
    window.dispatchEvent(new Event('focus'))
  })
  await expect(review).toHaveCount(0)
  await expect(page.getByRole('alert')).toContainText('источник изменился')
  await page.getByLabel('Область').selectOption('vault')
  await question.press('Enter')
  await page.evaluate(() => { (window as unknown as MockWindow).mock.holdRefine = true })
  await review.getByRole('checkbox', { name: 'S2' }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).mock.refinements.length)).toBe(1)
  await review.getByRole('button', { name: 'Отмена' }).click()
  await page.evaluate(() => (window as unknown as MockWindow).mock.finishRefine?.())
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).mock.cancellations)).toEqual(['plan1', 'plan2', 'plan3'])
  await expect(review).toHaveCount(0)
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.confirmations)).toHaveLength(0)
})

test('A8 shows the exchange feed with distinct authors and copies messages', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Вопрос по учебной базе')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.status = 'complete'
    mock.text = 'Ответ модели со ссылкой [S1].'
    mock.publish('answer.done', 'session1', 1, '')
  })
  const messages = panel.locator('.assistant-message')
  await expect(messages).toHaveCount(2)
  await expect(messages.nth(0)).toHaveClass(/assistant-message-user/)
  await expect(messages.nth(0)).toContainText('Вопрос по учебной базе')
  await expect(messages.nth(0).getByText('Вы', { exact: true })).toBeVisible()
  await expect(messages.nth(1)).toHaveClass(/assistant-message-model/)
  await expect(messages.nth(1).getByText('Ассистент', { exact: true })).toBeVisible()
  await expect(messages.nth(1)).toContainText('Ответ модели со ссылкой')
  await messages.nth(0).getByRole('button', { name: 'Копировать вопрос' }).click()
  await messages.nth(1).getByRole('button', { name: 'Копировать ответ' }).click()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.clipboard)).toEqual([
    'Вопрос по учебной базе', 'Ответ модели со ссылкой [S1].',
  ])
  await expect(question).toHaveValue('Вопрос по учебной базе')
  await expect(messages).toHaveCount(2)
  await page.evaluate(() => { (window as unknown as MockWindow).mock.clipboardFailure = true })
  await messages.nth(1).getByRole('button', { name: 'Копировать ответ' }).click()
  await expect(panel.getByRole('alert')).toHaveText('Не удалось скопировать сообщение.')
  await expect(messages).toHaveCount(2)
  await expect(question).toHaveValue('Вопрос по учебной базе')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.clipboard)).toHaveLength(2)
})

test('A9 manages session chats and keeps generation in the original chat', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Вопрос первого чата')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await panel.getByRole('button', { name: 'Новый чат' }).click()
  await expect(panel.locator('.assistant-message')).toHaveCount(0)
  await expect(panel.getByLabel('Чат').locator('option:checked')).toHaveText('Новый чат')
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.text = 'Ответ в первом чате.'
    mock.publish('answer.delta', 'session1', 1, 'Ответ в первом чате.')
  })
  await expect(panel.locator('.assistant-message')).toHaveCount(0)
  await panel.getByLabel('Чат').selectOption({ label: 'Вопрос первого чата' })
  await expect(panel.locator('.assistant-message-user')).toContainText('Вопрос первого чата')
  await expect(panel.locator('.assistant-stream')).toHaveText('Ответ в первом чате.')
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 2
    mock.status = 'complete'
    mock.text = 'Ответ в первом чате. [S1]'
    mock.publish('answer.done', 'session1', 2, '')
  })
  await expect(panel.getByRole('button', { name: 'Остановить' })).toHaveCount(0)
  await expect(panel.locator('.assistant-message-model')).toContainText('Ответ в первом чате.')
  await expect(panel.getByLabel('Чат').locator('option')).toHaveCount(2)
  await panel.getByLabel('Чат').selectOption({ label: 'Новый чат' })
  await expect(panel.locator('.assistant-message')).toHaveCount(0)
})

test('A10 toggles fullscreen without losing the draft, scope or history', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Вопрос до раскрытия')
  await question.press('Enter')
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.status = 'complete'
    mock.text = 'Ответ до раскрытия.'
    mock.publish('answer.done', 'session1', 1, '')
  })
  await expect(panel.locator('.assistant-message')).toHaveCount(2)
  await question.fill('Черновик перед раскрытием')
  await panel.getByLabel('Область').selectOption('document')
  await panel.locator('.assistant-chats').getByRole('button', { name: 'Развернуть' }).click()
  await expect(page.locator('.workspace')).toHaveClass(/assistant-fullscreen/)
  await expect(page.locator('.assistant-resizer')).toBeHidden()
  await expect(page.locator('.work-area')).toBeHidden()
  const expanded = await panel.boundingBox()
  expect(expanded?.width).toBeGreaterThan(1200)
  await expect(question).toHaveValue('Черновик перед раскрытием')
  await expect(panel.getByLabel('Область')).toHaveValue('document')
  await expect(panel.locator('.assistant-message')).toHaveCount(2)
  await panel.getByRole('button', { name: 'В колонку' }).click()
  await expect(page.locator('.workspace')).not.toHaveClass(/assistant-fullscreen/)
  await expect(page.locator('.assistant-resizer')).toBeVisible()
  const side = await panel.boundingBox()
  expect(side?.width).toBeLessThan(500)
  await expect(question).toHaveValue('Черновик перед раскрытием')
  await expect(panel.getByLabel('Область')).toHaveValue('document')
  await expect(panel.locator('.assistant-message')).toHaveCount(2)
})

const firstTable = '| Критерий | A | B | C | D | E |\n| :--- | --- | --- | --- | --- | ---: |\n| [S1] | 1 | 2 | 3 | 4 | 5 |'
const secondTable = '| Имя | Значение |\n| --- | :---: |\n| **Учёт** | `a\\|b` |'
const firstDiagram = '```mermaid\nflowchart LR\n  A[Задержка] --> B\n```'
const brokenDiagram = '```mermaid\nОшибка\n```'
const plantuml = '```puml\nAlice -> Bob: Привет\n```'
const blockAnswer = ['Таблицы и диаграммы', '', firstTable, '', firstDiagram, '', secondTable, '', brokenDiagram, '', plantuml, '', 'Конец ответа.'].join('\n')

test('copies individual Markdown blocks, including pending and failed previews', async ({ page }) => {
  await page.setViewportSize({ width: 1024, height: 720 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Таблицы и схемы')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await page.evaluate(text => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.text = text
    mock.publish('answer.delta', 'session1', 1, text)
  }, blockAnswer)
  await expect(panel.locator('.assistant-stream')).toContainText('Критерий')
  const tables = panel.getByRole('button', { name: 'Копировать таблицу', exact: true })
  const diagrams = panel.getByRole('button', { name: 'Копировать диаграмму', exact: true })
  await expect(tables).toHaveCount(0)
  await expect(diagrams).toHaveCount(0)
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 2
    mock.status = 'complete'
    mock.publish('answer.done', 'session1', 2, '')
  })
  await expect(tables).toHaveCount(2)
  await expect(diagrams).toHaveCount(3)
  await expect(panel.getByText('Построение предпросмотра…')).toBeVisible()
  await expect(panel.getByText('Ошибка синтаксиса схемы')).toBeVisible()
  const firstScroll = panel.locator('.assistant-table-scroll').first()
  expect(await firstScroll.evaluate(node => node.scrollWidth > node.clientWidth)).toBe(true)
  await tables.first().focus()
  await page.keyboard.press('Enter')
  await expect(panel.getByText('Таблица скопирована.', { exact: true })).toBeVisible()
  await expect(tables.first()).toBeFocused()
  await page.keyboard.press('Tab')
  const citation = panel.getByRole('button', { name: '[S1]', exact: true })
  await expect(citation).toBeFocused()
  await page.keyboard.press('Enter')
  await expect(panel.getByRole('region', { name: 'Цитата' })).toBeVisible()
  await panel.getByRole('button', { name: 'Закрыть цитату' }).click()
  await diagrams.nth(0).click()
  await tables.nth(1).click()
  await diagrams.nth(1).click()
  await panel.locator('.assistant-chats').getByRole('button', { name: 'Развернуть' }).click()
  await diagrams.nth(2).click()
  await panel.getByRole('button', { name: 'Копировать ответ' }).click()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.clipboard)).toEqual([
    firstTable, firstDiagram, secondTable, brokenDiagram, plantuml, blockAnswer,
  ])
  await page.evaluate(() => (window as unknown as MockWindow).mock.finishRender?.())
  await expect(panel.getByRole('img', { name: 'Схема 1', exact: true })).toBeVisible()
  await panel.getByRole('button', { name: 'Новый чат' }).click()
  await expect(tables).toHaveCount(0)
  await panel.getByLabel('Чат').selectOption({ label: 'Таблицы и схемы' })
  await tables.nth(1).click()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.clipboard.at(-1))).toBe(secondTable)
  await expect(question).toHaveValue('Таблицы и схемы')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.requests)).toBe(1)
})

test('copies partial and stopped answers and retries clipboard errors without stale feedback', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Неполный ответ')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await page.evaluate(text => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.status = 'partial'
    mock.text = text
    mock.publish('answer.done', 'session1', 1, '')
    mock.clipboardFailure = true
  }, secondTable)
  const table = panel.getByRole('button', { name: 'Копировать таблицу' })
  await expect(panel.getByText('Ответ неполный.')).toBeVisible()
  await table.click()
  await expect(panel.getByRole('alert')).toHaveText('Не удалось скопировать таблицу.')
  await page.evaluate(() => { (window as unknown as MockWindow).mock.clipboardFailure = false })
  await table.click()
  await expect(panel.getByText('Таблица скопирована.')).toBeVisible()
  await expect(panel.getByRole('alert')).toHaveCount(0)
  // The desktop runtime reports a boolean result. Browser clipboard failures
  // remain isolated from a successful native write.
  await page.evaluate(() => {
    const { mock, runtime } = window as unknown as MockWindow
    mock.clipboardFailure = true
    runtime.ClipboardSetText = () => Promise.resolve(false)
  })
  await table.click()
  await expect(panel.getByRole('alert')).toHaveText('Не удалось скопировать таблицу.')
  await page.evaluate(() => {
    const { mock, runtime } = window as unknown as MockWindow
    runtime.ClipboardSetText = async (text: string) => {
      mock.clipboard.push(text)
      return true
    }
  })
  await table.click()
  await expect(panel.getByText('Таблица скопирована.')).toBeVisible()
  await page.evaluate(() => { delete (window as unknown as MockWindow).runtime.ClipboardSetText })
  await expect(question).toHaveValue('Неполный ответ')
  await expect(page.getByRole('heading', { name: 'Учебная база' })).toBeVisible()
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.holdClipboard = true
    mock.clipboardFailure = true
  })
  await table.click()
  await expect.poll(() => page.evaluate(() => !!(window as unknown as MockWindow).mock.finishClipboard)).toBe(true)
  await panel.getByRole('button', { name: 'Новый чат' }).click()
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.finishClipboard?.()
    mock.holdClipboard = false
    mock.clipboardFailure = false
    mock.seq = 0
    mock.status = 'running'
    mock.text = ''
  })
  await expect(panel.locator('.assistant-copy-feedback')).toHaveCount(0)
  await question.fill('Остановленный ответ')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.status = 'cancelled'
    mock.text = '```mermaid\nflowchart LR\nA --> B'
    mock.publish('answer.done', 'session1', 1, '')
  })
  await expect(panel.getByText('Генерация остановлена.')).toBeVisible()
  await panel.getByRole('button', { name: 'Копировать диаграмму' }).click()
  await expect(panel.getByText('Диаграмма скопирована.')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.clipboard)).toEqual([secondTable, secondTable, '```mermaid\nflowchart LR\nA --> B\n```'])
  await expect(question).toHaveValue('Остановленный ответ')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.requests)).toBe(2)
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.holdClipboard = true
    mock.finishClipboard = undefined
    mock.clipboardFailure = true
  })
  await panel.getByRole('button', { name: 'Копировать диаграмму' }).click()
  await expect.poll(() => page.evaluate(() => !!(window as unknown as MockWindow).mock.finishClipboard)).toBe(true)
  await page.getByRole('button', { name: 'Открыть папку', exact: true }).click()
  await expect(panel).toHaveCount(0)
  await page.evaluate(() => (window as unknown as MockWindow).mock.finishClipboard?.())
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  await expect(panel.locator('.assistant-copy-feedback')).toHaveCount(0)
  await expect(panel.getByRole('alert')).toHaveCount(0)
})

async function resetAnswer(page: Page) {
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 0
    mock.status = 'running'
    mock.text = ''
    mock.draft = undefined
    mock.draftError = ''
  })
}

async function finishWithDraft(page: Page, mode: string, draft: unknown, text = 'Ответ задачи.') {
  await page.evaluate(({ mode, draft, text }) => {
    const { mock } = window as unknown as MockWindow
    mock.mode = mode
    mock.draft = draft
    mock.draftError = ''
    mock.seq += 10
    mock.status = 'complete'
    mock.text = text
    mock.publish('answer.done', 'session1', mock.seq, '')
  }, { mode, draft, text })
}

const sampleEdit = {
  path: '00 Главная.md', revision: 'r1', before: '# Учебная база\n', after: '# Новая база\n',
  diff: '--- a/00 Главная.md\n+++ b/00 Главная.md\n@@ -1,1 +1,1 @@\n-# Учебная база\n+# Новая база\n',
}

test('AI edit preview confirms, rejects and reports SOURCE_CHANGED per file', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByLabel('Режим').selectOption('edit')
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Замени строку')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.questions.at(-1))).toMatchObject({ mode: 'edit' })
  await finishWithDraft(page, 'edit', { edits: [sampleEdit] }, '```edit\n# Новая база\n```')
  const preview = panel.getByRole('region', { name: 'Предпросмотр правки' }).last()
  await expect(preview.getByText('Было — станет')).toBeVisible()
  await expect(preview.locator('.assistant-diff-add')).toContainText('+# Новая база')
  await expect(preview.locator('.assistant-diff-del')).toContainText('-# Учебная база')
  await preview.getByRole('button', { name: 'Подтвердить правку' }).click()
  await expect(preview.getByText('Записан')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.applies)).toHaveLength(1)
  await resetAnswer(page)
  await question.fill('Ещё правка')
  await question.press('Enter')
  await finishWithDraft(page, 'edit', { edits: [sampleEdit] })
  await preview.getByRole('button', { name: 'Отклонить' }).click()
  await expect(preview.getByText('Правка отклонена. Файлы не изменены.')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.rejections)).toHaveLength(1)
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.applyResults = [{ path: '00 Главная.md', fileId: 'note', status: 'source_changed',
      error: { code: 'SOURCE_CHANGED', message: 'Источник изменился.', retryable: false } }]
  })
  await resetAnswer(page)
  await question.fill('Третья правка')
  await question.press('Enter')
  await finishWithDraft(page, 'edit', { edits: [sampleEdit] })
  await preview.getByRole('button', { name: 'Подтвердить правку' }).click()
  await expect(preview.getByText('Источник изменился — файл не записан')).toBeVisible()
  await expect(preview.getByRole('button', { name: 'Повторить сбойные файлы' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.applies)).toHaveLength(2)
})

test('command library shows availability reasons and launches the example command', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.commandsList = [
      { path: 'Команды/Architecture Review.md', name: 'Architecture Review', scope: 'current-folder', provider: 'local', mode: 'review', available: true, reason: '' },
      { path: 'Команды/Внешняя.md', name: 'External', scope: 'vault', provider: 'router', mode: 'question', available: false, reason: 'Политика базы разрешает только локальную модель.' },
    ]
    mock.publishIndex('session1')
  })
  const commandSelect = panel.getByLabel('Команда')
  await expect(commandSelect).toBeVisible()
  await expect(commandSelect.locator('option[value="Команды/Architecture Review.md"]')).toBeEnabled()
  await expect(commandSelect.locator('option[value="Команды/Внешняя.md"]')).toBeDisabled()
  await expect(commandSelect.locator('option[value="Команды/Внешняя.md"]')).toContainText('Политика базы')
  await commandSelect.selectOption('Команды/Architecture Review.md')
  await expect(panel.getByLabel('Область')).toHaveValue('folder')
  await expect(panel.getByLabel('Область')).toBeDisabled()
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('pfin-events')
  await question.press('Enter')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.questions.at(-1))).toMatchObject({
    commandId: 'Команды/Architecture Review.md', scope: 'folder',
  })
  await finishWithDraft(page, 'review', { findings: [] }, 'NO_FINDINGS')
  await expect(panel.getByRole('region', { name: 'Находки ревизии' }).getByText(/Находок нет/)).toBeVisible()
})

test('review findings cite confirmed sources and separate assumptions', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByLabel('Режим').selectOption('review')
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Проверь архитектуру')
  await question.press('Enter')
  await finishWithDraft(page, 'review', { findings: [
    { category: 'contradiction', text: 'Значения расходятся', sourceIds: ['S1'], confirmed: true },
    { category: 'risk', text: 'Возможный риск без ссылки', sourceIds: ['S99'], confirmed: false },
  ] }, 'FINDING category: contradiction')
  const findings = panel.getByRole('region', { name: 'Находки ревизии' })
  await expect(findings.getByText('Противоречия')).toBeVisible()
  await expect(findings.getByText('Значения расходятся')).toBeVisible()
  await expect(findings.getByText('Предположения без подтверждённых ссылок')).toBeVisible()
  await expect(findings.getByText('Возможный риск без ссылки')).toBeVisible()
  await findings.getByRole('button', { name: '[S1]', exact: true }).click()
  await expect(panel.getByRole('region', { name: 'Цитата' }).getByText('Точный источник.')).toBeVisible()
})

test('generated document is created only after confirmation and survives a name conflict', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByLabel('Режим').selectOption('generate')
  await panel.getByLabel('Тип документа').selectOption('adr')
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Создай ADR')
  await question.press('Enter')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.questions.at(-1))).toMatchObject({ mode: 'generate', docType: 'adr' })
  await finishWithDraft(page, 'generate', { document: { type: 'adr', text: '# ADR\n\nРешение по материалам.' } })
  const preview = panel.getByRole('region', { name: 'Предпросмотр документа' }).last()
  await expect(preview.getByText('Решение по материалам.')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.generations)).toHaveLength(0)
  await preview.getByLabel('Имя файла').fill('ADR-Тест')
  await preview.getByRole('button', { name: 'Создать документ' }).click()
  await expect(preview.getByText('Документ создан: ADR-Тест.md')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.generations.at(-1))).toMatchObject({
    name: 'ADR-Тест', parentId: 'root',
  })
  await resetAnswer(page)
  await question.fill('Ещё ADR')
  await question.press('Enter')
  await finishWithDraft(page, 'generate', { document: { type: 'adr', text: '# Другой ADR' } })
  await preview.getByLabel('Имя файла').fill('Занято')
  await preview.getByRole('button', { name: 'Создать документ' }).click()
  await expect(preview.getByRole('alert')).toHaveText('Имя занято. Выберите другое.')
  await expect(preview.getByText('# Другой ADR')).toBeVisible()
})

test('diagram answer is validated before insertion and stages an edit preview', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByLabel('Режим').selectOption('diagram')
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Нарисуй схему')
  await question.press('Enter')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.questions.at(-1))).toMatchObject({ mode: 'diagram', engine: 'mermaid' })
  await finishWithDraft(page, 'diagram', { diagram: { engine: 'mermaid', code: 'flowchart LR\nA-->B' } })
  const preview = panel.getByRole('region', { name: 'Предпросмотр диаграммы' }).last()
  await expect(preview.getByRole('img', { name: 'Сгенерированная диаграмма' })).toBeVisible()
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.stagedEdits = [{ path: '00 Главная.md', revision: 'r1', before: 'текст\n', after: 'текст\n\n```mermaid\nflowchart LR\nA-->B\n```\n',
      diff: '--- a/00 Главная.md\n+++ b/00 Главная.md\n@@ -1 +1,5 @@\n текст\n+\n+```mermaid\n+flowchart LR\n+A-->B\n+```\n' }]
  })
  await preview.getByRole('button', { name: 'Подготовить вставку в документ' }).click()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.stages)).toHaveLength(1)
  const editPreview = preview.getByRole('region', { name: 'Предпросмотр правки' })
  await expect(editPreview.getByText('Было — станет')).toBeVisible()
  await editPreview.getByRole('button', { name: 'Подтвердить правку' }).click()
  await expect(editPreview.getByText('Записан')).toBeVisible()
  await resetAnswer(page)
  await question.fill('Сломанная схема')
  await question.press('Enter')
  await finishWithDraft(page, 'diagram', { diagram: { engine: 'mermaid', code: 'Ошибка\nA-->' } })
  await expect(preview.getByText('Ошибка синтаксиса диаграммы')).toBeVisible()
  await expect(preview.getByText('Вставка заблокирована', { exact: false })).toBeVisible()
  await expect(preview.getByRole('button', { name: 'Подготовить вставку в документ' })).toBeDisabled()
})

test('change review reads the version range and explains the diff', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByLabel('Режим').selectOption('change-review')
  await expect(panel.getByLabel('Область')).toBeDisabled()
  await panel.getByLabel('Базовая версия').selectOption('a'.repeat(40))
  await panel.getByLabel('Целевая версия').selectOption('b'.repeat(40))
  await panel.getByRole('button', { name: 'Показать состав файлов' }).click()
  await expect(panel.getByRole('list', { name: 'Состав диапазона' }).getByText('docs/a.md')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.ranges)).toHaveLength(1)
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Объясни изменения')
  await question.press('Enter')
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.questions.at(-1))).toMatchObject({
    mode: 'change-review', fromCommit: 'a'.repeat(40), toCommit: 'b'.repeat(40), scope: 'vault',
  })
  await finishWithDraft(page, 'change-review', { change: { files: [{ id: 'S1', path: 'docs/a.md', diff: '-old\n+new\n' }] } },
    'Изменился раздел документации.')
  const parts = panel.getByRole('region', { name: 'Части diff' })
  await expect(parts.getByText('docs/a.md')).toBeVisible()
  await parts.getByText('S1 · docs/a.md').click()
  await expect(parts.locator('pre')).toContainText('+new')
})

test('pastes separately copied Markdown from the clipboard into the live editor', async ({ page, context }) => {
  await context.grantPermissions(['clipboard-read', 'clipboard-write'])
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.evaluate(() => { Reflect.deleteProperty(navigator, 'clipboard') })
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await question.fill('Перенос блоков')
  await question.press('Enter')
  await expect(panel.getByRole('button', { name: 'Остановить' })).toBeVisible()
  const diagram = '```mermaid\nflowchart LR\nA --> B\n```'
  await page.evaluate(text => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.status = 'complete'
    mock.text = text
    mock.publish('answer.done', 'session1', 1, '')
  }, [secondTable, diagram, plantuml].join('\n\n'))
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Живой предпросмотр заметки' })
  await editor.press('Control+End')
  await editor.press('Enter')
  const tableButton = panel.getByRole('button', { name: 'Копировать таблицу', exact: true })
  const diagramButtons = panel.getByRole('button', { name: 'Копировать диаграмму', exact: true })
  for (const [button, source] of [[tableButton, secondTable], [diagramButtons.nth(0), diagram], [diagramButtons.nth(1), plantuml]] as const) {
    await button.click()
    await expect.poll(() => page.evaluate(async () => (await navigator.clipboard.readText()).replace(/\r\n/gu, '\n'))).toBe(source)
    await editor.press('Control+End')
    await editor.press('Control+v')
    if (source === secondTable) {
      const header = editor.getByRole('button', { name: 'Имя', exact: true })
      await expect(header).toBeVisible()
      await editor.press('Control+z')
      await expect(header).toHaveCount(0)
      await editor.press('Control+y')
      await expect(header).toBeVisible()
    }
    await editor.press('End')
    await editor.press('Enter')
    await editor.press('Enter')
  }
  await expect(editor.getByRole('button', { name: 'Учёт', exact: false })).toBeVisible()
  await expect(editor.getByRole('img', { name: 'Mermaid', exact: true })).toBeVisible()
  await expect(editor.getByRole('img', { name: 'PlantUML', exact: true })).toBeVisible()
  await editor.getByRole('button', { name: 'Учёт', exact: false }).click()
  const cell = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await cell.fill('Учёт 1')
  await cell.press('Enter')
  await expect(editor.getByRole('button', { name: 'Учёт 1', exact: true })).toBeVisible()
  await editor.press('Control+z')
  await editor.press('Control+End')
  await expect(editor.getByRole('button', { name: 'Учёт', exact: false })).toBeVisible()
  await editor.getByRole('img', { name: 'Mermaid', exact: true }).click()
  await expect(editor).toContainText('flowchart LR')
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const sourceEditor = page.getByRole('textbox', { name: 'Исходник заметки' })
  const text = (await sourceEditor.locator('.cm-line').allTextContents()).join('\n')
  for (const source of [secondTable, diagram, plantuml]) expect(text).toContain(source)
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).mock.requests)).toBe(1)
})
