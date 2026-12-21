import { expect, test, type Locator, type Page } from '@playwright/test'
import { documentCommand, insertCommand, projectCommand, setDocumentMode } from './menuHelpers'

const longPath = 'Проекты/Архитектура/Технические требования и архитектурные решения.md'
const longVaultName = 'Учебная база знаний с очень длинным полным названием для проверки меню'
const longBranch = 'feature/очень-длинное-имя-ветки-git-для-проверки-видимости'

interface LayoutOptions {
  sidebarWidth?: number
  vaultName?: string
  branch?: string
  gitReadOnly?: boolean
}

interface Box {
  left: number
  top: number
  right: number
  bottom: number
  width: number
  height: number
}

interface LayoutReport {
  viewportWidth: number
  viewportHeight: number
  topbar: Box & { scrollWidth: number; clientWidth: number }
  topbarButtons: Box[]
  panel: Box & { scrollWidth: number; clientWidth: number }
  actionBoxes: Box[]
  save: Box | null
  modeControl: Box | null
}

async function openLayout(page: Page, options: LayoutOptions = {}) {
  await page.addInitScript((opts: LayoutOptions) => {
    interface FileData { path: string; text: string; readOnly: boolean; kind: string; revision: string }
    interface State {
      saves: string[]
      files: Record<string, FileData>
      branch: string
      gitReadOnly: boolean
      drafts: unknown[]
      favorites: string[]
      holdSave: boolean
    }
    interface Target {
      layoutMock: State
      go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
    }
    const target = window as unknown as Target
    const ok = (value: unknown) => ({ ok: true, value })
    const fail = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: false } })
    const textFor = (path: string) => `# ${path.split('/').at(-1)?.replace(/\.md$/u, '') ?? path}\n\n## Раздел\n\nТекст заметки для проверки живой раскладки и панелей.\n\n| Поле | Значение |\n| --- | --- |\n| Статус | Черновик |\n`
    const files: Record<string, FileData> = {
      long: { path: 'Проекты/Архитектура/Технические требования и архитектурные решения.md',
        text: textFor('Проекты/Архитектура/Технические требования и архитектурные решения.md'), readOnly: false, kind: 'note', revision: 'r-long' },
      euye: { path: 'euye.md', text: textFor('euye.md'), readOnly: false, kind: 'note', revision: 'r-euye' },
      treb: { path: 'Технические требования.md', text: textFor('Технические требования.md'), readOnly: false, kind: 'note', revision: 'r-treb' },
      cqrs: { path: 'cqrs.md', text: textFor('cqrs.md'), readOnly: false, kind: 'note', revision: 'r-cqrs' },
      readonly: { path: 'readonly.md', text: textFor('readonly.md'), readOnly: true, kind: 'note', revision: 'r-readonly' },
      schema: { path: 'Схема.mmd', text: 'flowchart LR\nA-->B\n', readOnly: false, kind: 'source', revision: 'r-schema' },
    }
    const state: State = {
      saves: [], files, branch: opts.branch ?? 'main', gitReadOnly: opts.gitReadOnly === true,
      drafts: [], favorites: [], holdSave: false,
    }
    const tabs = ['long', 'euye', 'treb', 'cqrs'].map((fileId, index) => ({
      fileId, mode: index === 0 ? 'live' : index === 2 ? 'read' : 'edit',
      editorScroll: 0, previewScroll: 0, cursor: 0, selectionAnchor: 0,
    }))
    const session = {
      sessionId: 'layout-session', rootId: 'root', name: opts.vaultName ?? 'test', vaultId: 'layout-vault',
      initialFileId: 'long', fts5: true,
      layout: { tabs, missing: [], activeId: 'long', sidebarWidth: opts.sidebarWidth ?? 290, assistantWidth: 360 },
    }
    const read = (request?: Record<string, unknown>) => {
      const file = files[String(request?.fileId ?? '')]
      if (!file) return fail('FILE_MISSING', 'Файл недоступен.')
      return ok({
        fileId: String(request?.fileId ?? ''), path: file.path, text: file.text, revision: file.revision,
        bom: false, eol: 'LF', readOnly: file.readOnly, finalNewline: true,
      })
    }
    const jobs = () => ok({
      jobId: 'index-job', state: 'ready', available: true, partial: false, running: false,
      scanned: 6, indexed: 6, failed: 0, skipped: 0, generation: 1, seq: 1, code: '',
    })
    const navigation = () => ok({ revision: 'nav-1', searches: [], favorites: [...state.favorites] })
    const notesSettings = () => ok({
      settings: { dailyMask: 'Daily/YYYY/MM/YYYY-MM-DD.md', dailyTemplate: '', captureDestination: 'inbox', hotkey: '' },
      hotkey: { configured: '', registered: false },
    })
    const attachmentSettings = () => ok({
      settings: { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] },
      example: '98 Вложения/Заметка-2026-12-20-0123456789ab.png',
      defaults: { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] },
    })
    const scanStatus = () => ({
      jobId: 'att-job', state: 'ready', running: false, available: true, stale: false, partial: false,
      scannedNotes: 1, scannedFiles: 0, buffers: 0, seq: 1,
    })
    const methods: Record<string, (request?: Record<string, unknown>) => unknown> = {
      RecentProfiles: () => ok([]),
      ChooseVault: () => ok({ cancelled: false, session }),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      OperationsJournal: () => ok([]),
      ListDrafts: () => ok({ drafts: state.drafts, uncertain: [], unreadable: 0 }),
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      ListDir: () => ok({
        items: Object.entries(files).map(([id, file]) => ({
          id, path: file.path, name: file.path.split('/').at(-1) ?? file.path, kind: file.kind, readOnly: file.readOnly,
        })),
        nextCursor: '', skipped: 0,
      }),
      ReadFile: read,
      RefreshFile: read,
      SaveFile: async request => {
        while (state.holdSave) await new Promise(resolve => setTimeout(resolve, 20))
        const id = String(request?.fileId ?? 'long')
        const file = files[id]
        if (!file) return fail('FILE_MISSING', 'Файл недоступен.')
        file.text = String(request?.text ?? '')
        file.revision += '-saved'
        state.saves.push(file.text)
        return ok({ fileId: id, revision: file.revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
      AutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      SetAutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      NotesSettings: notesSettings,
      SetNotesSettings: notesSettings,
      AttachmentSettings: attachmentSettings,
      PreviewAttachmentSettings: () => ok({ example: '98 Вложения/Заметка-2026-12-20-0123456789ab.png' }),
      SetAttachmentSettings: attachmentSettings,
      ResetAttachmentSettings: attachmentSettings,
      JobStatus: jobs,
      CancelOverview: () => ok({}),
      NavigationSettings: navigation,
      SetFavorite: request => {
        const fileId = String(request?.fileId ?? '')
        const path = typeof request?.path === 'string' && request.path ? request.path : (fileId === 'long' ? files.long!.path : fileId + '.md')
        if (request?.favorite) {
          if (!state.favorites.includes(path)) state.favorites.push(path)
        } else {
          state.favorites = state.favorites.filter(item => item !== path)
        }
        return navigation()
      },
      GitSettings: () => ok({
        available: true, exists: true, trusted: true, remoteEnabled: false, root: 'C:\\Vault', parent: '',
        initBranch: state.branch, readOnly: state.gitReadOnly,
      }),
      GitStatus: () => ok({
        id: 'snapshot', head: 'a'.repeat(40), branch: state.branch, upstream: '', ahead: 0, behind: 0, busy: false, changes: [],
      }),
      Dictionary: () => ok({ revision: '', words: [] }),
      LintMarkdown: () => ok({
        findings: [
          { rule: 'heading-level', message: 'Пропущен уровень заголовка.', line: 1, column: 1, severity: 'warning' },
          { rule: 'blank-lines', message: 'Лишние пустые строки между абзацами.', line: 3, column: 1, severity: 'warning' },
          { rule: 'heading-level', message: 'Пропущен уровень заголовка.', line: 5, column: 1, severity: 'warning' },
        ],
      }),
      CheckSpelling: () => ok({ key: 'writing:view-1', version: 0, findings: [] }),
      StartAttachmentScan: () => ok(scanStatus()),
      AttachmentScanStatus: () => ok(scanStatus()),
      CancelAttachmentScan: () => ok({}),
      AttachmentPage: () => ok({
        jobId: 'att-job', kind: 'files', items: [], nextCursor: '', partial: false, stale: false,
        folders: [], buffers: 0, scannedNotes: 1, scannedFiles: 0, skipped: [],
      }),
      ParseBases: () => fail('BASES_SYNTAX', 'Проверьте запрос Atlas Bases.'),
      BasesKeys: () => ok([]),
      PrivacySettings: () => ok({ revision: 'privacy-1', rules: [], folders: [] }),
    }
    target.layoutMock = state
    target.go = { app: { App: methods } }
  }, options)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.locator('.document-panel')).toBeVisible()
  await expect(page.locator('.area-tabs .tab')).toHaveCount(4)
}

