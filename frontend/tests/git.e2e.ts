import { expect, test } from '@playwright/test'

test('A5 keeps the staged review and message after an obsolete commit plan', async ({ page }) => {
  await page.addInitScript(() => {
    const bridge = window as unknown as { go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } } }
    const ok = (value: unknown) => ({ ok: true, value })
    const path = '-choice [1].md'
    let staged = false
    const status = () => ({
      id: 'snapshot', head: 'a'.repeat(40), branch: 'main', upstream: '', ahead: 0, behind: 0, busy: false,
      changes: [{ id: 'file-change', path, oldPath: '', staged: staged ? 'A' : '.', unstaged: staged ? 'M' : '?', conflict: false, allowed: true }],
    })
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
        return ok({ id: 'plan', branch: 'main', head: 'a'.repeat(40), message: request?.message, paths: [path], diff: '+selected file' })
      },
      ConfirmCommit: () => ({
        ok: false, error: { code: 'GIT_PLAN_STALE', message: 'Состояние Git изменилось.', retryable: true },
      }),
      CancelCommit: () => ok(status()),
    } } }
  })

  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  const git = page.getByRole('button', { name: 'Git', exact: true })
  await git.focus()
  await page.keyboard.press('Control+Shift+G')
  const panel = page.getByRole('dialog', { name: 'Git', exact: true })
  await panel.getByRole('checkbox', { name: '? · -choice [1].md' }).check()
  await panel.getByLabel('Сообщение коммита').fill('Рабочее сообщение')
  await panel.getByRole('button', { name: 'Подготовить коммит' }).click()
  await expect(panel.getByText('+selected file')).toBeVisible()
  await panel.getByRole('button', { name: 'Подтвердить коммит' }).click()
  await expect(panel.getByRole('alert')).toHaveText('Состояние Git изменилось.')
  await expect(panel.getByText('A · -choice [1].md')).toBeVisible()
  await panel.getByRole('button', { name: 'Оставить подготовку' }).click()
  await expect(panel.getByLabel('Сообщение коммита')).toHaveValue('Рабочее сообщение')
  await page.keyboard.press('Escape')
  await expect(panel).not.toBeVisible()
  await expect(git).toBeFocused()
})
