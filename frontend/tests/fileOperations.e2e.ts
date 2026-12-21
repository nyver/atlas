import { expect, test, type Page } from '@playwright/test'
import { projectCommand } from './menuHelpers'

type FixtureNode = { id: string; name: string; path: string; kind: string; readOnly: boolean }
type FixtureEntry = { id: string; kind: string; object: string; oldPath: string; newPath: string; at: string }
type FileOpsMock = {
  conflictNextUndo: boolean
  deleteRisk: boolean
  undoRisk: boolean
  calls: { method: string; request: Record<string, unknown> }[]
}

async function setup(page: Page) {
  await page.addInitScript(() => {
    const ok = (value: unknown) => ({ ok: true, value })
    const fail = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: false } })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: '',
      fts5: false, layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
    }
    const state: FileOpsMock = { conflictNextUndo: false, deleteRisk: false, undoRisk: false, calls: [] }
    ;(window as unknown as { fileOps: FileOpsMock }).fileOps = state
    let sequence = 0
    let nodes: FixtureNode[] = [
      { id: 'note', name: 'Цель.md', path: 'Цель.md', kind: 'note', readOnly: false },
      { id: 'folder', name: 'Папка', path: 'Папка', kind: 'directory', readOnly: false },
      { id: 'archive', name: 'Архив', path: 'Архив', kind: 'directory', readOnly: false },
      { id: 'copies', name: 'Копии', path: 'Копии', kind: 'directory', readOnly: false },
    ]
    let journal: FixtureEntry[] = []
    const deleted = new Map<string, FixtureNode>()
    const byId = (id: string) => nodes.find(node => node.id === id)
    const baseName = (value: string) => value.slice(value.lastIndexOf('/') + 1)
    const parentOf = (value: string) => value.includes('/') ? value.slice(0, value.lastIndexOf('/')) : '.'
    const joinPath = (directory: string, name: string) => !directory || directory === '.' ? name : `${directory}/${name}`
    const itemsFor = (id: string) => {
      const parent = id === 'root' ? '.' : byId(id)?.path
      if (parent === undefined) return []
      return nodes.filter(node => parentOf(node.path) === parent).map(node => ({ ...node }))
    }
    const record = (method: string, request: Record<string, unknown> = {}) => {
      state.calls.push({ method, request })
    }
    const addJournal = (kind: string, object: string, oldPath: string, newPath: string) => {
      journal.unshift({ id: 'entry-' + ++sequence, kind, object, oldPath, newPath, at: new Date().toISOString() })
    }
    const derivedName = (name: string, directory: boolean) => {
      if (directory) return `${name} (копия)`
      const at = name.lastIndexOf('.')
      return at > 0 ? `${name.slice(0, at)} (копия)${name.slice(at)}` : `${name} (копия)`
    }
    const documentFor = (node: FixtureNode) => ({
      fileId: node.id, path: node.path, revision: 'r1', text: `# ${node.name}\n`, bom: false, eol: 'LF',
      finalNewline: true, readOnly: false, readOnlyReason: '',
    })
    const undo = (entry: FixtureEntry, request: Record<string, unknown>) => {
      record(request.entryId ? 'UndoOperation' : 'UndoLastOperation', request)
      if (entry.kind === 'delete') {
        const saved = deleted.get(entry.id)
        if (!saved) return fail('UNDO_UNAVAILABLE', 'Объект больше недоступен.')
        if (state.conflictNextUndo && !request.acceptAlternative) {
          state.conflictNextUndo = false
          const proposed = derivedName(saved.name, saved.kind === 'directory')
          return ok({
            entryId: entry.id, kind: 'delete', previousPath: entry.oldPath,
            links: { updated: [], skipped: [] },
            conflict: {
              kind: 'name', path: entry.oldPath, proposedName: proposed,
              proposedPath: joinPath(parentOf(entry.oldPath), proposed), message: 'Исходный путь занят.',
            },
          })
        }
        const name = request.acceptAlternative ? derivedName(saved.name, saved.kind === 'directory') : saved.name
        const restored = { ...saved, name, path: joinPath(parentOf(entry.oldPath), name) }
        nodes = [...nodes, restored]
        deleted.delete(entry.id)
        journal = journal.filter(item => item.id !== entry.id)
        return ok({
          entryId: entry.id, kind: 'delete', previousPath: entry.oldPath, path: restored.path,
          node: restored, links: { updated: [], skipped: [] },
        })
      }
      if (entry.kind === 'rename' || entry.kind === 'move') {
        const node = nodes.find(item => item.path === entry.newPath)
        if (!node) return fail('UNDO_UNAVAILABLE', 'Объект больше недоступен.')
        const oldPrefix = entry.newPath
        const newPrefix = entry.oldPath
        nodes = nodes.map(item => {
          if (item.path === oldPrefix) return { ...item, path: newPrefix, name: baseName(newPrefix) }
          if (item.path.startsWith(oldPrefix + '/')) return { ...item, path: newPrefix + item.path.slice(oldPrefix.length) }
          return item
        })
        const moved = nodes.find(item => item.path === newPrefix) ?? { ...node, path: newPrefix, name: baseName(newPrefix) }
        journal = journal.filter(item => item.id !== entry.id)
        return ok({
          entryId: entry.id, kind: entry.kind, previousPath: entry.newPath, path: newPrefix, node: moved,
          links: { updated: ['Источник.md'], skipped: [] },
        })
      }
      if (entry.kind === 'copy' && state.undoRisk && !request.acceptRisk) {
        return ok({
          entryId: entry.id, kind: 'copy', previousPath: entry.newPath,
          links: { updated: [], skipped: [] },
          conflict: { kind: 'delete_risk', path: entry.newPath, message: 'На копию есть ссылки.' },
          deletePreview: {
            nodeId: 'copy-node', path: entry.newPath, kind: 'note', total: 1, counts: { note: 1 }, busy: [],
            planId: 'undo-plan-' + entry.id, permanent: false, linkCount: 1, partial: false,
            links: [{ sourcePath: 'Источник.md', line: 2, unsaved: false, target: entry.newPath, state: 'resolved' }],
          },
        })
      }
      const index = nodes.findIndex(item => item.path === entry.newPath)
      if (index >= 0) nodes = [...nodes.slice(0, index), ...nodes.slice(index + 1)]
      journal = journal.filter(item => item.id !== entry.id)
      return ok({ entryId: entry.id, kind: entry.kind, previousPath: entry.newPath, links: { updated: [], skipped: [] } })
    }
    ;(window as unknown as { go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } } }).go = {
      app: {
        App: {
          ChooseVault: () => ok({ cancelled: false, session }),
          RecentProfiles: () => ok([]),
          CloseVault: () => ok({}),
          SaveLayout: () => ok({}),
          DiscardBuffer: () => ok({}),
          ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
          ListDir: request => ok({ items: itemsFor(String(request?.dirId)), nextCursor: '', skipped: 0 }),
          ReadFile: request => {
            const node = byId(String(request?.fileId))
            return node ? ok(documentFor(node)) : fail('FILE_MISSING', 'Файл недоступен.')
          },
          RefreshFile: request => {
            const node = byId(String(request?.fileId))
            return node ? ok(documentFor(node)) : fail('FILE_MISSING', 'Файл недоступен.')
          },
          PutDraft: () => ok({}),
          SaveFile: () => ok({}),
          JobStatus: () => ok({
            jobId: 'job', state: 'ready', available: true, partial: false, running: false,
            scanned: 0, indexed: 0, failed: 0, skipped: 0, generation: 1, seq: 1, code: '',
          }),
          DeletePreview: request => {
            const node = byId(String(request?.nodeId))
            if (!node) return fail('FILE_MISSING', 'Объект недоступен.')
            return ok({
              nodeId: node.id, path: node.path, kind: node.kind, total: 1,
              counts: { [node.kind]: 1 }, busy: [], planId: 'plan-' + ++sequence,
              permanent: Boolean(request?.permanent), linkCount: state.deleteRisk ? 1 : 0,
              partial: false,
              links: state.deleteRisk
                ? [{ sourcePath: 'Цель.md', line: 3, unsaved: true, target: node.path, state: 'resolved' }]
                : [],
            })
          },
          DeleteNode: request => {
            record('DeleteNode', request ?? {})
            const node = byId(String(request?.nodeId))
            if (!node) return fail('FILE_MISSING', 'Объект недоступен.')
            if (!request?.planId) return fail('DELETE_PLAN', 'Подтверждение устарело. Проверьте удаление заново.')
            if (state.deleteRisk && !request?.acceptRisk) return fail('DELETE_RISK', 'Требуется согласие с риском.')
            const removing = nodes.filter(item => item.path === node.path || item.path.startsWith(node.path + '/'))
            nodes = nodes.filter(item => !removing.includes(item))
            if (!request?.permanent) {
              const entry: FixtureEntry = {
                id: 'entry-' + ++sequence, kind: 'delete', object: node.name, oldPath: node.path, newPath: '', at: new Date().toISOString(),
              }
              deleted.set(entry.id, node)
              journal.unshift(entry)
            }
            return ok({ removed: removing.map(item => item.path), remaining: [] })
          },
          RenameNode: request => {
            record('RenameNode', request ?? {})
            const node = byId(String(request?.nodeId))
            if (!node) return fail('FILE_MISSING', 'Объект недоступен.')
            const name = String(request?.name)
            const oldPath = node.path
            const newPath = joinPath(parentOf(oldPath), name)
            node.path = newPath
            node.name = name
            addJournal('rename', name, oldPath, newPath)
            return ok({ node: { ...node }, links: { updated: ['Источник.md'], skipped: [] } })
          },
          MoveNode: request => {
            record('MoveNode', request ?? {})
            const node = byId(String(request?.nodeId))
            const target = String(request?.targetDirId) === 'root' ? undefined : byId(String(request?.targetDirId))
            if (!node) return fail('FILE_MISSING', 'Объект недоступен.')
            const oldPath = node.path
            const newPath = joinPath(target?.path ?? '.', node.name)
            const prefix = oldPath
            nodes = nodes.map(item => {
              if (item.path === prefix) return { ...item, path: newPath }
              if (item.path.startsWith(prefix + '/')) return { ...item, path: newPath + item.path.slice(prefix.length) }
              return item
            })
            addJournal('move', node.name, oldPath, newPath)
            return ok({ node: { ...(byId(node.id) ?? node) }, links: { updated: ['Источник.md'], skipped: [] } })
          },
          CopyNode: request => {
            record('CopyNode', request ?? {})
            const source = byId(String(request?.nodeId))
            const target = String(request?.targetDirId) === 'root' ? undefined : byId(String(request?.targetDirId))
            if (!source) return fail('FILE_MISSING', 'Объект недоступен.')
            const newPath = joinPath(target?.path ?? '.', source.name)
            if (nodes.some(item => item.path.toLowerCase() === newPath.toLowerCase())) {
              return fail('TARGET_CONFLICT', 'Имя уже занято.')
            }
            const copy: FixtureNode = { ...source, id: 'copy-' + ++sequence, path: newPath }
            nodes = [...nodes, copy]
            addJournal('copy', copy.name, source.path, newPath)
            return ok({ node: { ...copy } })
          },
          DuplicateNode: request => {
            record('DuplicateNode', request ?? {})
            const source = byId(String(request?.nodeId))
            if (!source) return fail('FILE_MISSING', 'Объект недоступен.')
            const name = derivedName(source.name, source.kind === 'directory')
            const copy: FixtureNode = {
              ...source, id: 'copy-' + ++sequence, name, path: joinPath(parentOf(source.path), name),
            }
            nodes = [...nodes, copy]
            addJournal('copy', copy.name, source.path, copy.path)
            return ok({ node: { ...copy } })
          },
          MovePreview: request => {
            record('MovePreview', request ?? {})
            return ok({ nodeId: String(request?.nodeId), targetDirId: String(request?.targetDirId), linkCount: 2 })
          },
          RefactorPreview: request => {
            record('RefactorPreview', request ?? {})
            const operation = String(request?.operation ?? 'replace')
            return ok({
              planId: 'plan-' + ++sequence, operation, fileCount: 1, readyCount: 1, unavailableCount: 0, editCount: 1,
              files: [{ path: 'Источник.md', revision: 'r1', state: 'ready', editCount: 1 }],
            })
          },
          RefactorDiff: request => {
            record('RefactorDiff', request ?? {})
            return ok({
              path: String(request?.path ?? 'Источник.md'),
              diff: 'diff --git a/Источник.md b/Источник.md\n--- a/Источник.md\n+++ b/Источник.md\n@@ -1,1 +1,1 @@\n-old\n+new',
              offset: Number(request?.offset ?? 0), limit: Number(request?.limit ?? 2000), totalLines: 6, nextOffset: 6, more: false,
            })
          },
          RefactorApply: request => {
            record('RefactorApply', request ?? {})
            return ok({ planId: String(request?.planId ?? ''), operation: 'replace', state: 'applied', applied: ['Источник.md'], skipped: [], rolledBack: [] })
          },
          RefactorResume: request => {
            record('RefactorResume', request ?? {})
            return ok({ planId: String(request?.planId ?? ''), operation: 'replace', state: 'applied', applied: ['Источник.md'], skipped: [], rolledBack: [] })
          },
          RefactorRollback: request => {
            record('RefactorRollback', request ?? {})
            return ok({ planId: String(request?.planId ?? ''), operation: 'replace', state: 'rolled_back', applied: [], skipped: [], rolledBack: ['Источник.md'] })
          },
          RefactorCancel: request => {
            record('RefactorCancel', request ?? {})
            return ok({})
          },
          ListBrokenLinks: () => ok([
            { sourcePath: 'Источник.md', revision: 'r1', line: 2, raw: 'Нет', relation: 'wiki', wiki: true, state: 'missing' },
          ]),
          OperationsJournal: () => ok(journal.map(entry => ({ ...entry }))),
          UndoLastOperation: request => {
            const entry = journal[0]
            if (!entry) return fail('NOTHING_TO_UNDO', 'Отменять нечего.')
            return undo(entry, request ?? {})
          },
          UndoOperation: request => {
            const entry = journal.find(item => item.id === String(request?.entryId))
            if (!entry) return fail('UNDO_UNAVAILABLE', 'Запись журнала недоступна.')
            return undo(entry, request ?? {})
          },
        },
      },
    }
  })
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('button', { name: 'Учебная база', exact: true })).toBeVisible()
}

