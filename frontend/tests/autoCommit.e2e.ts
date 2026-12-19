import { expect, test, type Page } from '@playwright/test'

type Fixture = {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlas: { status: string; lost: boolean; blocked: boolean; saves: number; cancel: number; closed: number; settingsRejected: boolean }
}

async function setup(page: Page, initial = '# Проект\n') {
  await page.addInitScript(initial => {
    const bridge = window as unknown as Fixture
    const ok = (value: unknown) => ({ ok: true, value })
    const failure = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: false } })
    const path = 'Проект.md'
    const defaults = '{date} {time}'
    let enabled = false
    let all = false
    let template = defaults
    let text = initial
    let revision = 'r1'
    let head = 'a'.repeat(40)
    let receipt: Record<string, unknown> | undefined
    const state = bridge.atlas = { status: 'pending', lost: false, blocked: false, saves: 0, cancel: 0, closed: 0, settingsRejected: false }
    const settings = () => ({ available: true, exists: true, trusted: true, remoteEnabled: false, readOnly: false,
      root: 'C:\\Atlas-Fixture\\' + 'LongFolderName'.repeat(35), parent: '', initBranch: 'main',
      autoCommit: enabled, autoCommitAll: all, autoCommitTemplate: template })
    const doc = () => ok({ fileId: 'note', path, text, revision, eol: 'LF', readOnly: false, finalNewline: true })
    const status = () => {
      if (state.status === 'committed') {
        head = 'b'.repeat(40)
        return { status: state.status, oid: head }
      }
      if (state.status === 'failed') return { status: state.status, staged: true, failure: failure('GIT_REJECTED', 'Git отклонил команду.').error }
      if (state.status === 'skipped') return { status: state.status, failure: failure('GIT_STAGED', 'В индексе уже есть изменения.').error }
      return { status: 'pending' }
    }
    bridge.go = { app: { App: {
      RecentProfiles: () => ok([]),
      ChooseVault: () => ok({ cancelled: false, session: {
        sessionId: `session-${state.closed}`, rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: 'note', fts5: false,
        layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 },
      } }),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      OperationsJournal: () => ok([]),
      ListDir: () => ok({ items: [{ id: 'note', path, name: path, kind: 'note' }], nextCursor: '', skipped: 0 }),
      ReadFile: doc, RefreshFile: doc, PutDraft: () => ok({}), SaveLayout: () => ok({}),
      GitSettings: () => ok(settings()),
      GitStatus: () => ok({ id: state.status, head,
        branch: 'main', upstream: '', ahead: 0, behind: 0, busy: false, changes: [],
      }),
      PreviewGitAutoCommit: request => String(request?.template).includes('{bad}')
        ? failure('GIT_TEMPLATE_SYNTAX', 'Проверьте имена макросов.')
        : ok({ message: String(request?.template).replace('{file}', path).replace('{date}', '2026-12-17').replace('{time}', '14:35:09') }),
      SetGitAutoCommit: request => {
        if (state.settingsRejected) return failure('GIT_REJECTED', 'Не удалось сохранить настройки.')
        all = !!request?.all
        enabled = all ? false : !!request?.enabled
        template = String(request?.template)
        return ok(settings())
      },
      SaveFile: async request => {
        state.saves++
        while (state.blocked) await new Promise(resolve => setTimeout(resolve, 20))
        text = String(request?.text)
        revision += '-saved'
        receipt = { fileId: 'note', revision, editSeq: request?.editSeq, indexState: 'pendingRescan' }
        if (state.lost) throw new Error('lost response')
        return ok({ ...receipt, autoCommit: (enabled || all) ? status() : undefined })
      },
      GetOperation: () => ok({ status: 'saved', receipt: { ...receipt, autoCommit: status() } }),
      CancelGit: () => {
        state.cancel++
        state.status = 'failed'
        return ok({})
      },
      CloseVault: () => { state.closed++; return ok({}) },
    } } }
  }, initial)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Проект', exact: true })).toBeVisible()
}

