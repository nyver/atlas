import { expect, test, type Page } from '@playwright/test'

type AttachmentMock = {
  folder: string
  template: string
  autoSave: { enabled: boolean; delaySeconds: number }
  text: string
  revision: string
  sessionSeq: number
  saves: { text: string; auto: boolean; fileId: string }[]
  imported: { name: string; operationId: string; pickedId?: string; sourceName?: string; base64?: string; confirmed?: boolean; expectedNoteRevision?: string }[]
  operationCalls: string[]
  chooseCalls: number
  chooseItems: { name: string; size: number }[]
  pickedNames: Record<string, string>
  collideNames: string[]
  failNames: string[]
  holdNames: string[]
  heldReleases: (() => void)[]
  lostReplies: Record<string, { status: 'saved' | 'uncertain' | 'failed'; confirmed?: boolean }>
  lostUsed: string[]
  lostByOperation: Record<string, string>
}

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  atlas: AttachmentMock & { releaseImports: () => void }
}

async function setup(
  page: Page,
  initialText = '# Заметка\n\nТекст заметки\n',
  autoSave = { enabled: false, delaySeconds: 5 },
  initialFolder = '98 Вложения',
) {
  await page.addInitScript(({ initialText, autoSave, initialFolder }) => {
    const w = window as unknown as MockWindow
    const ok = (value: unknown) => ({ ok: true, value })
    const fail = (code: string, message: string) => ({ ok: false, error: { code, message, retryable: false } })
    const sessionFor = (seq: number) => ({
      sessionId: 'session-' + seq, rootId: 'root', name: 'База ' + seq, vaultId: 'vault', initialFileId: 'note', fts5: false,
      layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
    })
    let revision = 'r1'
    const items = [
      { id: 'note', name: '00 Главная.md', path: '00 Главная.md', kind: 'note', readOnly: false },
      { id: 'other', name: 'Другая.md', path: 'Другая.md', kind: 'note', readOnly: false },
      { id: 'readonly', name: 'readonly.md', path: 'readonly.md', kind: 'note', readOnly: true },
      { id: 'schema', name: 'Схема.mmd', path: 'Схема.mmd', kind: 'source', readOnly: false },
    ]
    const state: AttachmentMock = {
      folder: initialFolder, template: '{date}-{id}', autoSave, text: initialText, revision, sessionSeq: 1,
      saves: [], imported: [], operationCalls: [], chooseCalls: 0, chooseItems: [], pickedNames: {},
      collideNames: [], failNames: [], holdNames: [], heldReleases: [], lostReplies: {}, lostUsed: [], lostByOperation: {},
    }
    w.atlas = {
      ...state,
      releaseImports() { for (const release of w.atlas.heldReleases.splice(0)) release() },
    }
    const nodeFor = (fileId: string) => items.find(item => item.id === fileId)
    const attachmentFor = (name: string) => {
      if (!nodeFor('attachments')) {
        items.push({ id: 'attachments', name: w.atlas.folder, path: w.atlas.folder, kind: 'directory', readOnly: false })
      }
      let finalName = name
      if (w.atlas.collideNames.includes(name)) {
        const dot = name.lastIndexOf('.')
        finalName = dot > 0 ? name.slice(0, dot) + '-2' + name.slice(dot) : name + '-2'
      }
      const isImage = /\.(?:png|jpe?g|gif|webp)$/iu.test(finalName)
      return {
        path: w.atlas.folder + '/' + finalName,
        link: w.atlas.folder.split('/').map(encodeURIComponent).join('/') + '/' + encodeURIComponent(finalName),
        revision: 'sha256:' + 'e'.repeat(64),
        kind: isImage ? 'image' : 'file',
        mime: isImage ? 'image/png' : '',
        width: isImage ? 2 : undefined,
        height: isImage ? 2 : undefined,
      }
    }
    const read = (request?: Record<string, unknown>) => {
      const node = nodeFor(String(request?.fileId ?? ''))
      if (!node) return fail('FILE_MISSING', 'Файл недоступен.')
      const text = node.id === 'note' ? w.atlas.text
        : node.id === 'other' ? '# Другая\n\nТекст другой заметки\n'
          : node.id === 'readonly' ? '# Только чтение\n\nНельзя менять\n'
            : 'flowchart LR\nA-->B\n'
      const rev = node.id === 'note' ? revision : 'r-' + node.id
      return ok({ fileId: node.id, path: node.path, text, revision: rev, bom: false, eol: 'LF',
        readOnly: node.readOnly, finalNewline: true })
    }
    ;(w as unknown as { go: MockWindow['go'] }).go = {
      app: {
        App: {
          ChooseVault: () => {
            const current = w.atlas.sessionSeq
            w.atlas.text = current > 1 ? '# Новая база\n\nЧистая заметка\n' : initialText
            w.atlas.sessionSeq = current + 1
            revision = 'r1'
            return ok({ cancelled: false, session: sessionFor(current) })
          },
          RecentProfiles: () => ok([]),
          CloseVault: () => ok({}),
          SaveLayout: () => ok({}),
          DiscardBuffer: () => ok({}),
          PutDraft: () => ok({}),
          OperationsJournal: () => ok([]),
          ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
          ListDir: () => ok({ items, nextCursor: '', skipped: 0 }),
          ReadFile: read,
          RefreshFile: read,
          SaveFile: request => {
            w.atlas.saves.push({ text: String(request?.text ?? ''), auto: Boolean(request?.auto), fileId: String(request?.fileId ?? '') })
            if (request?.fileId === 'note') w.atlas.text = String(request?.text ?? '')
            revision += '-saved'
            return ok({ fileId: request?.fileId, revision, editSeq: request?.editSeq, indexState: 'pendingRescan' })
          },
          AutoSaveSettings: () => ok({ ...w.atlas.autoSave }),
          SetAutoSaveSettings: () => ok({ ...w.atlas.autoSave }),
          AttachmentSettings: () => ok({
            settings: { folder: w.atlas.folder, template: w.atlas.template,
              folders: [...new Set(['98 Вложения', w.atlas.folder])] },
            example: w.atlas.folder + '/Заметка-2026-12-20-0123456789ab.png',
            defaults: { folder: '98 Вложения', template: '{date}-{id}', folders: ['98 Вложения'] },
          }),
          PreviewAttachmentSettings: request => ok({ example: `${request?.folder}/${request?.template}.png` }),
          ChooseAttachmentFiles: () => {
            w.atlas.chooseCalls++
            const chosen = w.atlas.chooseItems.map((item, index) => {
              const id = 'pick-' + (index + 1)
              w.atlas.pickedNames[id] = item.name
              return { id, name: item.name, size: item.size }
            })
            return ok({ cancelled: chosen.length === 0, items: chosen })
          },
          PrepareAttachment: () => ok({}),
          ImportAttachment: async request => {
            const pickedId = typeof request?.pickedId === 'string' ? request.pickedId : ''
            const name = pickedId ? (w.atlas.pickedNames[pickedId] ?? '') : String(request?.sourceName ?? 'clipboard')
            w.atlas.imported.push({
              name,
              operationId: String(request?.operationId ?? ''),
              pickedId: pickedId || undefined,
              sourceName: typeof request?.sourceName === 'string' ? request.sourceName : undefined,
              base64: typeof request?.base64 === 'string' ? request.base64 : undefined,
              confirmed: Boolean(request?.confirmed),
              expectedNoteRevision: typeof request?.expectedNoteRevision === 'string' ? request.expectedNoteRevision : undefined,
            })
            if (w.atlas.holdNames.includes(name)) {
              await new Promise<void>(resolve => { w.atlas.heldReleases.push(resolve) })
            }
            if (w.atlas.failNames.includes(name)) {
              return fail('UNSUPPORTED', 'Файл «' + name + '» повреждён.')
            }
            const lost = w.atlas.lostReplies[name]
            if (lost && !w.atlas.lostUsed.includes(name)) {
              w.atlas.lostUsed.push(name)
              w.atlas.lostByOperation[String(request?.operationId ?? '')] = name
              return { ok: false, error: { code: 'BRIDGE_UNAVAILABLE', message: 'Связь с приложением прервалась.', retryable: true } }
            }
            return ok({ cancelled: false, attachment: attachmentFor(name) })
          },
          GetOperation: request => {
            const operationId = String(request?.operationId ?? '')
            w.atlas.operationCalls.push(operationId)
            const name = w.atlas.lostByOperation[operationId]
            const lost = name ? w.atlas.lostReplies[name] : undefined
            if (!name || !lost) return ok({ status: 'unknown', receipt: {} })
            if (lost.status === 'saved') {
              return ok({ status: 'saved', receipt: lost.confirmed ? { attachment: attachmentFor(name) } : {} })
            }
            return ok({ status: lost.status, receipt: {} })
          },
          JobStatus: () => ok({
            jobId: 'job', state: 'ready', available: true, partial: false, running: false,
            scanned: 1, indexed: 1, failed: 0, skipped: 0, generation: 1, seq: 1, code: '',
          }),
        },
      },
    }
  }, { initialText, autoSave, initialFolder })
  await page.goto('/')
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Заметка' })).toBeVisible()
}

