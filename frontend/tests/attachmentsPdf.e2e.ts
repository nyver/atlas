import { expect, test, type Page } from '@playwright/test'

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlas: {
    text: string
    revision: string
    pdfRevision: string
    pdfCalls: Record<string, unknown>[]
    pdfCancelled: string[]
    pdfDiagnostic: boolean
    holdNextRender: boolean
    releaseRender?: () => void
    scanStarted: number
    scanPolls: number
    scanCancelled: boolean
    cancelCalls: number
    slowScan: boolean
    partialScan: boolean
    stalePage: boolean
    emptyPages: boolean
    extraUsage: boolean
    panelPdf: boolean
    indexedFail: boolean
    imported: Record<string, unknown>[]
    openIndexed: Record<string, unknown>[]
  }
}

async function setup(page: Page, initial = '# Заметка\n\nТекст заметки.\n') {
  await page.addInitScript(initialText => {
    const tinyPng = 'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAQAAAC1HAwCAAAAC0lEQVR42mP8/x8AAwMCAO+/r1sAAAAASUVORK5CYII='
    const w = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const session = {
      sessionId: 'session', rootId: 'root', name: 'База', vaultId: 'vault', initialFileId: 'note', fts5: false,
      layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
    }
    w.atlas = {
      text: initialText, revision: 'sha256:' + 'a'.repeat(64), pdfRevision: 'sha256:' + 'd'.repeat(64),
      pdfCalls: [], pdfCancelled: [], pdfDiagnostic: false, holdNextRender: false,
      scanStarted: 0, scanPolls: 0, scanCancelled: false, cancelCalls: 0, slowScan: false,
      partialScan: false, stalePage: false, emptyPages: false, extraUsage: false, panelPdf: false,
      indexedFail: false, imported: [], openIndexed: [],
    }
    let revision = w.atlas.revision
    const items = [
      { id: 'note', name: '00 Главная.md', path: '00 Главная.md', kind: 'note', readOnly: false },
      { id: 'pdf', name: 'Документ.pdf', path: 'Документ.pdf', kind: 'unsupported', readOnly: false },
    ]
    const statusRunning = { jobId: 'scan-job', state: 'running', running: true, available: false, stale: false,
      partial: false, scannedNotes: 0, scannedFiles: 0, buffers: 0, seq: 1 }
    const statusReady = { ...statusRunning, state: 'ready', running: false, available: true, partial: false,
      scannedNotes: 1, scannedFiles: 1, buffers: 0, seq: 2 }
    const usage = {
      target: 'Вложения/использован.zip', sourcePath: '00 Главная.md', sourceRevision: revision,
      sourceKind: 'saved', unsaved: false, line: 2, raw: 'Вложения/использован.zip', label: 'файл',
      wiki: false, relation: 'markdown', state: 'resolved',
    }
    const missingUsage = { ...usage, target: 'Вложения/пропал.pdf',
      expectedPath: 'Вложения/пропал.pdf', raw: 'Вложения/пропал.pdf', state: 'missing' }
    const unsavedUsage = { ...usage, sourceKind: 'buffer', unsaved: true, tabId: 'tab-note', editSeq: 7,
      line: 5, raw: 'Вложения/использован.zip' }
    const fileText = () => {
      const node = items[0]
      return ok({ fileId: node.id, path: node.path, text: w.atlas.text, revision, bom: false, eol: 'LF',
        readOnly: false, finalNewline: true })
    }
    w.go = { app: { App: {
      ChooseVault: () => ok({ cancelled: false, session }),
      RecentProfiles: () => ok([]), ListDir: () => ok({ items, nextCursor: '', skipped: 0 }),
      ReadFile: fileText, RefreshFile: fileText, SaveLayout: () => ok({}), CloseVault: () => ok({}),
      OperationsJournal: () => ok([]), DiscardBuffer: () => ok({}), ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      PutDraft: () => ok({}), SaveFile: request => {
        w.atlas.text = String(request?.text)
        revision += '-saved'
        return ok({ fileId: 'note', revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
      },
      JobStatus: () => ok({ jobId: 'job', state: 'ready', available: true, partial: false, running: false,
        scanned: 1, indexed: 1, failed: 0, skipped: 0, generation: 1, seq: 1, code: '' }),
      ResolveVaultPath: request => request?.path === '00 Главная.md'
        ? ok(items[0])
        : request?.path === 'Документ.pdf'
          ? ok(items[1])
          : { ok: false, error: { code: 'FILE_MISSING', message: 'Файл недоступен.', retryable: true } },
      ResolveLink: request => decodeURIComponent(String(request?.target ?? '')).endsWith('Документ.pdf') ? ok(items[1]) : ok(items[0]),
      OpenIndexed: request => {
        w.atlas.openIndexed.push({ ...(request ?? {}) })
        if (w.atlas.indexedFail) {
          return { ok: false, error: { code: 'FILE_CONFLICT', message: 'Файл изменился. Откройте заметку заново.', retryable: true } }
        }
        return ok({ node: items[0], line: Number(request?.line ?? 0), changed: false })
      },
      StartAttachmentScan: () => {
        w.atlas.scanStarted++
        w.atlas.scanPolls = 0
        w.atlas.scanCancelled = false
        return ok({ ...statusRunning, seq: 1 })
      },
      AttachmentScanStatus: () => {
        w.atlas.scanPolls++
        if (w.atlas.scanCancelled) {
          return ok({ ...statusRunning, state: 'cancelled', running: false, available: false, code: 'CANCELLED', seq: 3 })
        }
        if (w.atlas.slowScan) {
          return ok({ ...statusRunning, scannedNotes: 0, scannedFiles: w.atlas.scanPolls, seq: 2 + w.atlas.scanPolls })
        }
        return ok({ ...statusReady, partial: w.atlas.partialScan, scannedNotes: 1, seq: 2 })
      },
      AttachmentPage: request => {
        const kind = String(request?.kind)
        if (w.atlas.stalePage) {
          w.atlas.stalePage = false
          return ok({ jobId: 'scan-job', kind, items: [], nextCursor: '', partial: false, stale: true,
            folders: [], buffers: 0, scannedNotes: 0, scannedFiles: 0, skipped: [] })
        }
        const fileItem = { type: 'file', path: 'Вложения/использован.zip', kind: 'attachment', revision: 'sha256:' + 'b'.repeat(64),
          used: true, unused: false, ambiguous: false,
          usages: w.atlas.extraUsage ? [usage, unsavedUsage] : [usage] }
        const map = {
          files: w.atlas.emptyPages ? [] : [
            fileItem,
            ...(w.atlas.panelPdf ? [{ type: 'file', path: 'Документ.pdf', kind: 'attachment',
              revision: 'sha256:' + 'd'.repeat(64), used: true, unused: false, ambiguous: false, usages: [] }] : []),
          ],
          unused: w.atlas.emptyPages || w.atlas.partialScan ? [] : [
            { type: 'file', path: 'Вложения/лишний.bin', kind: 'attachment', revision: 'sha256:' + 'c'.repeat(64),
              used: false, unused: true, ambiguous: false, usages: [] },
          ],
          missing: w.atlas.emptyPages ? [] : [
            { type: 'missing', path: 'Вложения/пропал.pdf', expectedPath: 'Вложения/пропал.pdf',
              kind: 'missing', used: false, usages: [missingUsage] },
          ],
        }
        return ok({
          jobId: 'scan-job', kind, items: map[kind as keyof typeof map] ?? [], nextCursor: '',
          partial: w.atlas.partialScan, stale: false, folders: ['98 Вложения'], buffers: 0,
          scannedNotes: 1, scannedFiles: 1,
          skipped: w.atlas.partialScan ? [{ path: 'Секрет/закрыто.md', reason: 'access' }] : [],
        })
      },
      CancelAttachmentScan: () => {
        w.atlas.cancelCalls++
        w.atlas.scanCancelled = true
        return ok({})
      },
      PreparePDF: () => ok({ fileId: 'pdf', path: 'Документ.pdf', revision: w.atlas.pdfRevision }),
      RenderPDF: async request => {
        w.atlas.pdfCalls.push({ ...(request ?? {}) })
        if (request?.revision !== w.atlas.pdfRevision) {
          return { ok: false, error: { code: 'REVISION_CONFLICT', message: 'Файл PDF изменился. Повторите открытие.', retryable: true } }
        }
        if (w.atlas.holdNextRender) {
          w.atlas.holdNextRender = false
          await new Promise<void>(resolve => { w.atlas.releaseRender = resolve })
        }
        if (w.atlas.pdfDiagnostic) {
          return ok({ jobId: request?.jobId, revision: request?.revision, page: request?.page, pages: 2,
            diagnostic: { code: 'PDF_PASSWORD', message: 'PDF защищён паролем.', retryable: false } })
        }
        return ok({ jobId: request?.jobId, revision: request?.revision, page: request?.page, pages: 2,
          asset: { mime: 'image/png', base64: tinyPng, width: 10, height: 10, revision: request?.revision } })
      },
      CancelPDF: request => {
        w.atlas.pdfCancelled.push(String(request?.jobId ?? ''))
        return ok({})
      },
      ChooseAttachmentFiles: () => ok({ cancelled: true, items: [] }),
      PrepareAttachment: () => ok({}),
      ImportAttachment: request => {
        w.atlas.imported.push({ ...(request ?? {}) })
        const sourceName = String(request?.sourceName ?? 'clipboard')
        const isImage = /\.(?:png|jpe?g|gif|webp)$/i.test(sourceName)
        const path = '98 Вложения/' + sourceName
        return ok({ cancelled: false, attachment: {
          path, link: '98%20Вложения/' + encodeURIComponent(sourceName), revision: 'sha256:' + 'e'.repeat(64),
          kind: isImage ? 'image' : 'file', mime: isImage ? 'image/png' : '',
        } })
      },
      GetOperation: () => ok({ status: 'saved', receipt: {} }),
    } } }
  }, initial)
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Заметка' })).toBeVisible()
}

test('PDF opens from the tree, pages by keyboard, retries a diagnostic and returns focus on Esc', async ({ page }) => {
  await setup(page)
  const row = page.getByRole('button', { name: 'Документ.pdf', exact: true })
  await row.focus()
  await row.click()
  const dialog = page.getByRole('dialog', { name: 'Документ.pdf' })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByText('Страница 1 из 2')).toBeVisible()
  await expect(dialog.getByRole('img', { name: 'Документ.pdf — страница 1' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.pdfCalls.map(call => call.page))).toEqual([1])
  await page.keyboard.press('ArrowRight')
  await expect(dialog.getByText('Страница 2 из 2')).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.pdfCalls.map(call => call.page)))
    .toEqual([1, 2])
  await expect(dialog.getByRole('button', { name: 'Следующая страница' })).toBeDisabled()
  await page.keyboard.press('ArrowLeft')
  await expect(dialog.getByText('Страница 1 из 2')).toBeVisible()

  await page.evaluate(() => { (window as unknown as MockWindow).atlas.pdfDiagnostic = true })
  await page.keyboard.press('ArrowRight')
  await expect(dialog.getByRole('alert')).toContainText('PDF защищён паролем.')
  await expect(dialog.getByRole('button', { name: 'Повторить' })).toBeVisible()
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.pdfDiagnostic = false })
  await dialog.getByRole('button', { name: 'Повторить' }).click()
  await expect(dialog.getByRole('img', { name: 'Документ.pdf — страница 2' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect(row).toBeFocused()
})

test('attachments panel recovers from missed events and switches both result filters', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Вложения', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Вложения' })
  await expect(panel).toBeVisible()
  await expect(panel.getByRole('tab', { name: 'Файлы' })).toBeVisible()
  await expect(panel.getByText('Вложения/использован.zip')).toBeVisible({ timeout: 8000 })
  await expect(panel).toContainText('00 Главная.md · строка 2')
  await expect(panel).toContainText('сохранённая версия')
  await panel.getByRole('tab', { name: 'Не используются' }).click()
  await expect(panel.getByText('Вложения/лишний.bin')).toBeVisible()
  await panel.getByRole('tab', { name: 'Отсутствуют' }).click()
  await expect(panel.getByText('Вложения/пропал.pdf')).toBeVisible()
  await expect(panel.getByText('00 Главная.md · строка 2')).toBeVisible()
  await panel.getByRole('button', { name: /00 Главная\.md · строка 2/ }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.openIndexed.length)).toBeGreaterThan(0)
  const request = await page.evaluate(() => (window as unknown as MockWindow).atlas.openIndexed.at(-1))
  expect(request).toMatchObject({ fileId: 'note', revision: 'sha256:' + 'a'.repeat(64), line: 2 })
})