async function openGit(page: Page) {
  await page.getByRole('button', { name: 'Git', exact: true }).click()
  return page.getByRole('dialog', { name: 'Git', exact: true })
}

async function activate(page: Page) {
  const panel = await openGit(page)
  await panel.getByRole('checkbox', { name: 'Коммитить при сохранении' }).check()
  await panel.getByRole('button', { name: 'Сохранить настройки автокоммита' }).click()
  await panel.getByRole('button', { name: 'Закрыть Git' }).click()
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
}

test('configures and validates a per-profile auto-commit template', async ({ page }) => {
  await setup(page)
  let panel = await openGit(page)
  const checkbox = panel.getByRole('checkbox', { name: 'Коммитить при сохранении' })
  const field = panel.getByLabel('Шаблон сообщения автокоммита')
  const apply = panel.getByRole('button', { name: 'Сохранить настройки автокоммита' })
  await checkbox.focus()
  await page.keyboard.press('Space')
  await expect(checkbox).toBeChecked()
  await field.fill('{bad}')
  await expect(panel.getByRole('alert')).toHaveText('Проверьте имена макросов.')
  await expect(field).toHaveValue('{bad}')
  await expect(apply).toBeDisabled()
  await panel.getByRole('button', { name: 'Сбросить шаблон' }).click()
  await expect(panel.getByText('2026-12-17 14:35:09')).toBeVisible()
  await field.fill('{file} — {date}')
  await expect(panel.getByText('Проект.md — 2026-12-17')).toBeVisible()
  await page.evaluate(() => { (window as unknown as Fixture).atlas.settingsRejected = true })
  await apply.click()
  await expect(panel.getByRole('alert')).toHaveText('Не удалось сохранить настройки.')
  await expect(field).toHaveValue('{file} — {date}')
  await expect(checkbox).toBeChecked()
  await page.evaluate(() => { (window as unknown as Fixture).atlas.settingsRejected = false })
  await apply.click()
  await panel.getByRole('button', { name: 'Закрыть Git' }).click()
  panel = await openGit(page)
  await expect(panel.getByLabel('Шаблон сообщения автокоммита')).toHaveValue('{file} — {date}')
  await expect(checkbox).toBeChecked()
  await checkbox.uncheck()
  await apply.click()
  await panel.getByRole('button', { name: 'Закрыть Git' }).click()
  await openGit(page)
  await expect(checkbox).not.toBeChecked()
})

test('enables auto-commit for any Atlas change and disables save-only mode', async ({ page }) => {
  await setup(page)
  let panel = await openGit(page)
  const saveOnly = panel.getByRole('checkbox', { name: 'Коммитить при сохранении' })
  const allChanges = panel.getByRole('checkbox', { name: 'Коммитить любые изменения' })
  const apply = panel.getByRole('button', { name: 'Сохранить настройки автокоммита' })
  await saveOnly.check()
  await expect(saveOnly).toBeChecked()
  await allChanges.check()
  await expect(allChanges).toBeChecked()
  await expect(saveOnly).not.toBeChecked()
  await expect(saveOnly).toBeDisabled()
  await expect(panel.getByText(/Любые изменения, внесённые в Атласе/)).toBeVisible()
  await apply.click()
  await expect(apply).toBeDisabled()
  await panel.getByRole('button', { name: 'Закрыть Git' }).click()
  panel = await openGit(page)
  await expect(panel.getByRole('checkbox', { name: 'Коммитить любые изменения' })).toBeChecked()
  await expect(panel.getByRole('checkbox', { name: 'Коммитить при сохранении' })).not.toBeChecked()
})