test('удаление папки в корзину, Ctrl+Z и отмена переименования с обновлением ссылок', async ({ page }) => {
  await setup(page)
  const folder = page.locator('[data-node-id="folder"]')
  await folder.click({ button: 'right' })
  await page.getByRole('menuitem', { name: /Удалить/ }).click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('button', { name: 'Удалить в корзину' })).toBeEnabled()
  await dialog.getByRole('button', { name: 'Удалить в корзину' }).click()
  await expect(folder).toHaveCount(0)
  const journal = page.locator('.tree-journal')
  await expect(journal).toContainText('Удаление')
  await expect(journal).toContainText('Папка')
  const calls = await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls)
  expect(calls.find(call => call.method === 'DeleteNode')?.request.permanent).toBeFalsy()

  await page.getByRole('button', { name: 'Учебная база', exact: true }).focus()
  await page.keyboard.press('Control+z')
  await expect(page.locator('[data-node-id="folder"]')).toBeVisible()
  await expect(journal).toContainText('Обратимых операций пока нет.')

  const note = page.locator('[data-node-id="note"]')
  await note.click({ button: 'right' })
  await page.getByRole('menuitem', { name: /Переименовать/ }).click()
  let renameDialog = page.getByRole('dialog')
  await renameDialog.locator('input').fill('Новое.md')
  await renameDialog.getByRole('button', { name: 'Переименовать' }).click()
  let previewDialog = page.getByRole('dialog')
  await expect(previewDialog.getByRole('heading', { name: 'Предпросмотр переименования' })).toBeVisible()
  await expect(previewDialog).toContainText('Источник.md')
  await previewDialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(note).toContainText('Цель.md')
  const renameBeforeConfirm = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .filter(call => call.method === 'RenameNode').length
  expect(renameBeforeConfirm).toBe(0)
  await note.click({ button: 'right' })
  await page.getByRole('menuitem', { name: /Переименовать/ }).click()
  renameDialog = page.getByRole('dialog')
  await renameDialog.locator('input').fill('Новое.md')
  await renameDialog.getByRole('button', { name: 'Переименовать' }).click()
  previewDialog = page.getByRole('dialog')
  await expect(previewDialog.getByRole('heading', { name: 'Предпросмотр переименования' })).toBeVisible()
  await expect(previewDialog).toContainText('+new')
  await previewDialog.getByRole('button', { name: 'Переименовать' }).click()
  await expect(page.locator('[data-node-id="note"]')).toContainText('Новое.md')
  await expect(page.locator('.message.global-message[role="status"]')).toContainText('Ссылки обновлены: 1')
  await expect(journal).toContainText('Переименование')
  await expect(journal).toContainText('Цель.md → Новое.md')
  await journal.locator('.journal-entry').getByRole('button', { name: 'Отменить: Новое.md' }).click()
  await expect(page.locator('[data-node-id="note"]')).toContainText('Цель.md')
  await expect(page.locator('.message.global-message[role="status"]')).toContainText('Ссылки обновлены: 1')
  await expect(journal).toContainText('Обратимых операций пока нет.')

  await page.evaluate(() => { (window as unknown as { fileOps: FileOpsMock }).fileOps.conflictNextUndo = true })
  await page.locator('[data-node-id="folder"]').click({ button: 'right' })
  await page.getByRole('menuitem', { name: /Удалить/ }).click()
  const deleteDialog = page.getByRole('dialog')
  await expect(deleteDialog.getByRole('button', { name: 'Удалить в корзину' })).toBeEnabled()
  await deleteDialog.getByRole('button', { name: 'Удалить в корзину' }).click()
  await page.getByRole('button', { name: 'Учебная база', exact: true }).focus()
  await page.keyboard.press('Control+z')
  const conflict = page.getByRole('dialog')
  await expect(conflict.getByRole('heading', { name: 'Исходный путь занят' })).toBeVisible()
  await expect(conflict).toContainText('Папка (копия)')
  await conflict.getByRole('button', { name: 'Восстановить под свободным именем' }).click()
  await expect(page.locator('.tree-row').filter({ hasText: 'Папка (копия)' })).toBeVisible()
  const undoCall = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .filter(call => call.method === 'UndoLastOperation').at(-1)
  expect(undoCall?.request.acceptAlternative).toBe(true)
  await expect(journal).toContainText('Обратимых операций пока нет.')
})