function encodeSegment(segment: string) {
  return encodeURIComponent(segment)
    .replace(/[!'()*]/g, character => '%' + character.charCodeAt(0).toString(16).toUpperCase())
    .replace(/%2B/g, '+').replace(/%26/g, '&').replace(/%3D/g, '=').replace(/%24/g, '$')
    .replace(/%40/g, '@').replace(/%3A/g, ':')
}

function linkFor(folder: string, name: string, image = false) {
  const target = [...folder.split('/'), name].map(encodeSegment).join('/')
  return image ? `![Изображение](${target})` : `[${name.replace(/[\\[\]]/g, '\\$&')}](${target})`
}

async function openEdit(page: Page) {
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const editor = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(editor).toBeVisible()
  return editor
}

async function dispatchDrop(page: Page, selector: string, files: { name: string; type: string; bytes: number[] | string }[], x = 2, y = 2) {
  return page.evaluate(({ selector, files, x, y }) => {
    const target = document.querySelector(selector)
    if (!target) throw new Error('drop target missing: ' + selector)
    const rect = target.getBoundingClientRect()
    const transfer = new DataTransfer()
    for (const file of files) {
      const payload = typeof file.bytes === 'string'
        ? file.bytes
        : new Uint8Array(file.bytes)
      transfer.items.add(new File([payload], file.name, { type: file.type }))
    }
    const results: boolean[] = []
    for (const type of ['dragover', 'drop']) {
      const event = new DragEvent(type, {
        bubbles: true, cancelable: true, dataTransfer: transfer,
        clientX: rect.left + x, clientY: rect.top + y,
      })
      results.push(target.dispatchEvent(event))
    }
    return results
  }, { selector, files, x, y })
}

test('paste inserts a clipboard snapshot without textual representation and restores focus', async ({ page }) => {
  await setup(page)
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  const dispatched = await page.evaluate(() => {
    const content = document.querySelector('.cm-content') as HTMLElement | null
    if (!content) throw new Error('editor missing')
    const transfer = new DataTransfer()
    transfer.setData('text/plain', 'лишний текст')
    transfer.items.add(new File([new Uint8Array([137, 80, 78, 71])], 'clipboard.png', { type: 'image/png' }))
    const event = new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData: transfer })
    return content.dispatchEvent(event)
  })
  expect(dispatched).toBe(false)
  const modal = page.getByRole('dialog', { name: 'Вложить файлы' })
  await expect(modal).toBeVisible()
  await expect(modal).toContainText('clipboard.png')
  await expect(modal).toContainText('98 Вложения')
  await modal.getByRole('button', { name: 'Вложить', exact: true }).click()
  const link = linkFor('98 Вложения', 'clipboard.png', true)
  await expect(editor).toContainText(link)
  await expect(page.locator('.tree-row[data-node-id="attachments"]')).toContainText('98 Вложения')
  await expect(editor).not.toContainText('лишний текст')
  expect(await page.evaluate(() => document.activeElement?.classList.contains('cm-content'))).toBe(true)
  const imported = await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)
  expect(imported).toHaveLength(1)
  expect(imported[0]).toMatchObject({ name: 'clipboard.png', confirmed: true })
  expect(imported[0].base64).toBeTruthy()

  await editor.press('End')
  await page.keyboard.insertText(' Обычный текст')
  await expect(editor).toContainText('Обычный текст')
  await expect(modal).toHaveCount(0)
  await page.evaluate(() => {
    const content = document.querySelector('.cm-content') as HTMLElement | null
    const transfer = new DataTransfer()
    transfer.setData('text/plain', 'Без файлов')
    content?.dispatchEvent(new ClipboardEvent('paste', { bubbles: true, cancelable: true, clipboardData: transfer }))
  })
  await page.waitForTimeout(100)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(1)
})