async function layoutReport(page: Page): Promise<LayoutReport> {
  return page.evaluate(() => {
    const box = (element: Element) => {
      const rect = element.getBoundingClientRect()
      return { left: rect.left, top: rect.top, right: rect.right, bottom: rect.bottom, width: rect.width, height: rect.height }
    }
    const visible = (element: Element) => {
      const rect = element.getBoundingClientRect()
      const style = getComputedStyle(element)
      return rect.width > 0 && rect.height > 0 && style.visibility !== 'hidden' && style.display !== 'none'
    }
    const topbar = document.querySelector('.topbar') as HTMLElement
    const panel = document.querySelector('.document-panel') as HTMLElement
    const topbarButtons = Array.from(topbar.querySelectorAll('button')).filter(visible).map(box)
    const actionBoxes = Array.from(panel.querySelectorAll('.document-actions > *')).filter(visible).map(box)
    const saveElement = panel.querySelector('.document-save-button')
    const modeElement = panel.querySelector('.segment, .mode-menu-toggle')
    return {
      viewportWidth: window.innerWidth,
      viewportHeight: window.innerHeight,
      topbar: { ...box(topbar), scrollWidth: topbar.scrollWidth, clientWidth: topbar.clientWidth },
      topbarButtons,
      panel: { ...box(panel), scrollWidth: panel.scrollWidth, clientWidth: panel.clientWidth },
      actionBoxes,
      save: saveElement && visible(saveElement) ? box(saveElement) : null,
      modeControl: modeElement && visible(modeElement) ? box(modeElement) : null,
    }
  })
}