test('Shift+Delete удаляет безвозвратно, а Esc отменяет диалог с возвратом фокуса', async ({ page }) => {
  await setup(page)
  const folder = page.locator('[data-node-id="folder"]')
  await folder.focus()
  await folder.press('Shift+Delete')
  const dialog = page.getByRole('dialog')
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('checkbox', { name: /Удалить безвозвратно/ })).toBeChecked()
  await expect(dialog.getByRole('button', { name: 'Удалить безвозвратно' })).toBeEnabled()
  await page.keyboard.press('Escape')
  await expect(dialog).toBeHidden()
  await expect(folder).toBeFocused()
  expect((await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .filter(call => call.method === 'DeleteNode')).toHaveLength(0)

  await folder.press('Shift+Delete')
  await dialog.getByRole('button', { name: 'Удалить безвозвратно' }).click()
  await expect(folder).toHaveCount(0)
  const deleteCall = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .find(call => call.method === 'DeleteNode')
  expect(deleteCall?.request).toMatchObject({ permanent: true })
  expect('acceptRisk' in (deleteCall?.request ?? {})).toBe(false)
  expect(typeof deleteCall?.request.planId).toBe('string')
  await expect(page.locator('.tree-journal')).toContainText('Обратимых операций пока нет.')
})

test('предупреждает о ссылках при удалении и не меняет открытую заметку', async ({ page }) => {
  await setup(page)
  await page.evaluate(() => { (window as unknown as { fileOps: FileOpsMock }).fileOps.deleteRisk = true })
  await page.locator('[data-node-id="note"]').click()
  await expect(page.getByRole('heading', { name: 'Цель.md' })).toBeVisible()
  const folder = page.locator('[data-node-id="folder"]')
  await folder.focus()
  await folder.press('Delete')
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByText('Ссылок: 1')).toBeVisible()
  await expect(dialog.getByText('Цель.md · строка 3')).toBeVisible()
  await expect(dialog.getByText('несохранённая версия')).toBeVisible()
  const confirm = dialog.getByRole('button', { name: 'Удалить в корзину' })
  await expect(confirm).toBeDisabled()
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toBeHidden()
  await expect(folder).toBeVisible()
  expect((await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .filter(call => call.method === 'DeleteNode')).toHaveLength(0)

  await folder.press('Delete')
  await dialog.getByRole('checkbox', { name: /Согласен с риском/ }).check()
  await confirm.click()
  await expect(folder).toHaveCount(0)
  const deleteCall = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .find(call => call.method === 'DeleteNode')
  expect(deleteCall?.request).toMatchObject({ permanent: false, acceptRisk: true })
  await expect(page.getByRole('heading', { name: 'Цель.md' })).toBeVisible()
  await expect(page.locator('.document')).toContainText('Цель.md')
})