test('external drop lands at the drop position, protects outside drops, read-only notes and schema sources', async ({ page }) => {
  await setup(page, '# Заметка\n\nПервая строка\n\nТекст для сброса')
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+Home')

  const outside = await page.evaluate(() => {
    const target = document.querySelector('.tree-row[data-node-id="note"]') as HTMLElement | null
    if (!target) throw new Error('tree row missing')
    const transfer = new DataTransfer()
    transfer.items.add(new File(['x'], 'Вне.pdf', { type: 'application/pdf' }))
    return ['dragover', 'drop'].map(type => target.dispatchEvent(new DragEvent(type, {
      bubbles: true, cancelable: true, dataTransfer: transfer, clientX: 4, clientY: 4,
    })))
  })
  await expect(page.getByRole('dialog', { name: 'Вложить файлы' })).toHaveCount(0)
  expect(outside).toEqual([false, false])
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(0)

  const lines = page.locator('.cm-line')
  const lastLine = lines.last()
  const box = await lastLine.boundingBox()
  if (!box) throw new Error('editor line missing')
  await dispatchDrop(page, '.cm-content', [
    { name: 'План (1) #a.png', type: 'image/png', bytes: [137, 80, 78, 71] },
    { name: 'Отчёт [1].pdf', type: 'application/pdf', bytes: 'pdf' },
  ], 2, Math.max(2, box.y - (await page.locator('.cm-content').boundingBox())!.y + 4))
  const modal = page.getByRole('dialog', { name: 'Вложить файлы' })
  await expect(modal).toBeVisible()
  await expect(modal).toContainText('План (1) #a.png')
  await expect(modal).toContainText('Отчёт [1].pdf')
  await modal.getByRole('button', { name: 'Вложить', exact: true }).click()
  const imageLink = linkFor('98 Вложения', 'План (1) #a.png', true)
  const pdfLink = linkFor('98 Вложения', 'Отчёт [1].pdf')
  await expect(editor).toContainText(imageLink)
  await expect(editor).toContainText(pdfLink)
  const text = await page.locator('.cm-content').innerText()
  expect(text.indexOf('# Заметка')).toBeLessThan(text.indexOf(imageLink))
  expect(text.indexOf(imageLink)).toBeLessThan(text.indexOf(pdfLink))
  expect(text.indexOf(pdfLink)).toBeLessThan(text.indexOf('Текст для сброса'))
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported.map(item => item.name)))
    .toEqual(['План (1) #a.png', 'Отчёт [1].pdf'])

  await page.locator('.tree-row[data-node-id="readonly"]').click()
  await expect(page.locator('.document')).toContainText('Только чтение')
  const readOnlyDropped = await dispatchDrop(page, '.document', [
    { name: 'Нельзя.pdf', type: 'application/pdf', bytes: 'pdf' },
  ])
  await expect(page.getByRole('dialog', { name: 'Вложить файлы' })).toHaveCount(0)
  expect(readOnlyDropped).toEqual([false, false])

  await page.locator('.tree-row[data-node-id="schema"]').click()
  await page.getByRole('button', { name: 'Правка', exact: true }).click()
  const schema = page.getByRole('textbox', { name: 'Исходник заметки' })
  await expect(schema).toContainText('flowchart LR')
  await dispatchDrop(page, '.cm-content', [{ name: 'Нельзя.pdf', type: 'application/pdf', bytes: 'pdf' }])
  await expect(page.getByRole('dialog', { name: 'Вложить файлы' })).toHaveCount(0)
  await expect(schema).toContainText('flowchart LR')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(2)
})

