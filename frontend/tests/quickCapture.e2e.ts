import { expect, test, type Page } from '@playwright/test'
import { projectCommand } from './menuHelpers'

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlasCapture: {
    calls: Array<Record<string, unknown>>
    failNext: boolean
    normalizeNext: boolean
    uncertainNext: boolean
    loseNext: boolean
  }
}

function localDate() {
  const now = new Date()
  const pad = (value: number) => String(value).padStart(2, '0')
  const yyyy = String(now.getFullYear())
  const mm = pad(now.getMonth() + 1)
  const dd = pad(now.getDate())
  return { yyyy, mm, dd, ymd: `${yyyy}-${mm}-${dd}` }
}

async function setup(page: Page) {
  await page.addInitScript(() => {
    const browser = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const fail = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: false } })
    const pad = (value: number) => String(value).padStart(2, '0')
    const today = () => {
      const now = new Date()
      const yyyy = String(now.getFullYear())
      const mm = pad(now.getMonth() + 1)
      const dd = pad(now.getDate())
      return {
        yyyy, mm, dd, ymd: `${yyyy}-${mm}-${dd}`,
        hh: pad(now.getHours()), min: pad(now.getMinutes()), ss: pad(now.getSeconds()),
      }
    }
    const expandMask = (mask: string) => {
      const date = today()
      return mask.replaceAll('YYYY', date.yyyy).replaceAll('MM', date.mm).replaceAll('DD', date.dd)
    }
    const appendBlock = (previous: string, addition: string) => {
      if (!previous) return addition
      if (previous.endsWith('\n\n')) return previous + addition
      if (previous.endsWith('\n')) return previous + '\n' + addition
      return previous + '\n\n' + addition
    }
    const validMask = (mask: string) => mask.includes('YYYY') && mask.includes('MM') && mask.includes('DD') &&
      mask.endsWith('.md') && !mask.includes('..') && !mask.includes('\\') && mask.startsWith('/') === false &&
      mask.split('/').every(part => part.length > 0)
    const state = {
      settings: { dailyMask: 'Daily/YYYY/MM/YYYY-MM-DD.md', dailyTemplate: '', captureDestination: 'inbox', hotkey: '' },
      autoSave: { enabled: true, delaySeconds: 2 },
      files: {} as Record<string, { text: string; revision: string }>,
      plans: {} as Record<string, { destination: string; path: string; exists: boolean; fileId: string; revision: string }>,
      operations: {} as Record<string, unknown>,
      rev: 0,
    }
    state.files['00 Главная.md'] = { text: '# Главная\n', revision: 'rev-0' }
    browser.atlasCapture = { calls: [], failNext: false, normalizeNext: false, uncertainNext: false, loseNext: false }
    let sessionCounter = 0
    const session = () => {
      sessionCounter++
      return {
        sessionId: 'session-' + sessionCounter, rootId: 'root', name: 'Учебная база', vaultId: 'vault',
        initialFileId: 'file:00 Главная.md', fts5: false,
        layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
      }
    }
    const nodeFor = (path: string, kind: 'directory' | 'note') => ({
      id: (kind === 'directory' ? 'dir:' : 'file:') + path,
      name: path.split('/').at(-1) ?? path, path, kind, readOnly: false,
    })
    const listDir = (parent: string) => {
      const directories = new Set<string>()
      const files: string[] = []
      for (const path of Object.keys(state.files)) {
        if (parent === '') {
          const parts = path.split('/')
          if (parts.length === 1) files.push(path)
          else directories.add(parts[0])
        } else if (path.startsWith(parent + '/')) {
          const parts = path.slice(parent.length + 1).split('/')
          if (parts.length === 1) files.push(path)
          else directories.add(parts[0])
        }
      }
      return {
        items: [
          ...[...directories].sort().map(name => nodeFor(parent ? parent + '/' + name : name, 'directory')),
          ...files.sort().map(path => nodeFor(path, 'note')),
        ],
        nextCursor: '', skipped: 0,
      }
    }
    const filePath = (value: unknown) => {
      const id = String(value ?? '')
      return id.startsWith('file:') ? id.slice(5) : id
    }
    const readFile = (request?: Record<string, unknown>) => {
      const path = filePath(request?.fileId)
      const file = state.files[path]
      if (!file) return fail('FILE_MISSING', 'Файл или папка больше недоступны.')
      return ok({
        fileId: 'file:' + path, path, text: file.text, revision: file.revision,
        bom: false, eol: 'LF', readOnly: false, finalNewline: true,
      })
    }
    const view = () => ({ settings: { ...state.settings }, hotkey: { configured: state.settings.hotkey, registered: false } })
    const noteResult = (path: string, created: boolean) => ok({
      node: nodeFor(path, 'note'), revision: state.files[path].revision, created,
    })
    const receiptFor = (path: string, created: boolean, fileId: string) => ({
      fileId, revision: state.files[path]?.revision ?? 'uncertain-revision', editSeq: 0,
      indexState: 'pendingRescan', path, created,
    })
    browser.go = { app: { App: {
      RecentProfiles: () => ok([]),
      ChooseVault: () => ok({ session: session(), cancelled: false }),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      OperationsJournal: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      AutoSaveSettings: () => ok({ ...state.autoSave }),
      SetAutoSaveSettings: request => {
        state.autoSave = { enabled: Boolean(request?.enabled), delaySeconds: Number(request?.delaySeconds) }
        return ok({ ...state.autoSave })
      },
      NotesSettings: () => ok(view()),
      SetNotesSettings: request => {
        const mask = String(request?.dailyMask ?? '')
        if (!validMask(mask)) {
          return fail('INVALID_DAILY_MASK', 'Маска должна содержать YYYY, MM, DD, разделитель / и имя файла .md внутри базы.')
        }
        state.settings = {
          dailyMask: mask, dailyTemplate: String(request?.dailyTemplate ?? ''),
          captureDestination: String(request?.captureDestination ?? 'inbox'), hotkey: String(request?.hotkey ?? ''),
        }
        return ok(view())
      },
      ListTemplates: () => ok([
        { id: 'builtin:adr', name: 'ADR.md', title: 'ADR', source: 'builtin', revision: 'builtin-r' },
      ]),
      ListDir: request => {
        const id = String(request?.dirId ?? 'root')
        const parent = id === 'root' ? '' : id.startsWith('dir:') ? id.slice(4) : ''
        return ok(listDir(parent))
      },
      ReadFile: readFile,
      RefreshFile: readFile,
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      SaveFile: request => {
        const path = filePath(request?.fileId)
        state.rev++
        const revision = 'rev-' + state.rev
        state.files[path] = { text: String(request?.text ?? ''), revision }
        return ok({ fileId: 'file:' + path, revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
      OpenToday: () => {
        const path = expandMask(state.settings.dailyMask)
        const existed = Object.prototype.hasOwnProperty.call(state.files, path)
        if (!existed) {
          state.rev++
          state.files[path] = { text: '', revision: 'rev-' + state.rev }
        }
        return noteResult(path, !existed)
      },
      PrepareCapture: request => {
        const operationId = String(request?.operationId ?? '')
        const destination = String(request?.destination ?? '')
        const existing = state.plans[operationId]
        if (existing && existing.destination !== destination) return fail('INVALID_OPERATION', 'Параметры операции недействительны.')
        if (existing) {
          return ok({
            destination, path: existing.path, exists: existing.exists,
            fileId: existing.fileId || undefined, revision: existing.revision || undefined,
          })
        }
        const date = today()
        const path = destination === 'inbox'
          ? `Inbox/${date.ymd}_${date.hh}-${date.min}-${date.ss}-${operationId}.md`
          : expandMask(state.settings.dailyMask)
        const file = state.files[path]
        const plan = {
          destination, path, exists: !!file, fileId: file ? 'file:' + path : '',
          revision: file?.revision ?? '',
        }
        state.plans[operationId] = plan
        return ok({
          destination, path, exists: plan.exists,
          fileId: plan.fileId || undefined, revision: plan.revision || undefined,
        })
      },
      CaptureText: (request?: Record<string, unknown>) => {
        const operationId = String(request?.operationId ?? '')
        const destination = String(request?.destination ?? '')
        const text = String(request?.text ?? '')
        const normalizeEol = String(request?.normalizeEol ?? '')
        browser.atlasCapture.calls.push({ operationId, destination, text, normalizeEol })
        const plan = state.plans[operationId]
        if (!plan || plan.destination !== destination) return fail('INVALID_OPERATION', 'Параметры операции недействительны.')
        if (browser.atlasCapture.normalizeNext) {
          if (!normalizeEol) return fail('NORMALIZATION_REQUIRED', 'Выберите окончания строк LF или CRLF.')
          browser.atlasCapture.normalizeNext = false
        }
        if (browser.atlasCapture.failNext) {
          browser.atlasCapture.failNext = false
          return fail('NAME_TAKEN', 'Это имя уже занято.')
        }
        if (browser.atlasCapture.uncertainNext) {
          browser.atlasCapture.uncertainNext = false
          state.operations[operationId] = {
            status: 'uncertain',
            receipt: { fileId: plan.fileId, revision: 'uncertain-revision', editSeq: 0, indexState: '', path: plan.path, created: false },
          }
          throw new Error('response lost')
        }
        const current = state.files[plan.path]
        if (plan.exists) {
          if (!current || current.revision !== plan.revision) return fail('REVISION_CONFLICT', 'Файл изменился с момента открытия.')
        } else if (current) {
          return fail('REVISION_CONFLICT', 'Файл изменился с момента открытия.')
        }
        const created = !plan.exists
        const content = created ? text : appendBlock(current!.text, text)
        state.rev++
        state.files[plan.path] = { text: content, revision: 'rev-' + state.rev }
        state.operations[operationId] = { status: 'saved', receipt: receiptFor(plan.path, created, 'file:' + plan.path) }
        if (browser.atlasCapture.loseNext) {
          browser.atlasCapture.loseNext = false
          throw new Error('response lost')
        }
        return noteResult(plan.path, created)
      },
      GetOperation: request => {
        const operationId = String(request?.operationId ?? '')
        return ok(state.operations[operationId] ?? { status: 'unknown' })
      },
    } } }
  })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Главная' })).toBeVisible()
}

