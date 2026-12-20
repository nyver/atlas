import { expect, test, type Page } from '@playwright/test'

type FileSeed = { id?: string; path: string; text: string; readOnly?: boolean }
type LayoutSeed = {
  tabs?: { fileId: string; mode: string; editorScroll: number; previewScroll: number; cursor?: number; selectionAnchor?: number }[]
  activeId?: string
  sidebarWidth?: number
  assistantWidth?: number
  missing?: string[]
  assistantDraft?: { question: string; mode: string }
}
type DraftSeed = { id: string; path: string; text: string; editSeq: number; baseRevision: string }
type VaultSeed = {
  id: string
  name: string
  files?: FileSeed[]
  layout?: LayoutSeed
  draft?: DraftSeed
  autoSave?: { enabled: boolean; delaySeconds: number }
}

interface SetupOptions {
  vaults?: VaultSeed[]
  initialVault?: string
  gitOutcome?: unknown
  batchPending?: boolean
}

interface MockFile { id: string; path: string; text: string; revision: string; readOnly: boolean }
interface MockLayout {
  tabs: { fileId: string; mode: string; editorScroll: number; previewScroll: number; cursor: number; selectionAnchor: number }[]
  activeId: string
  sidebarWidth: number
  assistantWidth: number
  missing: string[]
  assistantDraft: { question: string; mode: string }
}
interface MockVault {
  id: string
  name: string
  files: MockFile[]
  layout: MockLayout
  draft?: DraftSeed
  autoSave: { enabled: boolean; delaySeconds: number }
}
interface MockState {
  vaults: MockVault[]
  activeVault: string
  sessions: Record<string, string>
  counter: number
  currentSession: string
  files: Record<string, MockFile>
  layoutWrites: number
  saves: Record<string, unknown>[]
  closed: number
  flushCalls: number
  batchPending: boolean
  gitOutcome?: unknown
  external?: { vaultId: string; fileId: string; text: string; revision: string }
}
interface FixtureWindow {
  atlas: MockState
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
}