function expectNoOverlap(boxes: Box[], label: string) {
  for (let i = 0; i < boxes.length; i++) {
    for (let j = i + 1; j < boxes.length; j++) {
      const a = boxes[i]!
      const b = boxes[j]!
      const overlap = a.left < b.right - 0.5 && b.left < a.right - 0.5 && a.top < b.bottom - 0.5 && b.top < a.bottom - 0.5
      expect(overlap, `${label}: ${i} и ${j}`).toBe(false)
    }
  }
}

async function expectOneLinePanels(page: Page, options: { requireSave?: boolean } = {}) {
  const report = await layoutReport(page)
  expect(report.topbar.scrollWidth, 'topbar horizontal overflow').toBeLessThanOrEqual(report.topbar.clientWidth + 1)
  expect(report.panel.scrollWidth, 'document panel horizontal overflow').toBeLessThanOrEqual(report.panel.clientWidth + 1)
  expect(report.panel.height, 'document panel height').toBeLessThanOrEqual(56)
  expect(report.topbar.height, 'topbar height').toBeLessThanOrEqual(58)
  for (const box of report.topbarButtons) {
    expect(box.left, 'topbar button left').toBeGreaterThanOrEqual(report.topbar.left - 1)
    expect(box.right, 'topbar button right').toBeLessThanOrEqual(report.topbar.right + 1)
    expect(box.right, 'topbar button viewport right').toBeLessThanOrEqual(report.viewportWidth + 1)
    expect(box.top, 'topbar button top').toBeGreaterThanOrEqual(report.topbar.top - 1)
    expect(box.bottom, 'topbar button bottom').toBeLessThanOrEqual(report.topbar.bottom + 1)
  }
  expectNoOverlap(report.topbarButtons, 'topbar buttons')
  for (const box of report.actionBoxes) {
    expect(box.left, 'panel action left').toBeGreaterThanOrEqual(report.panel.left - 1)
    expect(box.right, 'panel action right').toBeLessThanOrEqual(report.panel.right + 1)
    expect(box.top, 'panel action top').toBeGreaterThanOrEqual(report.panel.top - 1)
    expect(box.bottom, 'panel action bottom').toBeLessThanOrEqual(report.panel.bottom + 1)
  }
  expectNoOverlap(report.actionBoxes, 'document actions')
  if (options.requireSave !== false) {
    expect(report.save, 'save button visible').not.toBeNull()
    expect(report.modeControl, 'mode control visible').not.toBeNull()
    const save = report.save!
    const mode = report.modeControl!
    expect(save.right, 'save right edge').toBeLessThanOrEqual(report.panel.right - 4)
    expect(report.panel.right - save.right, 'save reserved at right').toBeLessThanOrEqual(24)
    expect(Math.abs((save.top + save.bottom) / 2 - (mode.top + mode.bottom) / 2), 'save on mode line').toBeLessThanOrEqual(3)
  }
  return report
}

async function expectMenuFits(page: Page, menuName: string) {
  const menu = page.getByRole('menu', { name: menuName, exact: true })
  await expect(menu).toBeVisible()
  const box = await menu.boundingBox()
  expect(box, menuName + ' box').not.toBeNull()
  expect(box!.x, menuName + ' left').toBeGreaterThanOrEqual(0)
  expect(box!.y, menuName + ' top').toBeGreaterThanOrEqual(0)
  expect(box!.x + box!.width, menuName + ' right').toBeLessThanOrEqual(page.viewportSize()!.width + 1)
  expect(box!.y + box!.height, menuName + ' bottom').toBeLessThanOrEqual(page.viewportSize()!.height + 1)
  const scroll = await menu.evaluate(element => ({
    scrollWidth: element.scrollWidth, clientWidth: element.clientWidth,
    scrollHeight: element.scrollHeight, clientHeight: element.clientHeight,
  }))
  expect(scroll.scrollWidth, menuName + ' horizontal scroll').toBeLessThanOrEqual(scroll.clientWidth + 1)
  return { menu, box: box!, scroll }
}

async function expectLastItemReachable(page: Page, menu: Locator, menuName: string) {
  await page.keyboard.press('End')
  const focused = page.locator('*:focus')
  await expect(focused).toHaveAttribute('role', /menuitem/)
  const focusedBox = await focused.boundingBox()
  const menuBox = await menu.boundingBox()
  expect(focusedBox, menuName + ' last item box').not.toBeNull()
  expect(menuBox, menuName + ' menu box').not.toBeNull()
  expect(focusedBox!.y, menuName + ' last item top').toBeGreaterThanOrEqual(menuBox!.y - 1)
  expect(focusedBox!.y + focusedBox!.height, menuName + ' last item bottom').toBeLessThanOrEqual(menuBox!.y + menuBox!.height + 1)
  await page.keyboard.press('Escape')
  await expect(menu).toHaveCount(0)
}

