import { expect, test, type Page } from '@playwright/test'

const longPath = 'Очень/длинный/путь/к/документу/с/конфликтами/и/пробелами/Учебная заметка с подробным именем.md'
const binaryPath = 'assets/Вложения/Двоичное вложение.bin'
type MergeDebug = {
  plan: { generation: number }
  confirmCalls: number
  cancelCalls: number
  selectCalls: Array<Record<string, unknown>>
  resumeCalls: unknown[]
  described: unknown[]
  diagCalls: Array<Record<string, unknown>>
  setRecovery(value: Record<string, unknown>): void
}

async function installBridge(page: Page) {
  await page.addInitScript(() => {
    const bridge = window as unknown as { go?: unknown; __mergeDebug?: unknown }
    const ok = (value: unknown) => ({ ok: true, value })
    const longPath = 'Очень/длинный/путь/к/документу/с/конфликтами/и/пробелами/Учебная заметка с подробным именем.md'
    const binaryPath = 'assets/Вложения/Двоичное вложение.bin'
    let status = {
      id: 's1', head: 'a'.repeat(40), branch: 'main', upstream: 'origin/main', ahead: 1, behind: 1, busy: false, changes: [],
    }
    const makePlan = () => ({
      id: 'merge-1', branch: 'main', remote: 'origin', target: 'refs/heads/main',
      localOid: 'a'.repeat(40), remoteOid: 'b'.repeat(40), baseOid: 'c'.repeat(40),
      files: [
        {
          id: 'f1', path: longPath, status: 'modified', kind: 'text',
          local: { exists: true, oid: '1'.repeat(40), size: 40, text: 'локальный абзац\nобщий текст\nвторой локальный абзац\n' },
          remote: { exists: true, oid: '2'.repeat(40), size: 41, text: 'удалённый абзац\nобщий текст\nвторой удалённый абзац\n' },
          blocks: [
            {
              id: 'b1', kind: 'lines', local: 'локальный абзац\n', remote: 'удалённый абзац\n', base: 'исходный абзац\n',
              startLine: 1, choice: '',
            },
            {
              id: 'b2', kind: 'lines', local: 'второй локальный абзац\n', remote: 'второй удалённый абзац\n', base: 'второй исходный\n',
              startLine: 9, choice: '',
            },
          ],
          result: '', resultExists: true, resultKnown: false, resultBinary: false, resolved: false, unresolved: 2,
        },
        {
          id: 'f2', path: binaryPath, status: 'binary', kind: 'whole',
          local: { exists: true, oid: '3'.repeat(40), size: 2048, binary: true },
          remote: { exists: true, oid: '4'.repeat(40), size: 4096, binary: true },
          blocks: [{ id: 'b1', kind: 'whole', local: '', remote: '', base: '', startLine: 0, choice: '' }],
          result: '', resultExists: false, resultKnown: false, resultBinary: false, resolved: false, unresolved: 1,
        },
      ],
      unresolved: 3, generation: 0, blocked: false, truncated: false, message: 'Слияние ветки main с origin/main',
    })
    let plan = makePlan()
    let backups: unknown[] = []
    let recovery: Record<string, unknown> = {
      state: 'none', paths: [], canContinue: false, canCancel: false, unsafe: false,
    }
    let confirmCalls = 0
    let cancelCalls = 0
    const selectCalls: unknown[] = []
    const resumeCalls: unknown[] = []
    const described: unknown[] = []
    const diagCalls: unknown[] = []
    const recompute = () => {
      for (const file of plan.files as Array<Record<string, unknown> & { blocks: Array<{ choice: string }> }>) {
        const unresolved = file.blocks.filter(block => !block.choice).length
        file.unresolved = unresolved
        file.resolved = unresolved === 0
        file.resultKnown = unresolved === 0
        if (file.kind === 'text') {
          file.result = unresolved
            ? 'локальный абзац\nобщий текст\n<<<<<<< Не выбран блок >>>>>>>\n'
            : 'удалённый абзац\nобщий текст\nлокальный абзац\n'
        } else if (file.kind === 'whole') {
          file.resultExists = unresolved === 0
          file.resultBinary = unresolved === 0
          file.result = ''
        }
      }
      plan.unresolved = plan.files.reduce((total: number, file: { unresolved: number }) => total + file.unresolved, 0)
    }
    const clone = <T>(value: T): T => JSON.parse(JSON.stringify(value)) as T
    const syncReview = (action: string) => ({
      id: 'sync-1', action, remote: 'origin', branch: 'main', target: 'refs/heads/main', head: status.head, commits: [], paths: [],
    })
    const methods: Record<string, (request?: Record<string, unknown>) => unknown> = {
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
      ReadFile: () => ok({
        fileId: 'node-1', path: 'Учебная заметка с подробным именем — версия abcd1234.md', revision: 'rev-1',
        text: 'удалённый абзац\n', bom: false, eol: '\n', finalNewline: true, readOnly: false, readOnlyReason: '',
      }),
      Search: () => ok({ items: [], total: 0 }),
      GitSettings: () => ok({
        available: true, exists: true, trusted: true, remoteEnabled: true, root: 'C:\\Atlas-Fixture', parent: '',
        initBranch: 'main', readOnly: false, autoCommit: false, autoCommitAll: false, autoCommitTemplate: '{date}',
      }),
      GitStatus: () => ok(clone(status)),
      ListMergeBackups: () => ok(clone(backups)),
      MergeRecovery: () => ok(clone(recovery)),
      PrepareSync: (request?: Record<string, unknown>) => ok(syncReview(String(request?.action))),
      ConfirmSync: () => ok({ status: clone(status), unsafe: false, relation: 'diverged', nextAction: 'merge' }),
      CancelSync: () => ok({ cancelled: false }),
      PrepareMerge: () => ok(clone(plan)),
      SelectMergeBlock: (request?: Record<string, unknown>) => {
        selectCalls.push({ fileId: request?.fileId, blockId: request?.blockId, side: request?.side, planId: request?.planId })
        const file = plan.files.find(candidate => candidate.id === request?.fileId)
        const block = file?.blocks.find(candidate => candidate.id === request?.blockId)
        if (block && block.choice !== request?.side) {
          block.choice = String(request?.side)
          plan.generation++
          recompute()
        }
        return ok(clone(plan))
      },
      ConfirmMerge: (request?: Record<string, unknown>) => {
        confirmCalls++
        if (request?.generation !== plan.generation) {
          return { ok: false, error: { code: 'GIT_PLAN_STALE', message: 'План слияния устарел.', retryable: true } }
        }
        backups = [{
          operationId: 'op-1', planId: 'merge-1', branch: 'main', localOid: 'a'.repeat(40), remoteOid: 'b'.repeat(40),
          baseOid: 'c'.repeat(40), createdAt: '2026-12-20T12:00:00Z', entries: [
            { id: 'e1', path: longPath, side: 'remote', oid: 'b'.repeat(40), size: 2048, exists: true },
            { id: 'e2', path: longPath, side: 'local', oid: 'a'.repeat(40), size: 0, exists: false },
          ],
        }]
        status = { ...status, head: 'd'.repeat(40), ahead: 2, behind: 0 }
        return ok({ status: clone(status), oid: 'd'.repeat(40), paths: [longPath], operationId: 'op-1', unsafe: false })
      },
      CancelMerge: () => { cancelCalls++; plan = makePlan(); return ok({ cancelled: false }) },
      ResumeMerge: (request?: Record<string, unknown>) => {
        resumeCalls.push(request?.action)
        recovery = { state: 'none', paths: [], canContinue: false, canCancel: false, unsafe: false }
        status = { ...status, head: 'e'.repeat(40), ahead: 1, behind: 1 }
        return ok({ status: clone(status), oid: 'e'.repeat(40), paths: [longPath], operationId: 'op-9', unsafe: false })
      },
      RestoreMergeBackup: () => ok({
        id: 'node-1', name: 'Учебная заметка с подробным именем — версия abcd1234.md',
        path: 'Учебная заметка с подробным именем — версия abcd1234.md', kind: 'file', readOnly: false,
      }),
      DescribeSync: (request?: Record<string, unknown>) => {
        described.push(request?.action)
        return ok({
          action: request?.action, branch: 'main', remote: 'origin', target: 'refs/heads/main',
          transport: 'https', safeRemote: 'https://example.invalid',
          ...(request?.action === 'push' ? { pushTransport: 'ssh', safePushRemote: 'ssh://example.invalid' } : {}),
        })
      },
      DiagnoseSync: (request?: Record<string, unknown>) => {
        diagCalls.push({ action: request?.action, remote: request?.remote, target: request?.target })
        return ok({
          action: request?.action, transport: 'https', safeRemote: 'https://example.invalid',
          category: 'tls_certificate',
          hint: 'Проверьте цепочку доверия сертификата сервера в системном хранилище Windows. Не отключайте проверку TLS.',
          readable: false, readCategory: 'tls_certificate',
          pushChecked: request?.action === 'push', pushReadable: false, pushCategory: 'tls_certificate', pushUncertain: false,
          checkedAt: '2026-12-20T12:00:00Z',
          ...(request?.action === 'push' ? { pushTransport: 'ssh', safePushRemote: 'ssh://example.invalid' } : {}),
        })
      },
    }
    bridge.go = { app: { App: methods } }
    bridge.__mergeDebug = {
      get plan() { return plan },
      get confirmCalls() { return confirmCalls },
      get cancelCalls() { return cancelCalls },
      selectCalls, resumeCalls, described, diagCalls,
      setRecovery(value: Record<string, unknown>) { recovery = value },
      resetPlan() { plan = makePlan(); backups = []; recompute() },
    }
  })
}