async function setup(page: Page, options: SetupOptions = {}) {
  const seeds = options.vaults ?? [{ id: 'v1', name: 'Первая', files: [{ path: 'Заметка.md', text: '# Заметка\n' }] }]
  const fullOptions = { ...options, vaults: seeds, initialVault: options.initialVault ?? seeds[0]!.id }
  await page.addInitScript(options => {
    const bridge = window as unknown as FixtureWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const vaults: MockVault[] = options.vaults.map(seed => {
      const files = (seed.files ?? [{ path: 'Заметка.md', text: '# Заметка\n' }]).map((file, index) => ({
        id: file.id ?? `f${index + 1}`, path: file.path, text: file.text, revision: `r${index + 1}`, readOnly: !!file.readOnly,
      }))
      const layout = seed.layout
      return {
        id: seed.id, name: seed.name, files,
        layout: {
          tabs: (layout?.tabs ?? []).map(tab => ({
            fileId: tab.fileId, mode: tab.mode, editorScroll: tab.editorScroll, previewScroll: tab.previewScroll,
            cursor: tab.cursor ?? 0, selectionAnchor: tab.selectionAnchor ?? tab.cursor ?? 0,
          })),
          activeId: layout?.activeId ?? '', sidebarWidth: layout?.sidebarWidth ?? 280,
          assistantWidth: layout?.assistantWidth ?? 360, missing: layout?.missing ?? [],
          assistantDraft: layout?.assistantDraft ?? { question: '', mode: 'question' },
        },
        draft: seed.draft,
        autoSave: seed.autoSave ?? { enabled: false, delaySeconds: 5 },
      }
    })
    const state: MockState = bridge.atlas = {
      vaults, activeVault: options.initialVault, sessions: {}, counter: 0, currentSession: '',
      files: {}, layoutWrites: 0, saves: [], closed: 0, flushCalls: 0, batchPending: !!options.batchPending,
      gitOutcome: options.gitOutcome,
    }
    const vault = () => {
      const id = state.sessions[state.currentSession] ?? state.activeVault
      return state.vaults.find(item => item.id === id) ?? state.vaults[0]!
    }
    const doc = (file: MockFile) => ({
      fileId: file.id, path: file.path, text: file.text, revision: file.revision,
      bom: false, eol: 'LF', finalNewline: true, readOnly: file.readOnly, readOnlyReason: '',
    })
    const open = (id: string) => {
      const selected = state.vaults.find(item => item.id === id)
      if (!selected) return ok({ cancelled: true })
      state.activeVault = id
      const sessionId = `session-${++state.counter}`
      state.currentSession = sessionId
      state.sessions[sessionId] = id
      const first = selected.layout.activeId || selected.files[0]?.id || ''
      return ok({ cancelled: false, session: {
        sessionId, vaultId: selected.id, name: selected.name, rootId: 'root', initialFileId: first, fts5: false,
        layout: JSON.parse(JSON.stringify(selected.layout)),
      } })
    }
    const assistantSettings = () => ({
      mode: 'LOCAL_ONLY', profileId: 'local', baseUrl: 'http://127.0.0.1:8080/v1', model: 'test-model',
      contextTokens: 4096, outputTokens: 512, externalAllowDirs: [], externalDenyPaths: [], hasSecret: false,
      profiles: [
        { id: 'local', baseUrl: 'http://127.0.0.1:8080/v1', model: 'test-model', contextTokens: 4096, outputTokens: 512, hasSecret: false },
        { id: 'router', baseUrl: '', model: 'test-model', contextTokens: 4096, outputTokens: 512, hasSecret: false },
      ],
    })
    const batchStatus = () => ({
      pending: state.batchPending, paths: state.batchPending ? [vault().files[0]!.path] : [],
      operationId: state.batchPending ? 'op-batch' : undefined,
      path: state.batchPending ? vault().files[0]!.path : undefined,
    })
    bridge.go = { app: { App: {
      RecentProfiles: () => ok(state.vaults.map(item => ({ vaultId: item.id, name: item.name, lastOpened: '2026-12-18T00:00:00Z' }))),
      ChooseVault: () => open(state.activeVault),
      OpenRecent: request => open(String(request?.vaultId)),
      CloseVault: () => { state.closed++; return ok({}) },
      AutoSaveSettings: () => ok({ ...vault().autoSave }),
      SetAutoSaveSettings: request => {
        const current = vault()
        current.autoSave = { enabled: !!request?.enabled, delaySeconds: Number(request?.delaySeconds) }
        return ok({ ...current.autoSave })
      },
      ListDir: () => ok({ items: vault().files.map(file => ({
        id: file.id, path: file.path, name: file.path.split('/').at(-1), kind: 'note', readOnly: file.readOnly,
      })), nextCursor: '', skipped: 0 }),
      ReadFile: request => {
        const file = vault().files.find(item => item.id === request?.fileId)
        return file ? ok(doc(file)) : { ok: false, error: { code: 'FILE_MISSING', message: 'Файл недоступен.', retryable: false } }
      },
      RefreshFile: request => {
        const current = vault()
        const external = state.external
        if (external && external.vaultId === current.id && external.fileId === request?.fileId) {
          return ok({ fileId: external.fileId, path: current.files[0]!.path, text: external.text, revision: external.revision,
            bom: false, eol: 'LF', finalNewline: true, readOnly: false, readOnlyReason: '' })
        }
        const file = current.files.find(item => item.id === request?.fileId)
        return file ? ok(doc(file)) : { ok: false, error: { code: 'FILE_MISSING', message: 'Файл недоступен.', retryable: false } }
      },
      SaveFile: request => {
        const current = vault()
        const file = current.files.find(item => item.id === request?.fileId) ?? current.files[0]!
        state.saves.push({ ...request })
        file.text = String(request?.text)
        file.revision += '-saved'
        return ok({ fileId: file.id, revision: file.revision, editSeq: request?.editSeq, indexState: 'pendingRescan',
          autoCommit: state.gitOutcome })
      },
      GetOperation: request => {
        if (request?.operationId === 'op-batch') {
          return ok({ status: 'saved', receipt: { fileId: 'f1', revision: 'r-batch', editSeq: 1, indexState: '',
            autoCommit: { status: 'committed', oid: 'b'.repeat(40) } } })
        }
        return ok({ status: 'unknown' })
      },
      AutoCommitBatch: () => ok(batchStatus()),
      FlushAutoCommitBatch: () => {
        state.flushCalls++
        state.batchPending = false
        return ok({ pending: false, paths: [vault().files[0]!.path], operationId: 'op-batch', path: vault().files[0]!.path })
      },
      SaveLayout: request => {
        state.layoutWrites++
        const current = vault()
        const layout = JSON.parse(JSON.stringify(request?.layout ?? {}))
        current.layout = {
          tabs: layout.tabs ?? [], activeId: layout.activeId ?? '', sidebarWidth: layout.sidebarWidth ?? 280,
          assistantWidth: layout.assistantWidth ?? 360, missing: [], assistantDraft: layout.assistantDraft ?? { question: '', mode: 'question' },
        }
        return ok({})
      },
      ListDrafts: () => {
        const current = vault()
        return ok({
          drafts: current.draft ? [{
            draft: { ...current.draft, checksum: 'checksum' },
            disk: doc(current.files[0]!), status: 'restore',
          }] : [],
          uncertain: [], unreadable: 0,
        })
      },
      RestoreDraft: () => {
        const current = vault()
        const draft = current.draft!
        const disk = current.files.find(file => file.path === draft.path) ?? current.files[0]!
        return ok({ draft: { ...draft, checksum: 'checksum' }, disk: doc(disk), status: 'restore' })
      },
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      ResolveDraft: () => ok({}),
      OperationsJournal: () => ok([]),
      JobStatus: () => ok({ jobId: 'job', state: 'ready', available: false, partial: false, running: false,
        scanned: 0, indexed: 0, failed: 0, skipped: 0, generation: 1, seq: 1, code: '' }),
      GitSettings: () => ok({ root: 'C:\\Vault', available: false, exists: false, parent: '', trusted: false,
        remoteEnabled: false, initBranch: 'main', readOnly: false, autoCommit: false, autoCommitAll: false,
        autoCommitTemplate: '{file}' }),
      ModelSettings: () => ok(assistantSettings()),
      HistoryStatus: () => ok({ available: true, noticeRequired: false, chats: 0 }),
      AcknowledgeHistoryNotice: () => ok({}),
      ListChats: () => ok({ chats: [], nextCursor: '' }),
      NewChat: () => ok({ id: 'chat-1', version: 1, title: 'Новый чат', pinned: false, createdAt: 1, updatedAt: 1, lastOrdinal: 0 }),
      ListChatExchanges: () => ok({ exchanges: [], nextCursor: '' }),
      RenameChat: request => ok({ id: request?.chatId, version: 2, title: request?.title, pinned: false, createdAt: 1, updatedAt: 2, lastOrdinal: 0 }),
      PinChat: request => ok({ id: request?.chatId, version: 2, title: 'Новый чат', pinned: !!request?.pinned, createdAt: 1, updatedAt: 2, lastOrdinal: 0 }),
      DeleteChat: () => ok({}),
      SearchChats: () => ok({ hits: [], nextCursor: '' }),
      SetAnswerFeedback: () => ok({}),
      SetSourceFeedback: () => ok({}),
      EditOperations: () => ok([]),
      RetrySaveAnswer: () => ok({}),
      ListCommands: () => ok([]),
      PrepareQuestion: request => ok({ planId: 'plan-1', digest: 'd'.repeat(64), model: 'test-model', total: 0,
        partial: false, expiresAt: Date.now() + 60000, sources: [], mode: request?.mode ?? 'question' }),
      Send: () => ok({ requestId: 'answer-1' }),
      AnswerSnapshot: () => ok({ requestId: 'answer-1', seq: 1, status: 'complete', text: 'Ответ модели.',
        code: '', finishReason: 'stop', retryAfter: '', citedIds: [], unknownIds: [] }),
      CancelQuestion: () => ok({}),
      Stop: () => ok({}),
    } } }
  }, fullOptions)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.locator('.workspace')).toBeVisible()
}