test('1413 and 720 keep project and document controls inside one line without horizontal scrolling', async ({ page }) => {
  await page.setViewportSize({ width: 1413, height: 920 })
  await openLayout(page, { sidebarWidth: 290, branch: longBranch })
  await expectOneLinePanels(page)

  const tabsBefore = await page.locator('.area-tabs').boundingBox()
  const editorBefore = await page.locator('.editor-area').first().boundingBox()
  await page.getByRole('button', { name: 'Проект', exact: true }).click()
  await expectMenuFits(page, 'Проект')
  expect(await page.locator('.area-tabs').boundingBox()).toEqual(tabsBefore)
  expect(await page.locator('.editor-area').first().boundingBox()).toEqual(editorBefore)
  await page.keyboard.press('Escape')
  await expect(page.getByRole('button', { name: 'Проект', exact: true })).toBeFocused()
  await expectOneLinePanels(page)

  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  await expectMenuFits(page, 'Документ')
  expect(await page.locator('.area-tabs').boundingBox()).toEqual(tabsBefore)
  expect(await page.locator('.editor-area').first().boundingBox()).toEqual(editorBefore)
  await page.keyboard.press('Escape')

  for (const [trigger, menuName] of [
    ['Проект', 'Проект'], ['Обзор', 'Обзор'], ['Вставка', 'Вставка'], ['Документ', 'Документ'],
  ] as const) {
    await page.getByRole('button', { name: trigger, exact: true }).click()
    const { menu } = await expectMenuFits(page, menuName)
    await expectLastItemReachable(page, menu, menuName)
    await expect(page.getByRole('button', { name: trigger, exact: true })).toBeFocused()
  }

  await page.setViewportSize({ width: 720, height: 540 })
  await expect(page.locator('.topbar .git-toggle')).toHaveCount(0)
  await expect(page.locator('.topbar .explorer-toggle')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Вставка', exact: true })).toHaveCount(0)
  await expect(page.locator('.topbar .global-search kbd')).toHaveCount(0)
  await expectOneLinePanels(page)

  await page.getByRole('button', { name: 'Проект', exact: true }).click()
  const project = await expectMenuFits(page, 'Проект')
  await expect(project.menu.locator('.action-menu-header')).toHaveText('test')
  await expect(project.menu.getByRole('menuitemcheckbox', { name: 'Файлы', exact: true })).toBeVisible()
  await expect(project.menu.locator('.action-menu-item').filter({ hasText: longBranch })).toBeVisible()
  await expectLastItemReachable(page, project.menu, 'Проект')
  await expectOneLinePanels(page)

  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  const documentMenu = await expectMenuFits(page, 'Документ')
  const sectionTitles = await documentMenu.menu.locator('.action-menu-section-title').allTextContents()
  expect(sectionTitles.slice(0, 4)).toEqual(['Вставка', 'Заметка', 'Работа с текстом', 'Вид'])
  await expect(documentMenu.menu.getByRole('menuitem', { name: 'Вставить Atlas Bases', exact: true })).toBeVisible()
  await expect(documentMenu.menu.locator('.action-menu-header')).toContainText(longPath)
  await expectLastItemReachable(page, documentMenu.menu, 'Документ')
  await expectOneLinePanels(page)
})

for (const viewport of [{ width: 1413, height: 920 }, { width: 2554, height: 1392 }]) {
  test(`four tabs and long path keep one line and stable tabs at ${viewport.width}x${viewport.height}`, async ({ page }) => {
    await page.setViewportSize(viewport)
    await openLayout(page, { sidebarWidth: 290, branch: longBranch })
    await expectOneLinePanels(page)
    const tabsBefore = await page.locator('.area-tabs').boundingBox()
    const editorBefore = await page.locator('.editor-area').first().boundingBox()
    const panelHeight = (await page.locator('.document-panel').boundingBox())!.height

    await page.getByRole('button', { name: 'Проект', exact: true }).click()
    await expectMenuFits(page, 'Проект')
    expect(await page.locator('.area-tabs').boundingBox()).toEqual(tabsBefore)
    expect(await page.locator('.editor-area').first().boundingBox()).toEqual(editorBefore)
    await page.keyboard.press('Escape')

    await page.getByRole('button', { name: 'Документ', exact: true }).click()
    await expectMenuFits(page, 'Документ')
    expect(await page.locator('.area-tabs').boundingBox()).toEqual(tabsBefore)
    expect(await page.locator('.editor-area').first().boundingBox()).toEqual(editorBefore)
    const panelAfter = await page.locator('.document-panel').boundingBox()
    expect(panelAfter!.height).toBe(panelHeight)
    await page.keyboard.press('Escape')

    await page.getByRole('button', { name: 'Вставка', exact: true }).click()
    await expectMenuFits(page, 'Вставка')
    expect(await page.locator('.area-tabs').boundingBox()).toEqual(tabsBefore)
    await page.keyboard.press('Escape')

    const report = await expectOneLinePanels(page)
    expect(report.save!.right).toBeGreaterThanOrEqual(report.panel.left + report.panel.width - 24)
    await expect(page.locator('.area-tabs')).toHaveCSS('display', 'flex')
  })
}

test('720x540 exposes full names, counters and the insert section inside Document', async ({ page }) => {
  await page.setViewportSize({ width: 720, height: 540 })
  await openLayout(page, { sidebarWidth: 280, vaultName: longVaultName, branch: longBranch })

  await page.getByRole('button', { name: 'Проект', exact: true }).click()
  const project = await expectMenuFits(page, 'Проект')
  await expect(project.menu.locator('.action-menu-header')).toHaveText(longVaultName)
  const gitItem = project.menu.locator('.action-menu-item').filter({ hasText: longBranch })
  await expect(gitItem).toBeVisible()
  await expect(gitItem).toHaveAttribute('title', new RegExp(longBranch))
  await expectLastItemReachable(page, project.menu, 'Проект')

  await page.evaluate(() => {
    const state = (window as unknown as { layoutMock: { drafts: unknown[] } }).layoutMock
    state.drafts = [1, 2, 3].map(index => ({
      draft: {
        id: 'draft-' + index, path: 'Черновик ' + index + '.md', text: 'Текст ' + index,
        editSeq: index, baseRevision: 'r-long',
      },
      status: 'missing',
    }))
  })
  await projectCommand(page, /^Восстановление/)
  await expect(page.locator('.recovery')).toBeVisible()
  await page.locator('.recovery').getByRole('button', { name: 'Закрыть', exact: true }).click()
  await expect(page.locator('.document-panel')).toBeVisible()

  await page.getByRole('button', { name: 'Проект', exact: true }).click()
  const countedProject = await expectMenuFits(page, 'Проект')
  await expect(countedProject.menu.getByRole('menuitemcheckbox', { name: 'Восстановление · 3', exact: true })).toBeVisible()
  await page.keyboard.press('Escape')

  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  const documentMenu = await expectMenuFits(page, 'Документ')
  const header = documentMenu.menu.locator('.action-menu-header')
  await expect(header).toContainText(longPath)
  const headerStyle = await header.evaluate(element => ({ height: element.getBoundingClientRect().height, width: element.clientWidth }))
  expect(headerStyle.height).toBeGreaterThan(20)
  expect(headerStyle.width).toBeGreaterThan(0)
  const firstSection = documentMenu.menu.locator('.action-menu-section-title').first()
  await expect(firstSection).toHaveText('Вставка')

  await expect(documentMenu.menu.getByRole('menuitem', { name: 'Вставить изображение', exact: true })).toBeVisible()
  await expect(documentMenu.menu.getByRole('menuitem', { name: 'Вложить файлы', exact: true })).toBeVisible()
  await expect(documentMenu.menu.getByRole('menuitem', { name: 'Вставить таблицу', exact: true })).toBeVisible()
  await expect(documentMenu.menu.getByRole('menuitem', { name: 'Вставить Atlas Bases', exact: true })).toBeVisible()
  await expect(documentMenu.menu.getByRole('menuitem', { name: /^Проверка · 3$/ })).toBeVisible({ timeout: 5000 })
  const menuScroll = await documentMenu.menu.evaluate(element => ({ scrollHeight: element.scrollHeight, clientHeight: element.clientHeight }))
  await page.keyboard.press('End')
  await expect(page.locator('*:focus')).toHaveAttribute('role', /menuitem/)
  const focused = page.locator('*:focus')
  await expect(focused).toContainText('Zen')
  const focusBox = await focused.boundingBox()
  const menuBox = await documentMenu.menu.boundingBox()
  expect(focusBox!.y).toBeGreaterThanOrEqual(menuBox!.y - 1)
  expect(focusBox!.y + focusBox!.height).toBeLessThanOrEqual(menuBox!.y + menuBox!.height + 1)
  if (menuScroll.scrollHeight > menuScroll.clientHeight) {
    expect(await documentMenu.menu.evaluate(element => element.scrollTop)).toBeGreaterThan(0)
  }
})

test('720x540 and 320px editor keep every mode, both split parts, long path and selection', async ({ page }) => {
  await page.setViewportSize({ width: 720, height: 540 })
  await openLayout(page, { sidebarWidth: 280, vaultName: longVaultName, branch: longBranch })
  await expect(page.locator('.document-panel .segment')).toHaveCount(0)
  await expect(page.locator('.document-panel .mode-menu-toggle')).toBeVisible()
  await expectOneLinePanels(page)

  await page.locator('.document-panel .mode-menu-toggle').click()
  const modeMenu = page.getByRole('menu', { name: 'Режим документа', exact: true })
  await expect(modeMenu).toBeVisible()
  for (const label of ['Чтение', 'Правка', 'Живой предпросмотр', 'Рядом']) {
    await expect(modeMenu.getByRole('menuitemradio', { name: label, exact: true })).toBeVisible()
  }
  await modeMenu.getByRole('menuitemradio', { name: 'Рядом', exact: true }).click()
  await expect(page.locator('.mode-split')).toBeVisible()
  await expect(page.locator('.editor-area .source-editor')).toBeVisible()
  await expect(page.locator('.editor-area .preview-scroll')).toBeVisible()
  const splitSource = await page.locator('.editor-area .source-editor').boundingBox()
  const splitPreview = await page.locator('.editor-area .preview-scroll').boundingBox()
  expect(splitSource!.width).toBeGreaterThan(40)
  expect(splitPreview!.width).toBeGreaterThan(40)
  expect(splitPreview!.height).toBeGreaterThan(40)
  await expectOneLinePanels(page)

  await setDocumentMode(page, 'Правка')
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.click()
  await editor.press('Control+End')
  await page.keyboard.insertText(' несохранённый текст')
  await editor.press('Shift+ArrowLeft')
  await editor.press('Shift+ArrowLeft')
  await editor.press('Shift+ArrowLeft')
  await editor.press('Shift+ArrowLeft')
  await editor.press('Shift+ArrowLeft')
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('текст')
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()

  await page.setViewportSize({ width: 1200, height: 800 })
  const sidebarResizer = page.getByRole('separator', { name: 'Ширина дерева' })
  await sidebarResizer.focus()
  for (let index = 0; index < 14; index++) await sidebarResizer.press('ArrowRight')
  await expect(sidebarResizer).toHaveAttribute('aria-valuenow', '420')
  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  const assistantResizer = page.getByRole('separator', { name: 'Ширина ассистента' })
  await assistantResizer.focus()
  for (let index = 0; index < 9; index++) await assistantResizer.press('ArrowLeft')
  await expect(assistantResizer).toHaveAttribute('aria-valuenow', '450')
  await expect(page.locator('.document-panel')).toHaveClass(/document-panel-tiny/)
  await expect(page.getByRole('button', { name: 'Документ', exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeVisible()
  await expect(page.locator('.document-panel .document-path')).toHaveText(longPath.split('/').at(-1)!)
  await expect(page.locator('.document-panel .document-path')).toHaveAttribute('title', longPath)
  await expect(page.getByRole('button', { name: 'Вставка', exact: true })).toHaveCount(0)
  const tinyReport = await expectOneLinePanels(page)
  expect(tinyReport.panel.width).toBeLessThanOrEqual(325)

  await editor.focus()
  expect(await page.evaluate(() => window.getSelection()?.toString())).toBe('текст')
  await page.locator('.document-panel .mode-menu-toggle').click()
  const tinyModeMenu = page.getByRole('menu', { name: 'Режим документа', exact: true })
  for (const label of ['Чтение', 'Правка', 'Живой предпросмотр', 'Рядом']) {
    await expect(tinyModeMenu.getByRole('menuitemradio', { name: label, exact: true })).toBeVisible()
  }
  await tinyModeMenu.getByRole('menuitemradio', { name: 'Рядом', exact: true }).click()
  await expect(page.locator('.mode-split')).toBeVisible()
  await expect(page.locator('.editor-area .source-editor')).toBeVisible()
  await expect(page.locator('.editor-area .preview-scroll')).toBeVisible()
  const narrowSource = await page.locator('.editor-area .source-editor').boundingBox()
  const narrowPreview = await page.locator('.editor-area .preview-scroll').boundingBox()
  expect(narrowSource!.height).toBeGreaterThan(40)
  expect(narrowPreview!.height).toBeGreaterThan(40)
  expect(narrowPreview!.y, 'preview below source in narrow area').toBeGreaterThanOrEqual(narrowSource!.y + narrowSource!.height - 1)

  await page.getByRole('button', { name: 'Закрыть ассистента' }).click()
  await page.locator('.topbar .explorer-toggle').click()
  await expect(page.locator('.explorer')).toHaveCount(0)
  await expect(page.locator('.document-panel .segment')).toBeVisible()
  await expect(page.locator('.document-panel .document-path')).toHaveText(longPath)
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeVisible()
  await expect(page.locator('.cm-content')).toContainText('несохранённый текст')
  await expect(page.getByText('Есть изменения', { exact: true })).toBeVisible()
  await expectOneLinePanels(page)
})

test('menu keyboard, single open menu, outside click, disabled reasons and resize focus', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 })
  await openLayout(page, { sidebarWidth: 290, branch: longBranch })
  const projectTrigger = page.getByRole('button', { name: 'Проект', exact: true })
  await projectTrigger.focus()
  await page.keyboard.press('Enter')
  const projectMenu = page.getByRole('menu', { name: 'Проект', exact: true })
  await expect(projectMenu).toBeVisible()
  await expect(page.locator('*:focus')).toContainText('Создать по шаблону')
  await page.keyboard.press('ArrowDown')
  await expect(page.locator('*:focus')).toContainText('Открыть сегодня')
  await page.keyboard.press('End')
  await expect(page.locator('*:focus')).toContainText('Закрыть базу')
  await page.keyboard.press('Home')
  await expect(page.locator('*:focus')).toContainText('Создать по шаблону')
  await page.keyboard.press('ArrowUp')
  await expect(page.locator('*:focus')).toContainText('Закрыть базу')
  await page.keyboard.press('Escape')
  await expect(projectMenu).toHaveCount(0)
  await expect(projectTrigger).toBeFocused()

  await projectTrigger.focus()
  await page.keyboard.press('ArrowDown')
  await expect(projectMenu).toBeVisible()
  await expect(page.locator('*:focus')).toContainText('Создать по шаблону')
  await page.keyboard.press('Control+Shift+P')
  const palette = page.getByRole('dialog', { name: 'Команды' })
  await expect(palette).toBeVisible()
  await expect(page.getByRole('menu')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(palette).toHaveCount(0)
  await expect(projectTrigger).toBeFocused()

  await projectTrigger.click()
  await expect(projectMenu).toBeVisible()
  await page.getByRole('button', { name: 'Обзор', exact: true }).click()
  await expect(page.getByRole('menu')).toHaveCount(1)
  await expect(page.getByRole('menu', { name: 'Обзор', exact: true })).toBeVisible()
  await expect(projectMenu).toHaveCount(0)
  await page.locator('.area-tabs .tab button[title="euye.md"]').click()
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(page.locator('.document-path')).toHaveText('euye.md')
  await page.locator('.area-tabs .tab button[title="' + longPath + '"]').click()
  await expect(page.locator('.document-path')).toHaveText(longPath)

  await setDocumentMode(page, 'Живой предпросмотр')
  await setDocumentMode(page, 'Правка')
  await page.getByRole('button', { name: 'Вставка', exact: true }).click()
  const insertMenu = page.getByRole('menu', { name: 'Вставка', exact: true })
  const insertTable = insertMenu.getByRole('menuitem', { name: 'Вставить таблицу', exact: true })
  await expect(insertTable).toHaveAttribute('aria-disabled', 'true')
  await expect(insertTable).toContainText('Команда доступна в режиме живого предпросмотра.')
  await insertTable.click({ force: true })
  await expect(insertMenu).toBeVisible()
  await expect(page.getByRole('table')).toHaveCount(0)
  await page.keyboard.press('Escape')

  await page.locator('.tree-row[data-node-id="readonly"]').click()
  await expect(page.locator('.document-path')).toHaveText('readonly.md')
  await expect(page.locator('.document-save-button')).toHaveCount(0)
  await expect(page.locator('.document-panel .segment button')).toHaveCount(1)
  await expect(page.locator('.document-panel .segment button')).toHaveText('Чтение')
  await page.getByRole('button', { name: 'Вставка', exact: true }).click()
  const readonlyQueue = page.getByRole('menu', { name: 'Вставка', exact: true }).getByRole('menuitem', { name: 'Вставить изображение', exact: true })
  await expect(readonlyQueue).toHaveAttribute('aria-disabled', 'true')
  await expect(readonlyQueue).toContainText('Заметка доступна только для чтения.')
  await readonlyQueue.click({ force: true })
  await expect(page.getByRole('menu', { name: 'Вставка', exact: true })).toBeVisible()
  await expect(page.getByRole('dialog')).toHaveCount(0)
  await page.keyboard.press('Escape')

  await page.locator('.tree-row[data-node-id="schema"]').click()
  await expect(page.locator('.document-path')).toHaveText('Схема.mmd')
  await expect(page.getByRole('button', { name: 'Вставка', exact: true })).toHaveCount(0)
  const modeButtons = await page.locator('.document-panel .segment button').allTextContents()
  expect(modeButtons).toContain('Правка')
  expect(modeButtons).toContain('Рядом')
  expect(modeButtons).not.toContain('Живой предпросмотр')
  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  const schemaDocument = page.getByRole('menu', { name: 'Документ', exact: true })
  await expect(schemaDocument.getByRole('menuitem', { name: 'Сведения', exact: true })).toHaveCount(0)
  await expect(schemaDocument.getByRole('menuitem', { name: 'Граф заметки', exact: true })).toHaveCount(0)
  const schemaExport = schemaDocument.getByRole('menuitem', { name: 'Экспорт заметки', exact: true })
  await expect(schemaExport).toHaveAttribute('aria-disabled', 'true')
  await expect(schemaExport).toContainText('Откройте сохранённую заметку Markdown.')
  await page.keyboard.press('Escape')

  await page.setViewportSize({ width: 1413, height: 920 })
  await page.locator('.area-tabs .tab button[title="' + longPath + '"]').click()
  await expect(page.locator('.document-path')).toHaveText(longPath)
  await page.getByRole('button', { name: 'Вставка', exact: true }).click()
  await expect(page.getByRole('menu', { name: 'Вставка', exact: true })).toBeVisible()
  await page.setViewportSize({ width: 720, height: 540 })
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Документ', exact: true })).toBeFocused()

  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  await expect(page.getByRole('menu', { name: 'Документ', exact: true })).toBeVisible()
  await page.setViewportSize({ width: 1413, height: 920 })
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Документ', exact: true })).toBeFocused()
})

test('read-only Git locks write commands and explains the reason', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 })
  await openLayout(page, { sidebarWidth: 290, gitReadOnly: true, branch: longBranch })
  await expect(page.getByRole('alert').filter({ hasText: 'Запись приостановлена после Pull.' })).toBeVisible()
  await expect(page.locator('.document-panel .document-save-button')).toHaveCount(0)
  const modeButtons = await page.locator('.document-panel .segment button').allTextContents()
  expect(modeButtons).toEqual(['Чтение'])
  await page.getByRole('button', { name: 'Вставка', exact: true }).click()
  const image = page.getByRole('menu', { name: 'Вставка', exact: true }).getByRole('menuitem', { name: 'Вставить изображение', exact: true })
  await expect(image).toHaveAttribute('aria-disabled', 'true')
  await expect(image).toContainText('Запись приостановлена после Pull.')
  await page.keyboard.press('Escape')
  await expectOneLinePanels(page, { requireSave: false })
})