test('picked mixed files replace the selection with escaped links, undo in one step, redo without copying and save', async ({ page }) => {
  await setup(page, '# Заметка\n\nЗАМЕНИТЬ', { enabled: false, delaySeconds: 5 }, 'Материалы/Фото')
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.keyboard.press('Shift+Home')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.collideNames = ['Отчёт [1].pdf']
    atlas.chooseItems = [
      { name: 'Снимок (1) #a.png', size: 4 },
      { name: 'Отчёт [1].pdf', size: 9 },
      { name: 'Архив #2.zip', size: 5 },
      { name: 'Док.docx', size: 5 },
      { name: 'Таблица;1.csv', size: 4 },
    ]
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  const modal = page.getByRole('dialog', { name: 'Вложить файлы' })
  await expect(modal).toBeVisible()
  await expect(modal).toContainText('Материалы/Фото')
  for (const name of ['Снимок (1) #a.png', 'Отчёт [1].pdf', 'Архив #2.zip', 'Док.docx', 'Таблица;1.csv']) {
    await expect(modal).toContainText(name)
  }
  await modal.getByRole('button', { name: 'Вложить', exact: true }).click()
  const expected = [
    linkFor('Материалы/Фото', 'Снимок (1) #a.png', true),
    linkFor('Материалы/Фото', 'Отчёт [1]-2.pdf'),
    linkFor('Материалы/Фото', 'Архив #2.zip'),
    linkFor('Материалы/Фото', 'Док.docx'),
    linkFor('Материалы/Фото', 'Таблица;1.csv'),
  ]
  for (const link of expected) await expect(editor).toContainText(link)
  await expect(editor).not.toContainText('ЗАМЕНИТЬ')
  const text = await page.locator('.cm-content').innerText()
  let last = -1
  for (const link of expected) {
    const index = text.indexOf(link)
    expect(index).toBeGreaterThan(last)
    last = index
  }
  const imported = await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)
  expect(imported.map(item => item.name)).toEqual(['Снимок (1) #a.png', 'Отчёт [1].pdf', 'Архив #2.zip', 'Док.docx', 'Таблица;1.csv'])
  expect(imported.every(item => item.pickedId && item.confirmed && item.expectedNoteRevision === 'r1')).toBe(true)
  expect(imported.every(item => !item.base64)).toBe(true)

  await editor.press('Control+z')
  for (const link of expected) await expect(editor).not.toContainText(link)
  await expect(editor).toContainText('ЗАМЕНИТЬ')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(5)
  await editor.press('Control+y')
  for (const link of expected) await expect(editor).toContainText(link)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(5)

  await page.getByRole('button', { name: 'Сохранить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length)).toBe(1)
  const save = await page.evaluate(() => (window as unknown as MockWindow).atlas.saves[0])
  expect(save.auto).toBe(false)
  expect(save.text).toContain(expected[0])
  expect(save.text).toContain(expected[4])
  expect(save.text).not.toContain('ЗАМЕНИТЬ')
})

test('attachment insertion participates in auto-save', async ({ page }) => {
  await setup(page, '# Заметка\n\nТекст\n', { enabled: true, delaySeconds: 2 })
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Авто.pdf', size: 3 }]
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  const link = linkFor('98 Вложения', 'Авто.pdf')
  await expect(editor).toContainText(link)
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.saves.length), { timeout: 6000 }).toBe(1)
  const save = await page.evaluate(() => (window as unknown as MockWindow).atlas.saves[0])
  expect(save.auto).toBe(true)
  expect(save.text).toContain(link)
})