async function reopenRecent(page: Page, name: string) {
  await page.getByRole('button', { name: new RegExp('^' + name) }).click()
  await expect(page.locator('.workspace')).toBeVisible()
}

test('настраивает автосохранение, показывает единый статус вкладки и не зависит от Git', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Настройки', exact: true }).click()
  let dialog = page.getByRole('dialog', { name: 'Настройки автосохранения' })
  const toggle = dialog.getByRole('checkbox', { name: 'Автосохранение после паузы ввода' })
  const delay = dialog.getByLabel('Задержка, с')
  await expect(toggle).not.toBeChecked()
  await expect(delay).toHaveValue('5')
  await toggle.check()
  await delay.fill('2')
  await dialog.getByRole('button', { name: 'Сохранить настройки' }).click()
  await expect(dialog.getByText('Настройки автосохранения сохранены.')).toBeVisible()
  await dialog.getByRole('button', { name: 'Закрыть' }).click()
  await page.getByRole('button', { name: 'Настройки', exact: true }).click()
  dialog = page.getByRole('dialog', { name: 'Настройки автосохранения' })
  await expect(dialog.getByRole('checkbox', { name: 'Автосохранение после паузы ввода' })).toBeChecked()
  await expect(dialog.getByLabel('Задержка, с')).toHaveValue('2')
  await dialog.getByRole('button', { name: 'Закрыть' }).click()

  await page.evaluate(() => {
    (window as unknown as FixtureWindow).atlas.gitOutcome = {
      status: 'skipped', failure: { code: 'GIT_STAGED', message: 'В индексе уже есть изменения.', retryable: false },
    }
  })
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const status = page.locator('.statusbar [role="status"][data-save-status]')
  await expect(status).toHaveText('Сохранено')
  await expect(page.locator('.tabs').getByRole('button', { name: 'Заметка.md — Сохранено' })).toBeVisible()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.press('Control+End')
  await page.keyboard.insertText(' правка')
  await expect(status).toHaveText('Есть изменения')
  await expect(page.locator('.tabs').getByRole('button', { name: 'Заметка.md — Есть изменения' })).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as FixtureWindow).atlas.saves.length), { timeout: 6000 }).toBe(1)
  const saved = await page.evaluate(() => (window as unknown as FixtureWindow).atlas.saves[0])
  expect(saved).toMatchObject({ auto: true })
  expect(String(saved?.text)).toContain('правка')
  await expect(status).toHaveText('Сохранено')
  await expect(page.getByText(/Автокоммит пропущен/)).toBeVisible()

  await page.evaluate(() => {
    const state = (window as unknown as FixtureWindow).atlas
    state.external = { vaultId: 'v1', fileId: 'f1', text: '# Заметка\nвнешняя версия', revision: 'r-external' }
    window.dispatchEvent(new Event('focus'))
  })
  await expect(status).toHaveText('Файл изменён извне')
  await expect(page.locator('.tabs').getByRole('button', { name: 'Заметка.md — Файл изменён извне' })).toBeVisible()
  await expect(page.getByText('Версия на диске изменилась. Заметка обновлена.')).toBeVisible()
  await expect(page.getByText(/Автокоммит пропущен/)).toBeVisible()
})