test('saving state, favorite, attachments, export and Atlas Bases return focus to visible buttons', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 })
  await openLayout(page, { sidebarWidth: 290 })
  await setDocumentMode(page, 'Правка')
  const source = page.getByRole('textbox', { name: 'Исходник заметки' })
  await source.click()
  await source.press('Control+End')
  await page.keyboard.insertText(' правка для сохранения')
  await page.evaluate(() => { (window as unknown as { layoutMock: { holdSave: boolean } }).layoutMock.holdSave = true })
  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  const saving = page.getByRole('button', { name: 'Сохранение…', exact: true })
  await expect(saving).toBeVisible()
  await expect(saving).toBeDisabled()
  await page.evaluate(() => { (window as unknown as { layoutMock: { holdSave: boolean } }).layoutMock.holdSave = false })
  await expect.poll(() => page.evaluate(() => (window as unknown as { layoutMock: { saves: string[] } }).layoutMock.saves.length)).toBe(1)
  await expect(page.getByRole('button', { name: 'Сохранить', exact: true })).toBeDisabled()

  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  const documentMenu = page.getByRole('menu', { name: 'Документ', exact: true })
  const favorite = documentMenu.getByRole('menuitemcheckbox', { name: 'В избранное', exact: true })
  await expect(favorite).not.toBeChecked()
  await favorite.click()
  await expect.poll(() => page.evaluate(() => (window as unknown as { layoutMock: { favorites: string[] } }).layoutMock.favorites))
    .toContain(longPath)
  await page.getByRole('button', { name: 'Документ', exact: true }).click()
  const favoriteAgain = page.getByRole('menu', { name: 'Документ', exact: true })
    .getByRole('menuitemcheckbox', { name: 'В избранном', exact: true })
  await expect(favoriteAgain).toBeChecked()
  await page.keyboard.press('Escape')

  await projectCommand(page, 'Вложения')
  const attachmentPanel = page.getByRole('region', { name: 'Вложения' })
  await expect(attachmentPanel).toBeVisible()
  await attachmentPanel.getByRole('button', { name: 'Закрыть', exact: true }).click()
  await expect(attachmentPanel).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Проект', exact: true })).toBeFocused()

  await documentCommand(page, 'Экспорт заметки')
  const exportDialog = page.getByRole('dialog', { name: 'Передача материалов' })
  await expect(exportDialog).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(exportDialog).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Документ', exact: true })).toBeFocused()

  await page.getByRole('button', { name: 'Вставка', exact: true }).click()
  await page.getByRole('menu', { name: 'Вставка', exact: true })
    .getByRole('menuitem', { name: 'Вставить Atlas Bases', exact: true }).click()
  const builder = page.getByRole('dialog', { name: 'Новое представление Atlas Bases' })
  await expect(builder).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(builder).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Вставка', exact: true })).toBeFocused()
})

