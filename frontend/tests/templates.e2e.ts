import { expect, test, type Page } from '@playwright/test'
import { projectCommand, setDocumentMode } from './menuHelpers'

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlas: {
    saves: string[]
    prepareRequests: Array<Record<string, unknown>>
    createRequests: Array<Record<string, unknown>>
    failCreate: boolean
    failedCreate: boolean
    sourceText: string
  }
}

const sourceText = '---\nowner: Анна\n---\n# Источник\n'

async function setup(page: Page) {
  await page.addInitScript(() => {
    const browser = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: 'note', fts5: true,
      layout: { tabs: [] as unknown[], missing: [], activeId: '', sidebarWidth: 280 },
    }
    const sourceText = '---\nowner: Анна\n---\n# Источник\n'
    browser.atlas = { saves: [], prepareRequests: [], createRequests: [], failCreate: false, failedCreate: false, sourceText }
    const readFile = (request?: Record<string, unknown>) => {
      if (request?.fileId === 'created') {
        return ok({
          fileId: 'created', path: 'Проекты/API/Очередь.md', text: '# Очередь\n\nowner: "Лев"\n',
          revision: 'new-revision', bom: false, eol: 'LF', readOnly: false, finalNewline: true,
        })
      }
      return ok({
        fileId: 'note', path: '00 Главная.md', text: browser.atlas.sourceText,
        revision: 'r1', bom: false, eol: 'LF', readOnly: false, finalNewline: true,
      })
    }
    const templates = [
      { id: 'builtin:adr', name: 'ADR.md', title: 'ADR', source: 'builtin', revision: 'builtin-r' },
      { id: 'file-1', name: 'ADR.md', title: 'ADR', source: 'file', path: 'Templates/ADR.md', revision: 'r1' },
    ]
    browser.go = { app: { App: {
      ChooseVault: () => ok({ session, cancelled: false }),
      RecentProfiles: () => ok([]),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      OperationsJournal: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      AutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      SetAutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      ListDir: () => ok({
        items: [{ id: 'note', path: '00 Главная.md', name: '00 Главная.md', kind: 'note', readOnly: false }],
        nextCursor: '', skipped: 0,
      }),
      ReadFile: readFile,
      RefreshFile: readFile,
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      SaveFile: request => {
        browser.atlas.saves.push(String(request?.text))
        return ok({ fileId: 'note', revision: 'r-saved', editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
      ListTemplates: () => ok(templates),
      PrepareTemplate: (request?: Record<string, unknown>) => {
        const record = { ...(request ?? {}) }
        browser.atlas.prepareRequests.push(record)
        const template = templates.find(item => item.id === record.templateId) ?? templates[0]
        return ok({
          template,
          inspection: {
            variables: ['date', 'name', 'folder', 'selection', 'yaml.owner'], yamlKeys: ['owner'],
            usesSelection: true, usesDate: true, usesName: true, usesFolder: true,
          },
          fields: [{ key: 'owner', value: 'Анна', available: true }],
        })
      },
      CopyTemplate: () => ok({
        node: { id: 'copy', name: 'ADR (2).md', path: 'Templates/ADR (2).md', kind: 'note', readOnly: false },
        revision: 'copy-r', created: true,
      }),
      CreateFromTemplate: (request?: Record<string, unknown>) => {
        browser.atlas.createRequests.push({ ...(request ?? {}) })
        if (browser.atlas.failCreate) {
          browser.atlas.failedCreate = true
          return { ok: false, error: { code: 'NAME_TAKEN', message: 'Это имя уже занято.', retryable: false } }
        }
        return ok({
          node: { id: 'created', name: 'Очередь.md', path: 'Проекты/API/Очередь.md', kind: 'note', readOnly: false },
          revision: 'new-revision', created: true,
        })
      },
    } } }
  })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Источник' })).toBeVisible()
}

test('T24 создаёт заметку по шаблону из выделения, сохраняет ввод при отказе и не меняет источник', async ({ page }) => {
  await setup(page)
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await setDocumentMode(page, 'Правка')
  await expect(source).toBeVisible()
  await source.click()
  await page.keyboard.press('Control+a')
  const selectedText = sourceText

  const projectTrigger = page.getByRole('button', { name: 'Проект', exact: true })
  await projectCommand(page, 'Создать по шаблону')
  const dialog = page.locator('dialog.template-dialog')
  await expect(dialog.getByRole('heading', { name: 'Создать по шаблону' })).toBeVisible()
  await expect(dialog.getByRole('option', { name: 'ADR — встроенный' })).toBeAttached()
  await dialog.getByLabel('Шаблон').selectOption('file-1')
  await expect(dialog.getByText('Источник: Файл: Templates/ADR.md')).toBeVisible()
  expect((await dialog.getByLabel('Выделение из активной заметки').inputValue())).toBe(selectedText)
  await expect(dialog.getByLabel('Свойство owner')).toHaveValue('Анна')

  await dialog.getByLabel('Имя').fill('Очередь')
  await dialog.getByLabel('Папка').fill('Проекты/API')
  await dialog.getByLabel('Свойство owner').fill('Лев')

  await page.evaluate(() => { (window as unknown as MockWindow).atlas.failCreate = true })
  await dialog.getByRole('button', { name: 'Создать', exact: true }).click()
  await expect(dialog.getByRole('alert')).toContainText('Это имя уже занято.')
  await expect(dialog).toBeVisible()
  await expect(dialog.getByLabel('Имя')).toHaveValue('Очередь')
  await expect(dialog.getByLabel('Свойство owner')).toHaveValue('Лев')
  await expect(dialog.getByLabel('Выделение из активной заметки')).toHaveValue(selectedText)

  await page.evaluate(() => { (window as unknown as MockWindow).atlas.failCreate = false })
  await dialog.getByRole('button', { name: 'Создать', exact: true }).click()
  await expect(dialog).toBeHidden()
  await expect(page.getByRole('status').filter({ hasText: 'Заметка создана: Проекты/API/Очередь.md' })).toBeVisible()
  const state = await page.evaluate(() => (window as unknown as MockWindow).atlas)
  expect(state.createRequests).toHaveLength(2)
  expect(state.createRequests[1]).toMatchObject({
    templateId: 'file-1', expectedRevision: 'r1', parentPath: 'Проекты/API', name: 'Очередь',
    selection: selectedText, yamlValues: { owner: 'Лев' },
  })
  expect(state.prepareRequests.at(-1)).toMatchObject({ templateId: 'file-1', sourceText })

  // The source note keeps its buffer and was not saved or modified by the template.
  await page.getByRole('button', { name: '00 Главная.md — Сохранено' }).click()
  await setDocumentMode(page, 'Правка')
  await expect(source).toContainText('# Источник')
  await expect(source).toContainText('owner: Анна')
  await expect(source).not.toContainText('Обновление')
  expect(state.saves).toEqual([])

  // Reopening takes a fresh buffer snapshot and resets the form and focus.
  await source.click()
  await source.press('End')
  await page.keyboard.insertText('Обновление')
  await projectCommand(page, 'Создать по шаблону')
  await expect(dialog).toBeVisible()
  await expect(dialog.getByLabel('Шаблон')).toBeAttached()
  await expect(dialog.getByLabel('Имя')).toHaveValue('')
  const reopened = await page.evaluate(() => (window as unknown as MockWindow).atlas.prepareRequests.at(-1))
  expect(String(reopened?.sourceText)).toContain('Обновление')
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(projectTrigger).toBeFocused()
})