test('T45 форма захвата, клавиатура, разовая смена назначения, отказ, нормализация и возврат фокуса', async ({ page }) => {
  const date = localDate()
  const dailyPath = `Daily/${date.yyyy}/${date.mm}/${date.ymd}.md`
  await setup(page)

  await projectCommand(page, 'Настройки заметок')
  const settings = page.locator('dialog.notes-settings-dialog')
  await settings.getByLabel('Назначение захвата').selectOption('today')
  await settings.getByRole('button', { name: 'Сохранить настройки' }).click()
  await expect(settings.getByRole('status').filter({ hasText: 'Настройки заметок сохранены.' })).toBeVisible()
  await settings.getByRole('button', { name: 'Закрыть' }).click()

  const projectTrigger = page.getByRole('button', { name: 'Проект', exact: true })
  await projectCommand(page, 'Быстрый захват')
  const dialog = page.locator('dialog.capture-dialog')
  const textarea = dialog.getByLabel('Текст захвата')
  const destination = dialog.getByLabel('Назначение')
  await expect(dialog).toBeVisible()
  await expect(textarea).toBeFocused()
  await expect(destination).toHaveValue('today')
  const submit = dialog.getByRole('button', { name: 'Сохранить', exact: true })
  await expect(submit).toBeDisabled()
  await textarea.fill('   \n  ')
  await expect(submit).toBeDisabled()

  await textarea.fill('первая строка')
  await textarea.press('Enter')
  await page.keyboard.type('вторая строка')
  await expect(textarea).toHaveValue('первая строка\nвторая строка')
  await textarea.press('Control+Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Захват сохранён: ' + dailyPath })).toBeVisible()
  await expect(page.getByRole('button', { name: '00 Главная.md — Сохранено' })).toBeVisible()
  await expect(page.locator('nav.tree').getByRole('button', { name: 'Daily' })).toBeVisible()

  // A one-off destination is not persisted.
  await projectCommand(page, 'Быстрый захват')
  await expect(destination).toHaveValue('today')
  await destination.selectOption('inbox')
  await textarea.fill('мысль в inbox')
  await textarea.press('Control+Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Захват сохранён: Inbox/' })).toBeVisible()
  await expect(page.locator('nav.tree').getByRole('button', { name: 'Inbox' })).toBeVisible()
  await projectCommand(page, 'Быстрый захват')
  await expect(destination).toHaveValue('today')
  await expect(textarea).toHaveValue('')

  // Escape cancels without writing and returns focus to the visible menu button.
  await textarea.fill('отмена')
  const callsBeforeCancel = await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)
  await textarea.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(projectTrigger).toBeFocused()
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)).toBe(callsBeforeCancel)

  // Failure keeps the input and allows retry.
  await projectCommand(page, 'Быстрый захват')
  await textarea.fill('важный текст')
  await page.evaluate(() => { (window as unknown as MockWindow).atlasCapture.failNext = true })
  await textarea.press('Control+Enter')
  await expect(dialog.getByRole('alert')).toContainText('Это имя уже занято.')
  await expect(dialog).toBeVisible()
  await expect(textarea).toHaveValue('важный текст')
  await textarea.press('Control+Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Захват сохранён: ' + dailyPath })).toBeVisible()

  // Mixed line endings prompt for explicit normalization.
  await projectCommand(page, 'Быстрый захват')
  await textarea.fill('смешанный файл')
  await page.evaluate(() => { (window as unknown as MockWindow).atlasCapture.normalizeNext = true })
  await textarea.press('Control+Enter')
  await expect(dialog.getByRole('button', { name: 'Сохранить с LF' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Сохранить с CRLF' }).click()
  await expect(dialog).toBeHidden()
  const lastCall = await page.evaluate(() => {
    const calls = (window as unknown as MockWindow).atlasCapture.calls
    return calls[calls.length - 1]
  })
  expect(lastCall).toMatchObject({ destination: 'today', text: 'смешанный файл', normalizeEol: 'CRLF' })

  // Lost response after write is reconciled through GetOperation without a second write.
  await projectCommand(page, 'Быстрый захват')
  await textarea.fill('потерянный ответ')
  const beforeLost = await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)
  await page.evaluate(() => { (window as unknown as MockWindow).atlasCapture.loseNext = true })
  await textarea.press('Control+Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Захват сохранён: ' + dailyPath })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)).toBe(beforeLost + 1)
})