test('stopping a batch keeps created files available and inserts recovered links once', async ({ page }) => {
  await setup(page, '# Заметка\n\nТекст\n')
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Первый.pdf', size: 3 }, { name: 'Второй.pdf', size: 3 }, { name: 'Третий.pdf', size: 3 }]
    atlas.holdNames = ['Второй.pdf']
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Результаты вложений' })
  await expect(panel).toBeVisible()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.imported.length)).toBe(2)
  await panel.getByRole('button', { name: 'Остановить импорт' }).click()
  await page.evaluate(() => (window as unknown as MockWindow).atlas.releaseImports())
  await expect(panel).toContainText('Остановлено')
  await expect(panel).toContainText('Созданные файлы сохранены')
  const firstLink = linkFor('98 Вложения', 'Первый.pdf')
  const secondLink = linkFor('98 Вложения', 'Второй.pdf')
  await expect(editor).not.toContainText(firstLink)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(2)
  await panel.getByRole('button', { name: 'Получить ссылки' }).click()
  await expect(panel).toContainText(firstLink)
  await expect(panel).toContainText(secondLink)
  await panel.getByRole('button', { name: 'Вставить ссылки' }).click()
  await expect(editor).toContainText(firstLink)
  await expect(editor).toContainText(secondLink)
  await expect(editor).not.toContainText(linkFor('98 Вложения', 'Третий.pdf'))
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(2)
})

