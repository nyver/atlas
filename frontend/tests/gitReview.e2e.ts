import { expect, test } from '@playwright/test'

test('prefills the manual commit message and renders structured commit changes', async ({ page }) => {
  const renamePath = '1ggg/2/Технические требования.md'
  const renameOld = '1ggg/Технические требования.md'
  await page.addInitScript(() => {
    const bridge = window as unknown as { go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } } }
    const ok = (value: unknown) => ({ ok: true, value })
    let staged = false
    let committed = false
    const renamePath = '1ggg/2/Технические требования.md'
    const renameOld = '1ggg/Технические требования.md'
    const status = () => ({
      id: 'snapshot', head: committed ? 'b'.repeat(40) : 'a'.repeat(40), branch: 'main', upstream: '', ahead: 0, behind: 0, busy: false,
      changes: committed
        ? [{ id: 'next', path: 'next.md', oldPath: '', staged: '.', unstaged: '?', conflict: false, allowed: true }]
        : [
          {
            id: 'rename', path: renamePath, oldPath: renameOld,
            staged: staged ? 'R' : '.', unstaged: staged ? '.' : 'R', conflict: false, allowed: true,
          },
          {
            id: 'edit', path: 'note.md', oldPath: '',
            staged: staged ? 'M' : '.', unstaged: staged ? '.' : 'M', conflict: false, allowed: true,
          },
        ],
    })
    const diff = [
      `diff --git a/${renameOld} b/${renamePath}`,
      'similarity index 100%',
      `rename from ${renameOld}`,
      `rename to ${renamePath}`,
      'diff --git a/note.md b/note.md',
      'index 1111111..2222222 100644',
      '--- a/note.md',
      '+++ b/note.md',
      '@@ -1,3 +1,4 @@',
      ' line1',
      '-old line',
      '+new line',
      '+extra',
      ' line3',
      '',
    ].join('\n')
    bridge.go = { app: { App: {
      RecentProfiles: () => ok([]),
      ChooseVault: () => ok({
        cancelled: false,
        session: {
          sessionId: 'session', rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: '', fts5: false,
          layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280 },
        },
      }),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      OperationsJournal: () => ok([]),
      ListDir: () => ok({ items: [], nextCursor: '', skipped: 0 }),
      GitSettings: () => ok({
        available: true, exists: true, trusted: true, remoteEnabled: false, root: 'C:\\Atlas-Fixture', parent: '', initBranch: 'main', readOnly: false,
      }),
      GitStatus: () => ok(status()),
      PrepareCommit: request => {
        staged = true
        return ok({
          id: 'plan', branch: 'main', head: 'a'.repeat(40), message: request?.message,
          paths: [renamePath, 'note.md'], diff,
        })
      },
      ConfirmCommit: () => {
        committed = true
        staged = false
        return ok({ oid: 'b'.repeat(40), status: status() })
      },
      CancelCommit: () => ok(status()),
    } } }
  })

  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await page.getByRole('button', { name: 'Git', exact: true }).click()
  const panel = page.getByRole('dialog', { name: 'Git', exact: true })
  const message = panel.getByLabel('Сообщение коммита')
  await expect(message).toHaveValue(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)
  await expect(panel.getByText(/Сообщение подставлено по шаблону из настроек Git/)).toBeVisible()
  await message.fill('Ручное сообщение')
  const worktreeChecks = panel.locator('.git-change-list input[type="checkbox"]')
  await worktreeChecks.nth(0).check()
  await expect(message).toHaveValue('Ручное сообщение')
  await worktreeChecks.nth(1).check()
  await expect(message).toHaveValue('Ручное сообщение')
  await panel.getByRole('button', { name: 'Подготовить коммит' }).click()

  await expect(panel.getByText('Файлов: 2')).toBeVisible()
  await expect(panel.locator('.diff-summary')).toContainText('+2')
  await expect(panel.locator('.diff-summary')).toContainText('−1')
  await expect(panel.getByText('similarity index 100%')).toHaveCount(0)
  await expect(panel.locator('.git-code')).toHaveCount(0)

  const renameToggle = panel.locator('.diff-file-toggle').filter({ hasText: 'Переименован' })
  await expect(renameToggle).toContainText(`${renameOld} → ${renamePath}`)
  await expect(renameToggle).toContainText('100%')
  await expect(renameToggle).toContainText('+0')
  await expect(renameToggle).toContainText('−0')
  await expect(panel.getByText('Файл переименован без изменения содержимого (сходство 100%).')).toBeVisible()

  const editToggle = panel.locator('.diff-file-toggle').filter({ hasText: 'note.md' })
  await expect(editToggle).toContainText('Изменён')
  await expect(editToggle).toContainText('+2')
  await expect(editToggle).toContainText('−1')
  await expect(panel.locator('.diff-hunk-header')).toHaveText('@@ -1,3 +1,4 @@')
  const addedLines = panel.locator('.diff-line.diff-add')
  await expect(addedLines).toHaveCount(2)
  await expect(addedLines.first().locator('.diff-num').nth(0)).toHaveText('')
  await expect(addedLines.first().locator('.diff-num').nth(1)).toHaveText('2')
  await expect(panel.locator('.diff-line.diff-del')).toContainText('old line')

  await panel.getByRole('button', { name: 'Свернуть всё' }).click()
  await expect(renameToggle).toHaveAttribute('aria-expanded', 'false')
  await expect(editToggle).toHaveAttribute('aria-expanded', 'false')
  await expect(panel.locator('.diff-line').first()).toBeHidden()
  await panel.getByRole('button', { name: 'Развернуть всё' }).click()
  await expect(editToggle).toHaveAttribute('aria-expanded', 'true')
  await expect(panel.locator('.diff-line').first()).toBeVisible()
  await editToggle.click()
  await expect(editToggle).toHaveAttribute('aria-expanded', 'false')
  await expect(panel.locator('.diff-line').first()).toBeHidden()

  await panel.getByRole('button', { name: 'Подтвердить коммит' }).click()
  await expect(panel.getByText(/^Коммит bbbbbbbb/)).toBeVisible()
  const nextMessage = panel.getByLabel('Сообщение коммита')
  await expect(nextMessage).toHaveValue(/^\d{4}-\d{2}-\d{2} \d{2}:\d{2}:\d{2}$/)
  await expect(nextMessage).not.toHaveValue('Ручное сообщение')
})