test('T46 согласование с вкладками, автосохранением, неопределённым исходом и закрытием базы', async ({ page }) => {
  const date = localDate()
  const dailyPath = `Daily/${date.yyyy}/${date.mm}/${date.ymd}.md`
  await setup(page)

  await projectCommand(page, 'Открыть сегодня')
  await expect(page.getByRole('status').filter({ hasText: 'Создана дневная заметка: ' + dailyPath })).toBeVisible()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(editor).toContainText('')
  await projectCommand(page, 'Быстрый захват')
  const dialog = page.locator('dialog.capture-dialog')
  const textarea = dialog.getByLabel('Текст захвата')
  const destination = dialog.getByLabel('Назначение')
  await destination.selectOption('today')
  await textarea.fill('чистый захват')
  await textarea.press('Control+Enter')
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Захват сохранён: ' + dailyPath })).toBeVisible()
  await expect(editor).toContainText('чистый захват')
  await expect(page.locator('.tabs .tab').filter({ hasText: date.ymd + '.md' })).toHaveCount(1)

  // Dirty target blocks the send; the form stays open (non-modal) while autosave resolves the buffer.
  await editor.click()
  await editor.press('End')
  await page.keyboard.type('-автоправка')
  await projectCommand(page, 'Быстрый захват')
  await destination.selectOption('today')
  await textarea.fill('после автосохранения')
  await textarea.press('Control+Enter')
  await expect(dialog.getByRole('alert')).toContainText('несохранённые правки')
  await expect(dialog).toBeVisible()
  await expect(textarea).toHaveValue('после автосохранения')
  await expect(page.getByRole('button', { name: date.ymd + '.md — Сохранено' })).toBeVisible({ timeout: 8000 })
  await textarea.press('Control+Enter')
  await expect(dialog).toBeHidden()
  await expect(editor).toContainText('-автоправка')
  await expect(editor).toContainText('после автосохранения')

  // Pending unresolved result keeps the input, shows the path and does not duplicate text.
  await projectCommand(page, 'Быстрый захват')
  await destination.selectOption('today')
  await textarea.fill('неизвестный исход')
  await page.evaluate(() => { (window as unknown as MockWindow).atlasCapture.uncertainNext = true })
  const callsBeforeUncertain = await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)
  await textarea.press('Control+Enter')
  await expect(dialog.getByRole('alert')).toContainText('не определён')
  await expect(dialog.getByRole('alert')).toContainText(dailyPath)
  await expect(textarea).toHaveValue('неизвестный исход')
  await expect(textarea).toHaveAttribute('readonly', '')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)).toBe(callsBeforeUncertain + 1)
  await expect(dialog.getByRole('button', { name: 'Сверить результат' })).toBeVisible()

  // Closing the vault with an unresolved draft asks to return or explicitly discard it.
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toBeHidden()
  await projectCommand(page, 'Быстрый захват')
  await textarea.fill('несохранённый текст захвата')
  await destination.selectOption('inbox')
  await projectCommand(page, 'Закрыть базу')
  const modal = page.getByRole('dialog').filter({ hasText: 'Несохранённый захват' })
  await expect(modal.getByRole('heading', { name: 'Несохранённый захват' })).toBeVisible()
  await modal.getByRole('button', { name: 'Вернуться к вводу' }).click()
  await expect(modal).toBeHidden()
  await expect(dialog).toBeVisible()
  await expect(textarea).toHaveValue('несохранённый текст захвата')
  await expect(textarea).toBeFocused()
  await projectCommand(page, 'Закрыть базу')
  await expect(modal.getByRole('heading', { name: 'Несохранённый захват' })).toBeVisible()
  await modal.getByRole('button', { name: 'Отбросить текст' }).click()
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await expect(dialog).toHaveCount(0)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlasCapture.calls.length)).toBe(callsBeforeUncertain + 1)
})
