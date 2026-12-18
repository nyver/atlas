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
  publish: (topic: string, sessionId: string, seq: number, text: string) => void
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
    function plan() {
      const json = JSON.stringify({ model: active.model, text: sources.map(item => item.text) })
      const id = ++planNumber
      return ok({ planId: `plan${id}`, digest: `digest${id}`, model: active.model, sources, total: 2, partial: false,
        expiresAt: Date.now() + 120000, preview: active.id === 'router' ? { provider: 'OpenRouter', system: 'Инструкция.',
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
      ListDir: () => ok({ items: [node], nextCursor: '', skipped: 0 }),
      ReadFile: () => ok(document),
      RefreshFile: () => ok({ ...document, revision: app.mock.revision }),
      SaveLayout: () => ok({}),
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
        if (app.mock.failure) return failure('NO_EVIDENCE', 'В базе нет подтверждения.')
        sources = request?.scope === 'selection' ? [{ ...source, draft: true }] : active.id === 'router' ? initialSources : [source]
        return plan()
      },
      Send: () => ok({ requestId: 'request' }),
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
        if (app.mock.holdConfirmation) {
          return new Promise(resolve => { app.mock.finishConfirmation = () => resolve(ok({ requestId: 'request' })) })
        }
        return ok({ requestId: 'request' })
      },
      AnswerSnapshot: () => ok({ requestId: 'request', seq: app.mock.seq, text: app.mock.text, status: app.mock.status,
        citedIds: app.mock.status === 'complete' ? ['S1'] : [], unknownIds: app.mock.status === 'complete' ? ['S99'] : [],
        code: '', retryAfter: '', finishReason: '' }),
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
  const mode = page.getByRole('combobox', { name: /^Режим/ })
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

test('A8 builds a page outline and inserts it as one undoable edit', async ({ page }) => {
  await page.setViewportSize({ width: 1440, height: 940 })
  await setup(page)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByRole('button', { name: 'Создать содержание' }).click()
  const question = panel.getByRole('textbox', { name: 'Вопрос' })
  await expect(question).toHaveValue(/иерархическое оглавление/)
  await expect(panel.getByLabel('Область')).toHaveValue('document')
  await question.press('Enter')
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).mock.questions[0]))
    .toMatchObject({ scope: 'document', scopeId: 'note', overview: true })
  await page.evaluate(() => {
    const { mock } = window as unknown as MockWindow
    mock.seq = 1
    mock.status = 'complete'
    mock.text = '- Учебная база [S1]\n  - Точный источник[S1]'
    mock.publish('answer.done', 'session1', 1, '')
  })
  const insert = panel.getByRole('button', { name: 'Вставить в документ' })
  await expect(insert).toBeVisible()
  await insert.click()
  const content = page.locator('.cm-content')
  await expect(content).toContainText('- Учебная база')
  await expect(content).toContainText('Точный источник')
  await expect(content).not.toContainText('[S1]')
  await page.keyboard.press('Control+z')
  await expect(content).not.toContainText('- Учебная база')
  await expect(content).toContainText('Учебная база')
  await page.keyboard.press('Control+y')
  await expect(content).toContainText('- Учебная база')
})