test('resolve divergence with keyboard choices, confirmation reset, copies restore and narrow layout', async ({ page }) => {
  await page.setViewportSize({ width: 500, height: 820 })
  await installBridge(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  const gitButton = page.getByRole('button', { name: 'Git', exact: true })
  await gitButton.click()
  const panel = page.getByRole('dialog', { name: 'Git', exact: true })
  await expect(panel.getByRole('button', { name: 'Fetch', exact: true })).toBeVisible()

  // Confirmed fetch yields explicit divergence choice.
  await panel.getByRole('button', { name: 'Fetch', exact: true }).click()
  await panel.getByRole('button', { name: 'Подтвердить синхронизацию' }).click()
  const relation = panel.getByRole('region', { name: 'Результат проверки синхронизации' })
  await expect(relation.getByRole('heading', { name: 'Ветки разошлись' })).toBeVisible()
  await relation.getByRole('button', { name: 'Разрешить расхождение' }).click()

  const review = panel.getByRole('region', { name: 'Разрешение расхождения' })
  await expect(review.getByText('Файлов: 2 · Конфликтов: 3 · Не решено: 3')).toBeVisible()
  await expect(review.locator('.merge-detail-head h4')).toHaveText(longPath)
  await expect(review.locator('.merge-file-path').first()).toHaveText(longPath)
  const primary = review.locator('.merge-actions .button.primary')
  await expect(primary).toBeDisabled()
  // Narrow layout: bound inside viewport and switchable to a single column.
  const box = await panel.boundingBox()
  expect(box?.width ?? 0).toBeLessThanOrEqual(500)
  await review.getByRole('button', { name: 'Результат', exact: true }).click()
  await expect(review.locator('[data-column="result"]')).toBeVisible()
  await expect(review.locator('[data-column="local"]')).toHaveCount(0)
  await expect(review.locator('[data-column="remote"]')).toHaveCount(0)
  await review.getByRole('button', { name: 'Все колонки', exact: true }).click()
  await expect(review.locator('[data-column="local"]')).toBeVisible()

  // Keyboard selection by radio group.
  const radios = review.locator('.merge-block input[type="radio"]')
  await radios.nth(0).focus()
  await page.keyboard.press('Space')
  await expect(radios.nth(0)).toBeChecked()
  let calls = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug.selectCalls)
  expect(calls).toHaveLength(1)
  expect(calls[0]).toMatchObject({ fileId: 'f1', blockId: 'b1', side: 'local' })
  await page.keyboard.press('ArrowRight')
  await expect(radios.nth(1)).toBeChecked()
  calls = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug.selectCalls)
  expect(calls[calls.length - 1]).toMatchObject({ fileId: 'f1', blockId: 'b1', side: 'remote' })

  // Next conflict cycles to another file and focuses its first control.
  await review.getByRole('button', { name: 'Следующий конфликт' }).click()
  await expect(review.locator('.merge-detail-head h4')).toHaveText(binaryPath)
  await expect(review.locator('.merge-block input[type="radio"]').first()).toBeFocused()
  await page.keyboard.press('Space')
  calls = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug.selectCalls)
  expect(calls[calls.length - 1]).toMatchObject({ fileId: 'f2', blockId: 'b1', side: 'local' })

  // Return to the first file and resolve the remaining block.
  await review.getByRole('button', { name: 'Следующий конфликт' }).click()
  await expect(review.locator('.merge-detail-head h4')).toHaveText(longPath)
  await expect(review.locator('.merge-block.unresolved input[type="radio"]').first()).toBeFocused()
  await page.keyboard.press('Space')
  await expect(primary).toBeEnabled()
  await primary.click()
  const confirm = review.getByRole('button', { name: 'Подтвердить локальное слияние' })
  await expect(confirm).toBeVisible()
  // Changing a decision revokes the confirmation step.
  await review.locator('.merge-block').first().locator('input[type="radio"]').nth(0).check()
  await expect(confirm).toHaveCount(0)
  await expect(primary).toBeVisible()
  await primary.click()
  await review.getByRole('button', { name: 'Подтвердить локальное слияние' }).click()
  await expect(panel.getByText(/^Локальное слияние подтверждено: dddddddd/)).toBeVisible()
  await expect(panel.getByText('Сохранённые копии слияний')).toBeVisible()
  const backups = panel.getByRole('region', { name: 'Сохранённые копии слияний' })
  await expect(backups.getByText('файл удалён')).toBeVisible()
  await backups.getByRole('button', { name: 'Восстановить копию ' + longPath }).click()
  await expect(panel.getByText(/^Копия сохранена как/)).toBeVisible()
  const debug = await page.evaluate(() => {
    const value = (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug
    return { confirmCalls: value.confirmCalls, generation: value.plan.generation }
  })
  expect(debug.confirmCalls).toBe(1)
})