test('lays out auto-commit fields and actions at desktop window sizes', async ({ page }) => {
  await setup(page)
  const panel = await openGit(page)
  for (const [width, height] of [[1440, 940], [1024, 720], [720, 540]]) {
    await page.setViewportSize({ width, height })
    await expect(panel.getByText('2026-12-17 14:35:09')).toBeVisible()
    const layout = await panel.evaluate(dialog => {
      const form = dialog.querySelector('form[aria-label="Автокоммит"]')!
      const bounds = (selector: string) => form.querySelector(selector)!.getBoundingClientRect()
      const checkbox = bounds('label:has(input)')
      const label = bounds('label[for="git-auto-template"]')
      const field = bounds('textarea')
      const actions = bounds('.row-actions')
      return { ordered: checkbox.bottom <= label.top && label.bottom <= field.top && field.bottom <= actions.top,
        fullWidth: field.width >= form.clientWidth - 8, fits: dialog.scrollWidth <= dialog.clientWidth + 1 }
    })
    expect(layout).toEqual({ ordered: true, fullWidth: true, fits: true })
  }
})

test('recovers the save receipt, keeps newer input and shows Git independently', async ({ page }) => {
  await setup(page)
  await activate(page)
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.press('End')
  await page.keyboard.insertText(' первая правка')
  await page.evaluate(() => { Object.assign((window as unknown as Fixture).atlas, { blocked: true, lost: true }) })
  await editor.press('Control+s')
  await expect.poll(() => page.evaluate(() => (window as unknown as Fixture).atlas.saves)).toBe(1)
  await page.keyboard.insertText(' новая правка')
  await page.evaluate(() => { (window as unknown as Fixture).atlas.blocked = false })
  await expect(page.getByText('Автокоммит Проект.md выполняется…')).toBeVisible()
  await expect(editor).toContainText('новая правка')
  await page.evaluate(() => { (window as unknown as Fixture).atlas.status = 'committed' })
  await expect(page.getByText('Автокоммит Проект.md · bbbbbbbb')).toBeVisible()
  await page.evaluate(() => { Object.assign((window as unknown as Fixture).atlas, { status: 'skipped', lost: false }) })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText(/Автокоммит пропущен.*В индексе уже есть изменения/)).toBeVisible()
  const panel = await openGit(page)
  await expect(panel.getByText('bbbbbbbbbbbb')).toBeVisible()
  await panel.getByRole('button', { name: 'Закрыть Git' }).click()
  await editor.press('End')
  await page.keyboard.insertText(' ещё одна правка')
  await page.evaluate(() => { (window as unknown as Fixture).atlas.status = 'failed' })
  await editor.press('Control+s')
  await expect(page.getByText(/Проверьте автокоммит.*Файл остался в разделе «Подготовлено»/)).toBeVisible()
  await expect(editor).toContainText('ещё одна правка')
})

test('lets a tab close and cancels the pending Git attempt before closing the base', async ({ page }) => {
  await setup(page)
  await activate(page)
  await page.getByRole('textbox', { name: 'Исходник заметки' }).press('End')
  await page.keyboard.insertText(' правка')
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect(page.getByText('Автокоммит Проект.md выполняется…')).toBeVisible()
  await page.getByRole('button', { name: 'Закрыть Проект.md' }).click()
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Выполняется автокоммит' })).toBeVisible()
  await dialog.getByRole('button', { name: 'Остановить автокоммит' }).click()
  await expect(page.getByRole('button', { name: 'Выбрать папку' })).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as Fixture).atlas.cancel)).toBe(1)
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('button', { name: 'Закрыть Проект.md' })).toBeVisible()
  await expect(page.getByText(/Проверьте автокоммит/)).toHaveCount(0)
})

test('runs one auto-commit for a confirmed table save including an active cell', async ({ page }) => {
  await setup(page, '# Проект\n\n| A | B |\n| --- | --- |\n| x | y |\n\nКонец')
  await activate(page)
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'x', exact: true }).click()
  const cell = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await cell.fill('Снимок')
  expect(await page.evaluate(() => (window as unknown as Fixture).atlas.saves)).toBe(0)
  await cell.press('Control+s')
  await expect(page.getByText('Автокоммит Проект.md выполняется…')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Снимок', exact: true })).toBeVisible()
  await page.evaluate(() => { (window as unknown as Fixture).atlas.status = 'committed' })
  await expect(page.getByText('Автокоммит Проект.md · bbbbbbbb')).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as Fixture).atlas.saves)).toBe(1)
})