test('dropping mixed files confirms, imports sequentially, inserts one undoable batch and recovers results', async ({ page }) => {
  await setup(page)
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const content = document.querySelector('.cm-content') as HTMLElement | null
    if (!content) throw new Error('editor missing')
    const rect = content.getBoundingClientRect()
    const transfer = new DataTransfer()
    transfer.items.add(new File([new Uint8Array([137, 80, 78, 71])], 'План.png', { type: 'image/png' }))
    transfer.items.add(new File(['pdf-bytes'], 'Отчёт.pdf', { type: 'application/pdf' }))
    for (const type of ['dragover', 'drop']) {
      content.dispatchEvent(new DragEvent(type, {
        bubbles: true, cancelable: true, dataTransfer: transfer,
        clientX: rect.left + 24, clientY: rect.top + 24,
      }))
    }
  })
  const modal = page.getByRole('dialog', { name: 'Вложить файлы' })
  await expect(modal).toBeVisible()
  await expect(modal).toContainText('План.png')
  await expect(modal).toContainText('Отчёт.pdf')
  await expect(modal).toContainText('98 Вложения')
  await modal.getByRole('button', { name: 'Вложить', exact: true }).click()
  const imageLink = '![Изображение](98%20%D0%92%D0%BB%D0%BE%D0%B6%D0%B5%D0%BD%D0%B8%D1%8F/%D0%9F%D0%BB%D0%B0%D0%BD.png)'
  const pdfLink = '[Отчёт.pdf](98%20%D0%92%D0%BB%D0%BE%D0%B6%D0%B5%D0%BD%D0%B8%D1%8F/%D0%9E%D1%82%D1%87%D1%91%D1%82.pdf)'
  await expect(editor).toContainText(imageLink)
  await expect(editor).toContainText(pdfLink)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(2)
  const panel = page.getByRole('region', { name: 'Результаты вложений' })
  await expect(panel).toContainText('Вложено')
  await expect(panel).toContainText('98 Вложения/План.png')
  await editor.press('Control+z')
  await expect(editor).not.toContainText(imageLink)
  await expect(editor).not.toContainText(pdfLink)
  await editor.press('Control+y')
  await expect(editor).toContainText(imageLink)
  await expect(editor).toContainText(pdfLink)
})