test('lost replies reconcile confirmed results without recopying and block uncertain ones', async ({ page }) => {
  await setup(page, '# Заметка\n\nТекст\n')
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Потерянный.pdf', size: 3 }]
    atlas.lostReplies['Потерянный.pdf'] = { status: 'saved', confirmed: true }
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  const savedLink = linkFor('98 Вложения', 'Потерянный.pdf')
  await expect(editor).toContainText(savedLink)
  const first = await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    return { imported: atlas.imported, operations: atlas.operationCalls }
  })
  expect(first.imported).toHaveLength(1)
  expect(first.operations).toEqual([first.imported[0].operationId])

  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Неизвестный.pdf', size: 3 }]
    atlas.lostReplies['Неизвестный.pdf'] = { status: 'uncertain' }
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Результаты вложений' })
  await expect(panel).toContainText('Не подтверждено')
  await expect(panel).toContainText('Проверьте файл перед повтором')
  await expect(editor).not.toContainText(linkFor('98 Вложения', 'Неизвестный.pdf'))
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported.filter(item => item.name === 'Неизвестный.pdf')))
    .toHaveLength(1)
})

test('a failed item does not block successful links, while pending table edits block import', async ({ page }) => {
  await setup(page, '# Заметка\n\nТекст\n')
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Хороший.pdf', size: 3 }, { name: 'Плохой.pdf', size: 3 }]
    atlas.failNames = ['Плохой.pdf']
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  const panel = page.getByRole('region', { name: 'Результаты вложений' })
  await expect(editor).toContainText(linkFor('98 Вложения', 'Хороший.pdf'))
  await expect(editor).not.toContainText(linkFor('98 Вложения', 'Плохой.pdf'))
  await expect(panel).toContainText('Ошибка')
  await expect(panel).toContainText('Файл «Плохой.pdf» повреждён.')
  await expect(page.locator('.global-message[role="alert"]')).toContainText('Файл «Плохой.pdf» повреждён.')
})