test('отмена копии из журнала со ссылками требует согласие и сохраняет запись при отказе', async ({ page }) => {
  await setup(page)
  await page.evaluate(() => { (window as unknown as { fileOps: FileOpsMock }).fileOps.undoRisk = true })
  await page.locator('[data-node-id="note"]').focus()
  await page.keyboard.press('Control+d')
  await expect(page.locator('[data-node-id^="copy-"]')).toBeVisible()
  const journal = page.locator('.tree-journal')
  const undoButton = journal.getByRole('button', { name: 'Отменить: Цель (копия).md' })
  await undoButton.click()
  const dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Удаление копии со ссылками' })).toBeVisible()
  await expect(dialog.getByText('Источник.md · строка 2')).toBeVisible()
  const confirm = dialog.getByRole('button', { name: 'Удалить копию' })
  await expect(confirm).toBeDisabled()
  await dialog.getByRole('button', { name: 'Отмена' }).click()
  await expect(dialog).toBeHidden()
  await expect(page.locator('[data-node-id^="copy-"]')).toBeVisible()
  await expect(journal).toContainText('Цель (копия).md')

  await undoButton.click()
  await dialog.getByRole('checkbox', { name: /Согласен с риском/ }).check()
  await confirm.click()
  await expect(page.locator('[data-node-id^="copy-"]')).toHaveCount(0)
  await expect(journal).toContainText('Обратимых операций пока нет.')
  const call = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .filter(item => item.method === 'UndoOperation').at(-1)
  expect(call?.request).toMatchObject({ acceptRisk: true, confirmChangedCopy: false, planId: expect.any(String) })
})