test('предлагает дождаться пакет автокоммита или закрыть базу без него', async ({ page }) => {
  await setup(page, { batchPending: true })
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  let dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Незавершённый автокоммит' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Закрыть без него' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  expect(await page.evaluate(() => {
    const state = (window as unknown as FixtureWindow).atlas
    return { closed: state.closed, flush: state.flushCalls }
  })).toEqual({ closed: 1, flush: 0 })

  await page.evaluate(() => { (window as unknown as FixtureWindow).atlas.batchPending = true })
  await reopenRecent(page, 'Первая')
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Незавершённый автокоммит' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Дождаться коммита' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  expect(await page.evaluate(() => {
    const state = (window as unknown as FixtureWindow).atlas
    return { closed: state.closed, flush: state.flushCalls }
  })).toEqual({ closed: 2, flush: 1 })
})

test('периодически пишет раскладку и после перезапуска восстанавливает курсор, прокрутку и вопрос ассистента', async ({ page }) => {
  const lines = Array.from({ length: 80 }, (_, index) => `Строка ${index + 1}`).join('\n')
  const text = `# Заметка\n\n${lines}\n`
  await setup(page, {
    vaults: [{ id: 'v1', name: 'Первая', files: [{ path: 'Заметка.md', text }] }],
  })
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.press('Control+Home')
  for (let index = 0; index < 5; index++) await editor.press('ArrowRight')
  await page.locator('.cm-scroller').evaluate(element => {
    element.scrollTop = 200
    element.dispatchEvent(new Event('scroll'))
  })
  await expect.poll(() => page.evaluate(() => (window as unknown as FixtureWindow).atlas.layoutWrites), { timeout: 7000 }).toBeGreaterThan(0)
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const panel = page.getByRole('complementary', { name: 'Ассистент' })
  await panel.getByLabel('Вопрос', { exact: true }).fill('Черновик перед перезапуском')
  await panel.getByRole('combobox', { name: 'Режим', exact: true }).selectOption('review')
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  const persisted = await page.evaluate(() => {
    const state = (window as unknown as FixtureWindow).atlas
    return state.vaults[0]!.layout
  })
  expect(persisted.tabs[0]).toMatchObject({ mode: 'edit', cursor: 5 })
  expect(persisted.assistantDraft).toEqual({ question: 'Черновик перед перезапуском', mode: 'review' })

  await reopenRecent(page, 'Первая')
  await expect(page.getByRole('textbox', { name: 'Исходник заметки' })).toBeVisible()
  await expect.poll(() => page.locator('.cm-scroller').evaluate(element => element.scrollTop)).toBe(200)
  const restoredEditor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await restoredEditor.focus()
  await page.keyboard.insertText('X')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as FixtureWindow).atlas.vaults[0]!.files[0]!.text.slice(0, 10)))
    .toBe('# ЗамXетка')
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const restoredPanel = page.getByRole('complementary', { name: 'Ассистент' })
  await expect(restoredPanel.getByLabel('Вопрос', { exact: true })).toHaveValue('Черновик перед перезапуском')
  await expect(restoredPanel.getByRole('combobox', { name: 'Режим', exact: true })).toHaveValue('review')
})