test('PDF opens from a note link and the panel, retries after a revision change and cancels a pending render on close', async ({ page }) => {
  await setup(page, '# Заметка\n\n[Документ.pdf](Документ.pdf)\n')
  await page.locator('.document button.document-link', { hasText: 'Документ.pdf' }).click()
  const dialog = page.getByRole('dialog', { name: 'Документ.pdf' })
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('img', { name: 'Документ.pdf — страница 1' })).toBeVisible()

  await page.evaluate(() => {
    (window as unknown as MockWindow).atlas.pdfRevision = 'sha256:' + 'f'.repeat(64)
  })
  await page.keyboard.press('ArrowRight')
  await expect(dialog.getByRole('alert')).toContainText('Файл PDF изменился.')
  await dialog.getByRole('button', { name: 'Повторить' }).click()
  await expect(dialog.getByRole('img', { name: 'Документ.pdf — страница 2' })).toBeVisible()
  const revisions = await page.evaluate(() => (window as unknown as MockWindow).atlas.pdfCalls.map(call => call.revision))
  expect(revisions.at(-1)).toBe('sha256:' + 'f'.repeat(64))
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)

  await page.evaluate(() => { (window as unknown as MockWindow).atlas.panelPdf = true })
  await page.getByRole('button', { name: 'Вложения', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Вложения' })
  await expect(panel.getByRole('button', { name: 'Документ.pdf', exact: true })).toBeVisible({ timeout: 8000 })
  await panel.getByRole('button', { name: 'Документ.pdf', exact: true }).click()
  await expect(dialog).toBeVisible()
  await expect(dialog.getByRole('img', { name: 'Документ.pdf — страница 1' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)

  await page.evaluate(() => { (window as unknown as MockWindow).atlas.holdNextRender = true })
  await page.locator('.tree-row[data-node-id="pdf"]').click()
  await expect(dialog.getByText('Загрузка страницы PDF…')).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.pdfCalls.length)).toBe(5)
  await page.keyboard.press('Escape')
  await expect(dialog).toHaveCount(0)
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.pdfCancelled.length)).toBeGreaterThan(0)
  const cancelled = await page.evaluate(() => ({
    cancelled: (window as unknown as MockWindow).atlas.pdfCancelled,
    last: (window as unknown as MockWindow).atlas.pdfCalls.at(-1)?.jobId,
  }))
  expect(cancelled.cancelled).toContain(String(cancelled.last))
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.releaseRender?.() })
  await page.waitForTimeout(100)
  await expect(dialog).toHaveCount(0)
})