test('копирование, дублирование и перетаскивание с предпросмотром ссылок', async ({ page }) => {
  await setup(page)
  const note = page.locator('[data-node-id="note"]')
  await note.focus()
  await page.keyboard.press('Control+c')
  await expect(page.locator('.message.global-message[role="status"]')).toContainText('Скопировано: Цель.md')
  await page.locator('[data-node-id="copies"]').click()
  await page.locator('[data-node-id="copies"]').focus()
  await page.keyboard.press('Control+v')
  await expect(page.locator('[data-node-id^="copy-"]').filter({ hasText: 'Цель.md' })).toBeVisible()
  const copyCall = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .find(call => call.method === 'CopyNode')
  expect(copyCall?.request.targetDirId).toBe('copies')
  await expect(page.locator('.tree-journal')).toContainText('Копирование')
  await expect(page.locator('.tree-journal')).toContainText('Копии/Цель.md')

  await note.focus()
  await page.keyboard.press('Control+d')
  await expect(page.locator('[data-node-id^="copy-"]').filter({ hasText: 'Цель (копия).md' })).toBeVisible()
  const duplicateCall = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .find(call => call.method === 'DuplicateNode')
  expect(duplicateCall?.request.nodeId).toBe('note')

  const dragStart = async () => page.evaluate(() => {
    const source = document.querySelector('[data-node-id="folder"]')
    const target = document.querySelector('[data-node-id="archive"]')
    if (!source || !target) throw new Error('drag nodes missing')
    const transfer = new DataTransfer()
    ;(window as unknown as { drag: { target: Element; transfer: DataTransfer } }).drag = { target, transfer }
    source.dispatchEvent(new DragEvent('dragstart', { bubbles: true, cancelable: true, dataTransfer: transfer }))
    target.dispatchEvent(new DragEvent('dragover', { bubbles: true, cancelable: true, dataTransfer: transfer }))
  })
  await dragStart()
  await expect(page.locator('.tree-drop-status')).toContainText('Архив')
  await expect(page.locator('.tree-drop-status')).toContainText('2')
  const beforeEscape = await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls
    .filter(call => call.method === 'MoveNode').length)
  await page.keyboard.press('Escape')
  await expect(page.locator('.tree-drop-status')).toHaveCount(0)
  const afterEscape = await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls
    .filter(call => call.method === 'MoveNode').length)
  expect(afterEscape).toBe(beforeEscape)

  await dragStart()
  await expect(page.locator('.tree-drop-status')).toContainText('2')
  await page.evaluate(() => {
    const drag = (window as unknown as { drag: { target: Element; transfer: DataTransfer } }).drag
    drag.target.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: drag.transfer }))
  })
  let movePreview = page.getByRole('dialog')
  await expect(movePreview.getByRole('heading', { name: 'Предпросмотр перемещения' })).toBeVisible()
  await movePreview.getByRole('button', { name: 'Отмена' }).click()
  await expect(page.locator('[data-node-id="folder"]')).toBeVisible()

  await dragStart()
  await expect(page.locator('.tree-drop-status')).toContainText('2')
  await page.evaluate(() => {
    const drag = (window as unknown as { drag: { target: Element; transfer: DataTransfer } }).drag
    drag.target.dispatchEvent(new DragEvent('drop', { bubbles: true, cancelable: true, dataTransfer: drag.transfer }))
  })
  movePreview = page.getByRole('dialog')
  await expect(movePreview.getByRole('heading', { name: 'Предпросмотр перемещения' })).toBeVisible()
  await expect(movePreview).toContainText('+new')
  await movePreview.getByRole('button', { name: 'Переместить' }).click()
  await expect(page.locator('.message.global-message[role="status"]')).toContainText('Ссылки обновлены: 1')
  const moves = (await page.evaluate(() => (window as unknown as { fileOps: FileOpsMock }).fileOps.calls))
    .filter(call => call.method === 'MoveNode')
  expect(moves).toHaveLength(1)
  const moveCall = moves[0]
  expect(moveCall?.request.nodeId).toBe('folder')
  expect(moveCall?.request.targetDirId).toBe('archive')
  await expect(page.locator('.tree-journal')).toContainText('Папка → Архив/Папка')
})