test('diagnostics require destination confirmation and recovery continues only after confirmation', async ({ page }) => {
  await installBridge(page)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  const gitButton = page.getByRole('button', { name: 'Git', exact: true })
  await gitButton.focus()
  await page.keyboard.press('Control+Shift+G')
  const panel = page.getByRole('dialog', { name: 'Git', exact: true })
  const diagnostics = panel.getByRole('region', { name: 'Диагностика подключения' })
  await expect(diagnostics).toBeVisible()

  await diagnostics.getByRole('button', { name: 'Проверить чтение' }).click()
  const confirmation = diagnostics.getByRole('region', { name: 'Подтверждение проверки доступа' })
  await expect(confirmation).toContainText('Транспорт: HTTPS · https://example.invalid')
  await expect(confirmation).toContainText('origin')
  let debug = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug)
  expect(debug.diagCalls).toHaveLength(0)
  await confirmation.getByRole('button', { name: 'Подтвердить проверку' }).click()
  await expect(diagnostics.getByText('Ошибка сертификата TLS')).toBeVisible()
  await expect(diagnostics.getByText(/Проверьте цепочку доверия сертификата/)).toBeVisible()
  debug = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug)
  expect(debug.diagCalls[0]).toEqual({ action: 'fetch', remote: 'origin', target: 'refs/heads/main' })
  expect(debug.described).toContain('fetch')
  await diagnostics.getByRole('button', { name: 'Повторить проверку' }).click()
  await expect(confirmation).toBeVisible()

  // Switch to push diagnostics: separate transport and destination confirmation.
  await diagnostics.getByRole('button', { name: 'Отмена' }).click()
  await diagnostics.getByRole('button', { name: 'Проверить отправку' }).click()
  const pushConfirmation = diagnostics.getByRole('region', { name: 'Подтверждение проверки доступа' })
  await expect(pushConfirmation).toContainText('Push')
  await expect(pushConfirmation).toContainText('отправка: SSH · ssh://example.invalid')
  await pushConfirmation.getByRole('button', { name: 'Подтвердить проверку' }).click()
  debug = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug)
  expect(debug.diagCalls[debug.diagCalls.length - 1]).toEqual({ action: 'push', remote: 'origin', target: 'refs/heads/main' })
  await expect(diagnostics.getByText(/Отправка: Ошибка сертификата TLS/)).toBeVisible()

  // Reopen with an interrupted merge journal and confirm continuation explicitly.
  await page.evaluate(path => {
    const debug = (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug
    debug.setRecovery({
      state: 'interrupted', operationId: 'op-9', planId: 'merge-1', branch: 'main',
      paths: [path], canContinue: true, canCancel: true, unsafe: false, phase: 'committing',
      message: 'Коммит слияния не завершён (возможно, отклонён hook). Проверьте причину и продолжить подтверждённо или отменить.',
    })
  }, longPath)
  await page.keyboard.press('Escape')
  await expect(panel).not.toBeVisible()
  await expect(gitButton).toBeFocused()
  await page.keyboard.press('Control+Shift+G')
  await expect(panel).toBeVisible()
  const recovery = panel.getByRole('region', { name: 'Незавершённое слияние' })
  await expect(recovery).toBeVisible()
  await expect(recovery).toContainText('Коммит слияния не завершён')
  await expect(recovery.locator('li', { hasText: longPath })).toBeVisible()
  await recovery.getByRole('button', { name: 'Продолжить слияние' }).click()
  await expect(recovery.getByRole('button', { name: 'Подтвердить продолжение' })).toBeVisible()
  debug = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug)
  expect(debug.resumeCalls).toHaveLength(0)
  await recovery.getByRole('button', { name: 'Подтвердить продолжение' }).click()
  await expect(panel.getByText(/^Слияние продолжено и подтверждено: eeeeeeee/)).toBeVisible()
  debug = await page.evaluate(() => (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug)
  expect(debug.resumeCalls).toEqual(['continue'])

  // Closing an unconfirmed merge view cancels the plan, starts no merge and restores focus.
  await panel.getByRole('button', { name: 'Разрешить расхождение' }).click()
  await expect(panel.getByRole('region', { name: 'Разрешение расхождения' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(panel).not.toBeVisible()
  await expect(gitButton).toBeFocused()
  await expect.poll(() => page.evaluate(() =>
    (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug.cancelCalls,
  )).toBeGreaterThanOrEqual(1)
  expect(await page.evaluate(() =>
    (window as unknown as { __mergeDebug: MergeDebug }).__mergeDebug.confirmCalls,
  )).toBe(0)
})