test('resizing tree and assistant with open menu, shortcuts and Zen keep panels and focus consistent', async ({ page }) => {
  await page.setViewportSize({ width: 1200, height: 800 })
  await openLayout(page, { sidebarWidth: 290, branch: longBranch })
  const documentTrigger = page.getByRole('button', { name: 'Документ', exact: true })
  const sidebarResizer = page.getByRole('separator', { name: 'Ширина дерева' })
  await documentTrigger.click()
  await expect(page.getByRole('menu', { name: 'Документ', exact: true })).toBeVisible()
  await sidebarResizer.focus()
  await sidebarResizer.press('ArrowRight')
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(documentTrigger).toBeFocused()
  await expect(sidebarResizer).toHaveAttribute('aria-valuenow', '300')

  await page.getByRole('button', { name: 'Ассистент', exact: true }).click()
  await expect(page.getByRole('complementary', { name: 'Ассистент' })).toBeVisible()
  await documentTrigger.click()
  await expect(page.getByRole('menu', { name: 'Документ', exact: true })).toBeVisible()
  const assistantResizer = page.getByRole('separator', { name: 'Ширина ассистента' })
  await assistantResizer.focus()
  await assistantResizer.press('ArrowLeft')
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(documentTrigger).toBeFocused()
  await expect(assistantResizer).toHaveAttribute('aria-valuenow', '370')

  await documentTrigger.click()
  await expect(page.getByRole('menu', { name: 'Документ', exact: true })).toBeVisible()
  await page.keyboard.press('Control+e')
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expect(page.locator('.document-panel .mode-menu-toggle')).toContainText('Чтение')
  await expect(page.locator('.document-panel .segment button[aria-pressed="true"]')).toHaveCount(0)

  await documentTrigger.click()
  await expect(page.getByRole('menu', { name: 'Документ', exact: true })).toBeVisible()
  await page.keyboard.press('F11')
  await expect(page.locator('.shell')).toHaveClass(/zen-mode/)
  await expect(page.locator('.topbar')).toBeHidden()
  await expect(page.locator('.document-panel')).toBeHidden()
  await expect(page.getByRole('menu')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(page.locator('.shell')).not.toHaveClass(/zen-mode/)
  await expect(page.locator('.topbar')).toBeVisible()
  await expect(page.locator('.document-panel')).toBeVisible()
  await expect(page.getByRole('menu')).toHaveCount(0)
  await expectOneLinePanels(page)
})

test('active area receives insert action and another tab stays unchanged', async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 720 })
  await openLayout(page, { sidebarWidth: 290 })
  await setDocumentMode(page, 'Живой предпросмотр')
  await documentCommand(page, 'Область рядом')
  const areas = page.locator('.editor-area')
  await expect(areas).toHaveCount(2)
  await expect(areas.nth(0).locator('.live-table')).toHaveCount(1)
  // Open another note in the second area and then return focus to the first area.
  await areas.nth(1).locator('.cm-content').click()
  await expect(areas.nth(1)).toHaveClass(/focused-area/)
  await page.locator('.tree-row[data-node-id="euye"]').click()
  await expect(page.locator('.document-path')).toHaveText('euye.md')
  await setDocumentMode(page, 'Живой предпросмотр')
  await expect(areas.nth(1).locator('.live-table')).toHaveCount(1)
  await areas.nth(0).locator('.cm-content').click()
  await expect(areas.nth(0)).toHaveClass(/focused-area/)
  await expect(page.locator('.document-path')).toHaveText(longPath)
  await insertCommand(page, 'Вставить таблицу')
  await expect(areas.nth(0).locator('.live-table')).toHaveCount(2)
  await expect(areas.nth(1).locator('.live-table')).toHaveCount(1)
})
