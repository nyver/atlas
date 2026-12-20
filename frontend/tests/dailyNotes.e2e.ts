import { expect, test, type Page } from '@playwright/test'

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlasDaily: { saves: string[]; settingsRequests: Array<Record<string, unknown>> }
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
      return {
        yyyy: String(now.getFullYear()), mm: pad(now.getMonth() + 1), dd: pad(now.getDate()),
        ymd: `${now.getFullYear()}-${pad(now.getMonth() + 1)}-${pad(now.getDate())}`,
      }
    }
    const expandMask = (mask: string) => {
      const date = today()
      return mask.replaceAll('YYYY', date.yyyy).replaceAll('MM', date.mm).replaceAll('DD', date.dd)
    }
    const validMask = (mask: string) => mask.includes('YYYY') && mask.includes('MM') && mask.includes('DD') &&
      mask.endsWith('.md') && !mask.includes('..') && !mask.includes('\\') && !mask.startsWith('/') &&
      mask.split('/').every(part => part.length > 0)
    type Vault = {
      vaultId: string; name: string
      settings: { dailyMask: string; dailyTemplate: string; captureDestination: string; hotkey: string }
      templates: string[]
      files: Record<string, { text: string; revision: string }>
    }
    const vaults: Record<string, Vault> = {
      v1: {
        vaultId: 'v1', name: 'Первая база',
        settings: { dailyMask: 'Daily/YYYY/MM/YYYY-MM-DD.md', dailyTemplate: 'Missing.md', captureDestination: 'inbox', hotkey: '' },
        templates: ['Day.md'],
        files: { '00 Главная.md': { text: '# Первая\n', revision: 'r1' } },
      },
      v2: {
        vaultId: 'v2', name: 'Вторая база',
        settings: { dailyMask: 'Daily/YYYY/MM/YYYY-MM-DD.md', dailyTemplate: '', captureDestination: 'inbox', hotkey: '' },
        templates: [],
        files: { '00 Главная.md': { text: '# Вторая\n', revision: 'r1' } },
      },
    }
    let counter = 0
    const sessions: Record<string, string> = {}
    let currentVault = 'v1'
    browser.atlasDaily = { saves: [], settingsRequests: [] }
    const vaultFor = (request?: Record<string, unknown>) => vaults[sessions[String(request?.sessionId)] ?? ''] ?? vaults[currentVault]
    const viewFor = (vault: Vault) => ({
      settings: { ...vault.settings },
      hotkey: { configured: vault.settings.hotkey, registered: false },
    })
    const nodeFor = (path: string, kind: 'directory' | 'note') => {
      const name = path.split('/').at(-1) ?? path
      return {
        id: kind === 'directory' ? 'dir:' + path : 'file:' + path,
        name, path, kind, readOnly: false,
      }
    }
    const listDir = (vault: Vault, parent: string) => {
      const directories = new Set<string>()
      const files: string[] = []
      for (const path of Object.keys(vault.files)) {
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
      const items = [
        ...[...directories].sort().map(name => nodeFor(parent ? parent + '/' + name : name, 'directory')),
        ...files.sort().map(path => nodeFor(path, 'note')),
      ]
      return { items, nextCursor: '', skipped: 0 }
    }
    const readFile = (vault: Vault, path: string) => {
      const file = vault.files[path]
      if (!file) return fail('FILE_MISSING', 'Файл или папка больше недоступны.')
      return ok({
        fileId: 'file:' + path, path, text: file.text, revision: file.revision,
        bom: false, eol: 'LF', readOnly: false, finalNewline: true,
      })
    }
    const openSession = (vault: Vault) => {
      currentVault = vault.vaultId
      const sessionId = 's-' + vault.vaultId + '-' + (++counter)
      sessions[sessionId] = vault.vaultId
      return {
        sessionId, rootId: 'root', name: vault.name, vaultId: vault.vaultId,
        initialFileId: 'file:00 Главная.md', fts5: false,
        layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
      }
    }
    const templatesFor = (vault: Vault) => [
      { id: 'builtin:adr', name: 'ADR.md', title: 'ADR', source: 'builtin', revision: 'builtin-r' },
      ...vault.templates.map(name => ({
        id: 'file:Templates/' + name, name, title: name.replace(/\.md$/i, ''),
        source: 'file', path: 'Templates/' + name, revision: 'tpl-' + name,
      })),
    ]
    browser.go = { app: { App: {
      RecentProfiles: () => ok(Object.values(vaults).map(vault => ({
        vaultId: vault.vaultId, name: vault.name, lastOpened: new Date().toISOString(), forgetPending: false,
      }))),
      ChooseVault: () => ok({ session: openSession(vaults.v1), cancelled: false }),
      OpenRecent: request => ok({ session: openSession(vaults[String(request?.vaultId)]), cancelled: false }),
      CloseVault: request => {
        const sessionId = String(request?.sessionId)
        delete sessions[sessionId]
        return ok({})
      },
      SaveLayout: () => ok({}),
      OperationsJournal: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      AutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      SetAutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      GitSettings: () => fail('GIT_UNAVAILABLE', 'Git for Windows не найден.'),
      ListDir: request => {
        const vault = vaultFor(request)
        const dirId = String(request?.dirId ?? 'root')
        const parent = dirId === 'root' ? '' : dirId.startsWith('dir:') ? dirId.slice(4) : ''
        return ok(listDir(vault, parent))
      },
      ReadFile: request => {
        const vault = vaultFor(request)
        const fileId = String(request?.fileId ?? '')
        const path = fileId.startsWith('file:') ? fileId.slice(5) : fileId
        return readFile(vault, path)
      },
      RefreshFile: request => {
        const vault = vaultFor(request)
        const fileId = String(request?.fileId ?? '')
        const path = fileId.startsWith('file:') ? fileId.slice(5) : fileId
        return readFile(vault, path)
      },
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      SaveFile: request => {
        browser.atlasDaily.saves.push(String(request?.text))
        return ok({ fileId: request?.fileId, revision: 'saved', editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
      ListTemplates: request => ok(templatesFor(vaultFor(request))),
      NotesSettings: request => ok(viewFor(vaultFor(request))),
      SetNotesSettings: request => {
        const vault = vaultFor(request)
        browser.atlasDaily.settingsRequests.push({ ...(request ?? {}) })
        const mask = String(request?.dailyMask ?? '')
        if (!validMask(mask)) {
          return fail('INVALID_DAILY_MASK', 'Маска должна содержать YYYY, MM, DD, разделитель / и имя файла .md внутри базы.')
        }
        const template = String(request?.dailyTemplate ?? '')
        if (template && !vault.templates.includes(template)) {
          return fail('TEMPLATE_UNAVAILABLE', 'Шаблон не найден или недоступен.')
        }
        vault.settings = {
          dailyMask: mask, dailyTemplate: template,
          captureDestination: String(request?.captureDestination ?? 'inbox'), hotkey: String(request?.hotkey ?? ''),
        }
        return ok(viewFor(vault))
      },
      OpenToday: request => {
        const vault = vaultFor(request)
        const template = vault.settings.dailyTemplate
        if (template && !vault.templates.includes(template)) {
          return fail('TEMPLATE_UNAVAILABLE', 'Шаблон не найден или недоступен.')
        }
        const date = today()
        const path = expandMask(vault.settings.dailyMask)
        const existed = Object.prototype.hasOwnProperty.call(vault.files, path)
        if (!existed) {
          const text = template === 'Day.md' ? `# ${date.ymd}\n` : ''
          vault.files[path] = { text, revision: 'daily-' + path }
        }
        return ok({ node: nodeFor(path, 'note'), revision: vault.files[path].revision, created: !existed })
      },
    } } }
  })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Первая' })).toBeVisible()
}

test('T32 настраивает маску и шаблон, открывает день, обновляет дерево и сохраняет вкладку при смене профиля', async ({ page }) => {
  const date = localDate()
  const dailyPath = `Дневник/${date.ymd}.md`
  await setup(page)

  // Missing template reports the reason and creates nothing.
  await page.getByRole('button', { name: 'Открыть сегодня' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'Шаблон не найден или недоступен.' })).toBeVisible()
  await expect(page.locator('nav.tree').getByRole('button', { name: 'Дневник' })).toHaveCount(0)

  // Settings dialog: invalid mask keeps input and shows the reason, then saves a valid mask and template.
  await page.getByRole('button', { name: 'Заметки', exact: true }).click()
  const settings = page.locator('dialog.notes-settings-dialog')
  const mask = settings.getByLabel('Маска дневной заметки')
  await expect(mask).toHaveValue('Daily/YYYY/MM/YYYY-MM-DD.md')
  await expect(settings.getByLabel('Шаблон дневной заметки')).toHaveValue('Missing.md')
  await mask.fill('Daily/YYYY-MM.md')
  await settings.getByRole('button', { name: 'Сохранить настройки' }).click()
  await expect(settings.getByRole('alert').filter({ hasText: 'Маска должна содержать' })).toBeVisible()
  await expect(mask).toHaveValue('Daily/YYYY-MM.md')
  await mask.fill('Дневник/YYYY-MM-DD.md')
  await settings.getByLabel('Шаблон дневной заметки').selectOption('Day.md')
  await settings.getByRole('button', { name: 'Сохранить настройки' }).click()
  await expect(settings.getByRole('status').filter({ hasText: 'Настройки заметок сохранены.' })).toBeVisible()
  await settings.getByRole('button', { name: 'Закрыть' }).click()
  await expect(settings).toBeHidden()

  // Opening today creates the note with the template and reveals it in the tree.
  await page.getByRole('button', { name: 'Открыть сегодня' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Создана дневная заметка: ' + dailyPath })).toBeVisible()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(editor).toContainText('# ' + date.ymd)
  await expect(page.locator('nav.tree').getByRole('button', { name: 'Дневник' })).toBeVisible()
  await page.locator('nav.tree').getByRole('button', { name: 'Дневник' }).click()
  await expect(page.locator('nav.tree').getByRole('button', { name: date.ymd + '.md' })).toBeVisible()
  const dailyTab = page.locator('.tabs .tab').filter({ hasText: date.ymd + '.md' })
  await expect(dailyTab).toHaveCount(1)

  // Unsaved buffer and undo history survive a repeated Open Today.
  await editor.click()
  await editor.press('End')
  await page.keyboard.insertText('черновик')
  await expect(editor).toContainText('черновик')
  await page.getByRole('button', { name: 'Открыть сегодня' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Открыта дневная заметка: ' + dailyPath })).toBeVisible()
  await expect(dailyTab).toHaveCount(1)
  await expect(editor).toContainText('черновик')
  await editor.click()
  await page.keyboard.press('Control+z')
  await expect(editor).not.toContainText('черновик')
  expect((await page.evaluate(() => (window as unknown as MockWindow).atlasDaily.saves)).length).toBe(0)

  // Switching profiles isolates settings; returning restores the profile's mask and template.
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  const modal = page.getByRole('dialog').filter({ hasText: 'Несохранённые вкладки' })
  await expect(modal.getByRole('heading', { name: 'Несохранённые вкладки' })).toBeVisible()
  await modal.getByRole('button', { name: 'Отбросить выбранные' }).click()
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.locator('.recent-item').filter({ hasText: 'Вторая база' }).click()
  await expect(page.getByRole('heading', { name: 'Вторая' })).toBeVisible()
  await page.getByRole('button', { name: 'Открыть сегодня' }).click()
  const secondPath = `Daily/${date.yyyy}/${date.mm}/${date.ymd}.md`
  await expect(page.getByRole('status').filter({ hasText: 'Создана дневная заметка: ' + secondPath })).toBeVisible()
  await expect(page.locator('nav.tree').getByRole('button', { name: 'Daily' })).toBeVisible()
  await expect(page.locator('nav.tree').getByRole('button', { name: 'Дневник' })).toHaveCount(0)
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.locator('.recent-item').filter({ hasText: 'Первая база' }).click()
  await expect(page.getByRole('heading', { name: 'Первая' })).toBeVisible()
  await page.getByRole('button', { name: 'Заметки', exact: true }).click()
  const returnedSettings = page.locator('dialog.notes-settings-dialog')
  await expect(returnedSettings.getByLabel('Маска дневной заметки')).toHaveValue('Дневник/YYYY-MM-DD.md')
  await expect(returnedSettings.getByLabel('Шаблон дневной заметки')).toHaveValue('Day.md')
  await returnedSettings.getByRole('button', { name: 'Закрыть' }).click()
  await page.getByRole('button', { name: 'Открыть сегодня' }).click()
  await expect(page.getByRole('status').filter({ hasText: 'Открыта дневная заметка: ' + dailyPath })).toBeVisible()
})