test('attachments panel reports stale pages, shows unsaved sources, handles stale navigation, partial scans and empty results', async ({ page }) => {
  await setup(page)
  await page.evaluate(() => {
    Object.assign((window as unknown as MockWindow).atlas, {
      extraUsage: true, stalePage: true, partialScan: true, indexedFail: true,
    })
  })
  await page.getByRole('button', { name: 'Вложения', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Вложения' })
  await expect(panel).toBeVisible()
  await expect(panel).toContainText('Снимок устарел. Запустите проверку снова.')
  await expect(panel.getByText('Вложения/использован.zip')).toHaveCount(0)
  await panel.getByRole('button', { name: 'Повторить' }).click()
  await expect(panel.getByText('Вложения/использован.zip')).toBeVisible({ timeout: 8000 })
  await expect(panel).toContainText('Секрет/закрыто.md — нет доступа')
  await expect(panel).toContainText('несохранённая версия · изменение 7')
  await expect(panel).toContainText('Проверка неполная: часть источников недоступна')
  await panel.getByRole('tab', { name: 'Не используются' }).click()
  await expect(panel).toContainText('Проверка неполная — вывод о неиспользуемых вложениях скрыт.')
  await expect(panel).not.toContainText('Неиспользуемых вложений нет.')
  await panel.getByRole('tab', { name: 'Файлы' }).click()
  await expect(panel.getByText('Вложения/использован.zip')).toBeVisible()
  await panel.getByRole('button', { name: /00 Главная\.md · строка 2/ }).click()
  await expect(page.getByRole('alert')).toContainText('Файл изменился. Откройте заметку заново.')

  await page.evaluate(() => { Object.assign((window as unknown as MockWindow).atlas, { slowScan: true, emptyPages: true, partialScan: false }) })
  await panel.getByRole('button', { name: 'Проверить снова' }).click()
  await expect(panel.getByText(/Проверка вложений…/)).toBeVisible()
  await panel.getByRole('button', { name: 'Отменить проверку' }).click()
  await expect(panel).toContainText('Проверка отменена. Запустите её снова.')
  await page.evaluate(() => { (window as unknown as MockWindow).atlas.slowScan = false })
  await panel.getByRole('button', { name: 'Проверить снова' }).click()
  await expect(panel.getByText('Вложений не найдено.')).toBeVisible({ timeout: 8000 })
  await panel.getByRole('tab', { name: 'Не используются' }).click()
  await expect(panel.getByText('Неиспользуемых вложений нет.')).toBeVisible()
  await panel.getByRole('tab', { name: 'Отсутствуют' }).click()
  await expect(panel.getByText('Отсутствующих вложений нет.')).toBeVisible()
})