test('ограничивает восстановленную позицию курсора длиной принятого черновика', async ({ page }) => {
  const draftText = 'Черновик для восстановления каретки'
  await setup(page, {
    vaults: [{
      id: 'v1', name: 'Первая', files: [{ path: 'Заметка.md', text: 'короткий' }],
      layout: {
        tabs: [{ fileId: 'f1', mode: 'edit', editorScroll: 0, previewScroll: 0, cursor: 99999, selectionAnchor: 99999 }],
        activeId: 'f1', assistantDraft: { question: '', mode: 'question' },
      },
      draft: { id: 'draft-1', path: 'Заметка.md', text: draftText, editSeq: 2, baseRevision: 'r1' },
    }],
  })
  await page.getByRole('button', { name: 'Восстановить в редакторе' }).click()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(editor).toContainText(draftText)
  await editor.focus()
  await page.keyboard.insertText('X')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as FixtureWindow).atlas.vaults[0]!.files[0]!.text))
    .toBe(draftText + 'X')
  await expect(page.getByRole('alert')).toHaveCount(0)
})

test('восстанавливает черновик вопроса после перезапуска, очищает после отправки и изолирует между базами', async ({ page }) => {
  await setup(page, {
    vaults: [
      {
        id: 'v1', name: 'Первая', files: [{ path: 'Заметка.md', text: '# Заметка\n' }],
        layout: { tabs: [], assistantDraft: { question: 'Черновик первой базы', mode: 'review' } },
      },
      {
        id: 'v2', name: 'Вторая', files: [{ path: 'Другая.md', text: '# Другая\n' }],
        layout: { tabs: [], assistantDraft: { question: '', mode: 'question' } },
      },
    ],
  })
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  let panel = page.getByRole('complementary', { name: 'Ассистент' })
  await expect(panel.getByLabel('Вопрос', { exact: true })).toHaveValue('Черновик первой базы')
  await expect(panel.getByRole('combobox', { name: 'Режим', exact: true })).toHaveValue('review')

  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  await reopenRecent(page, 'Вторая')
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  panel = page.getByRole('complementary', { name: 'Ассистент' })
  await expect(panel.getByLabel('Вопрос', { exact: true })).toHaveValue('')
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  await reopenRecent(page, 'Первая')
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  panel = page.getByRole('complementary', { name: 'Ассистент' })
  await expect(panel.getByLabel('Вопрос', { exact: true })).toHaveValue('Черновик первой базы')
  await panel.getByRole('combobox', { name: 'Режим', exact: true }).selectOption('question')
  await panel.getByRole('button', { name: 'Задать вопрос' }).click()
  await expect(panel.getByText('Ответ модели.')).toBeVisible()
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as FixtureWindow).atlas.vaults[0]!.layout.assistantDraft.question)).toBe('')
  await reopenRecent(page, 'Первая')
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  panel = page.getByRole('complementary', { name: 'Ассистент' })
  await expect(panel.getByLabel('Вопрос', { exact: true })).toHaveValue('')
})