test('операции через диалог: глобальная замена по regex и переименование тега', async ({ page }) => {
  await setup(page)
  await projectCommand(page, 'Операции')
  let dialog = page.getByRole('dialog')
  await expect(dialog.getByRole('heading', { name: 'Операции с базой' })).toBeVisible()
  await dialog.getByLabel('Регулярное выражение').fill('(\\w+)-(\\d+)')
  await dialog.getByLabel('Замена').fill('$2:$1')
  await dialog.getByRole('button', { name: 'Предпросмотр' }).click()
  let previewDialog = page.getByRole('dialog')
  await expect(previewDialog.getByRole('heading', { name: 'Глобальная замена текста' })).toBeVisible()
  await expect(previewDialog).toContainText('Файлов: 1')
  await previewDialog.getByRole('button', { name: 'Заменить' }).click()
  await expect(previewDialog).toContainText('Операция применена.')
  await previewDialog.getByRole('button', { name: 'Закрыть' }).click()

  await projectCommand(page, 'Операции')
  dialog = page.getByRole('dialog')
  await dialog.getByLabel('Операция').selectOption('rename_tag')
  await dialog.getByLabel('Старый тег').fill('old')
  await dialog.getByLabel('Новый тег').fill('new')
  await dialog.getByRole('button', { name: 'Предпросмотр' }).click()
  previewDialog = page.getByRole('dialog')
  await expect(previewDialog.getByRole('heading', { name: 'Переименование тега' })).toBeVisible()
  await expect(previewDialog).toContainText('+new')
  await previewDialog.getByRole('button', { name: 'Отмена' }).click()
})