test('a pending table cell blocks starting an attachment import', async ({ page }) => {
  await setup(page, '# Заметка\n\n| A | B |\n| --- | --- |\n| x | y |\n')
  await page.getByRole('button', { name: 'Живой предпросмотр', exact: true }).click()
  await page.getByRole('button', { name: 'x', exact: true }).click()
  const cell = page.getByRole('textbox', { name: 'Правка ячейки 2, 1' })
  await cell.fill('Новое значение')
  // A programmatic click keeps focus in the cell, so the pending edit is not
  // committed by blur before the toolbar action runs.
  await page.evaluate(() => {
    ;(document.querySelector('button.attachment-files-button') as HTMLButtonElement | null)?.click()
  })
  await expect(page.getByRole('status').filter({ hasText: 'Подтвердите или отмените правку ячейки перед вложением.' })).toBeVisible()
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.chooseCalls)).toBe(0)
  await expect(page.getByRole('dialog', { name: 'Вложить файлы' })).toHaveCount(0)
  await dispatchDrop(page, '.cm-content', [{ name: 'Лишний.pdf', type: 'application/pdf', bytes: 'pdf' }])
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(0)
})

test('changed buffers and active tabs during import preserve input and recalculate recovered links', async ({ page }) => {
  await setup(page, '# Заметка\n\nНачало', { enabled: false, delaySeconds: 5 })
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Поздний.pdf', size: 3 }]
    atlas.holdNames = ['Поздний.pdf']
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.imported.length)).toBe(1)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.keyboard.insertText('!')
  await page.evaluate(() => (window as unknown as MockWindow).atlas.releaseImports())
  const panel = page.getByRole('region', { name: 'Результаты вложений' })
  await expect(panel).toContainText('Заметка или буфер изменились во время импорта')
  const lateLink = linkFor('98 Вложения', 'Поздний.pdf')
  await expect(editor).toContainText('!')
  await expect(editor).not.toContainText(lateLink)
  await panel.getByRole('button', { name: 'Вставить ссылки' }).click()
  await expect(editor).toContainText('!')
  await expect(editor).toContainText(lateLink)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(1)

  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Вкладка.pdf', size: 3 }]
    atlas.holdNames = ['Вкладка.pdf']
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.imported.length)).toBe(2)
  await page.locator('.tree-row[data-node-id="other"]').click()
  await expect(page.getByRole('heading', { name: 'Другая' })).toBeVisible()
  await page.evaluate(() => (window as unknown as MockWindow).atlas.releaseImports())
  await expect(panel).toContainText('Активная вкладка изменилась')
  const tabLink = linkFor('98 Вложения', 'Вкладка.pdf')
  await expect(page.locator('.document')).not.toContainText(tabLink)
  await panel.getByRole('button', { name: 'Вставить ссылки' }).click()
  await expect(page.locator('.cm-content')).toContainText(tabLink)
  await page.locator('.tree-row[data-node-id="note"]').click()
  await expect(page.locator('.cm-content')).not.toContainText(tabLink)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(2)
})

test('switching vaults while an import is pending discards old results and inserts nothing into the new vault', async ({ page }) => {
  await setup(page, '# Заметка\n\nТекст\n')
  const editor = await openEdit(page)
  await editor.click()
  await page.keyboard.press('Control+End')
  await page.evaluate(() => {
    const atlas = (window as unknown as MockWindow).atlas
    atlas.chooseItems = [{ name: 'Старая.pdf', size: 3 }]
    atlas.holdNames = ['Старая.pdf']
  })
  await page.getByRole('button', { name: 'Вложить файлы', exact: true }).click()
  await page.getByRole('dialog', { name: 'Вложить файлы' }).getByRole('button', { name: 'Вложить', exact: true }).click()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlas.imported.length)).toBe(1)
  await page.getByRole('button', { name: 'Открыть папку', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Новая база' })).toBeVisible()
  await page.evaluate(() => (window as unknown as MockWindow).atlas.releaseImports())
  await page.waitForTimeout(150)
  await expect(page.getByRole('region', { name: 'Результаты вложений' })).toHaveCount(0)
  await expect(page.locator('.document')).not.toContainText('Старая.pdf')
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlas.imported)).toHaveLength(1)
})
