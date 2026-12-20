import { expect, test, type Page } from '@playwright/test'

type PendingCall = { pending: boolean; sessionId?: string; seq?: number }

type MockWindow = Window & {
  go: { app: { App: Record<string, (request?: Record<string, unknown>) => unknown> } }
  runtime: Record<string, unknown>
  atlasHotkey: {
    currentSession: string
    pendingCall: PendingCall
    acknowledges: Array<{ sessionId: string; seq: number }>
    publish: (sessionId: string, seq: number) => void
    publishRaw: (value: unknown) => void
  }
}

async function setup(page: Page) {
  await page.addInitScript(() => {
    const browser = window as unknown as MockWindow
    const listeners = new Map<string, Set<(value: unknown) => void>>()
    browser.runtime = {
      EventsOnMultiple(name: string, callback: (value: unknown) => void) {
        const set = listeners.get(name) ?? new Set()
        set.add(callback)
        listeners.set(name, set)
        return () => set.delete(callback)
      },
    }
    const ok = (value: unknown) => ({ ok: true, value })
    const state = {
      settings: { dailyMask: 'Daily/YYYY/MM/YYYY-MM-DD.md', dailyTemplate: '', captureDestination: 'inbox', hotkey: 'Ctrl+Alt+Shift+N' },
      counter: 0,
      currentSession: '',
    }
    browser.atlasHotkey = {
      currentSession: '',
      pendingCall: { pending: false },
      acknowledges: [],
      publish(sessionId, seq) {
        listeners.get('capture.hotkey')?.forEach(listener => listener({ sessionId, seq }))
      },
      publishRaw(value) {
        listeners.get('capture.hotkey')?.forEach(listener => listener(value))
      },
    }
    const view = () => ({
      settings: { ...state.settings },
      hotkey: { configured: state.settings.hotkey, registered: !!state.settings.hotkey },
    })
    const session = () => {
      state.counter++
      const id = 'session' + state.counter
      state.currentSession = id
      browser.atlasHotkey.currentSession = id
      return {
        sessionId: id, rootId: 'root', name: 'Учебная база', vaultId: 'vault', initialFileId: 'note', fts5: false,
        layout: { tabs: [], missing: [], activeId: '', sidebarWidth: 280, assistantWidth: 360 },
      }
    }
    const sourceText = '# Главная\n'
    browser.go = { app: { App: {
      RecentProfiles: () => ok([]),
      ChooseVault: () => ok({ session: session(), cancelled: false }),
      CloseVault: () => ok({}),
      SaveLayout: () => ok({}),
      OperationsJournal: () => ok([]),
      ListDrafts: () => ok({ drafts: [], uncertain: [], unreadable: 0 }),
      AutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      SetAutoSaveSettings: () => ok({ enabled: false, delaySeconds: 5 }),
      NotesSettings: () => ok(view()),
      SetNotesSettings: request => {
        state.settings = {
          dailyMask: String(request?.dailyMask ?? state.settings.dailyMask),
          dailyTemplate: String(request?.dailyTemplate ?? ''),
          captureDestination: String(request?.captureDestination ?? 'inbox'),
          hotkey: String(request?.hotkey ?? ''),
        }
        return ok(view())
      },
      ListTemplates: () => ok([
        { id: 'builtin:adr', name: 'ADR.md', title: 'ADR', source: 'builtin', revision: 'builtin-r' },
      ]),
      ListDir: () => ok({
        items: [{ id: 'note', name: '00 Главная.md', path: '00 Главная.md', kind: 'note', readOnly: false }],
        nextCursor: '', skipped: 0,
      }),
      ReadFile: () => ok({
        fileId: 'note', path: '00 Главная.md', text: sourceText, revision: 'r1',
        bom: false, eol: 'LF', readOnly: false, finalNewline: true,
      }),
      RefreshFile: () => ok({
        fileId: 'note', path: '00 Главная.md', text: sourceText, revision: 'r1',
        bom: false, eol: 'LF', readOnly: false, finalNewline: true,
      }),
      PutDraft: () => ok({}),
      DiscardBuffer: () => ok({}),
      CaptureCall: () => ok({ ...browser.atlasHotkey.pendingCall }),
      AcknowledgeCapture: request => {
        const sessionId = String(request?.sessionId ?? '')
        const seq = Number(request?.seq ?? 0)
        browser.atlasHotkey.acknowledges.push({ sessionId, seq })
        const pending = browser.atlasHotkey.pendingCall
        if (pending.pending && pending.sessionId === sessionId && pending.seq === seq) {
          browser.atlasHotkey.pendingCall = { pending: false }
        }
        return ok({ cancelled: false })
      },
      PrepareCapture: request => ok({
        destination: String(request?.destination ?? 'inbox'),
        path: 'Inbox/test.md',
        exists: false,
      }),
      CaptureText: () => ok({
        node: { id: 'created', name: 'test.md', path: 'Inbox/test.md', kind: 'note', readOnly: false },
        revision: 'r-new', created: true,
      }),
    } } }
  })
  await page.goto('/')
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Главная' })).toBeVisible()
}

async function currentSession(page: Page): Promise<string> {
  return page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.currentSession)
}

test('T52 событие и снимок горячего вызова, повтор, модальный диалог, отключение и смена сессии', async ({ page }) => {
  await setup(page)
  const session1 = await currentSession(page)
  const dialog = page.locator('dialog.capture-dialog')
  const textarea = dialog.getByLabel('Текст захвата')
  await expect(dialog).toHaveCount(0)

  // A missed event is recovered from the pending snapshot on focus.
  await page.evaluate(id => {
    const mock = (window as unknown as MockWindow).atlasHotkey
    mock.pendingCall = { pending: true, sessionId: id, seq: 1 }
    window.dispatchEvent(new Event('focus'))
  }, session1)
  await expect(dialog).toBeVisible()
  await expect(textarea).toBeFocused()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.acknowledges))
    .toContainEqual({ sessionId: session1, seq: 1 })
  await textarea.press('Escape')
  await expect(dialog).toBeHidden()

  // Repeated hotkey events keep the same form and text; invalid payloads do nothing.
  await page.evaluate(id => (window as unknown as MockWindow).atlasHotkey.publish(id, 2), session1)
  await expect(dialog).toBeVisible()
  await expect(textarea).toBeFocused()
  await textarea.fill('сохраняемый текст')
  await page.evaluate(id => (window as unknown as MockWindow).atlasHotkey.publish(id, 3), session1)
  await expect(dialog).toHaveCount(1)
  await expect(textarea).toHaveValue('сохраняемый текст')
  await expect(textarea).toBeFocused()
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.acknowledges))
    .toEqual(expect.arrayContaining([{ sessionId: session1, seq: 2 }, { sessionId: session1, seq: 3 }]))
  await textarea.press('Escape')
  await expect(dialog).toBeHidden()

  await page.evaluate(() => {
    const mock = (window as unknown as MockWindow).atlasHotkey
    mock.publishRaw({ sessionId: 42, seq: 'bad' })
    mock.publishRaw({ sessionId: mock.currentSession, seq: -1 })
    mock.publishRaw({ sessionId: mock.currentSession + '-other', seq: 99 })
    mock.publish(mock.currentSession, 3)
  })
  await expect(dialog).toHaveCount(0)

  // A call arriving while a modal dialog is open waits until that dialog closes.
  await page.getByRole('button', { name: 'Заметки', exact: true }).click()
  const settings = page.locator('dialog.notes-settings-dialog')
  await expect(settings).toBeVisible()
  await page.evaluate(id => (window as unknown as MockWindow).atlasHotkey.publish(id, 4), session1)
  await expect(dialog).toHaveCount(0)
  await settings.getByRole('button', { name: 'Закрыть' }).click()
  await expect(dialog).toBeVisible()
  await expect(textarea).toBeFocused()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.acknowledges))
    .toContainEqual({ sessionId: session1, seq: 4 })
  await textarea.press('Escape')
  await expect(dialog).toBeHidden()

  // Session change ignores late events for the previous session.
  await page.getByRole('button', { name: 'Закрыть базу' }).click()
  await expect(page.getByRole('heading', { name: 'Локальная база знаний' })).toBeVisible()
  await page.evaluate(id => (window as unknown as MockWindow).atlasHotkey.publish(id, 8), session1)
  await expect(dialog).toHaveCount(0)
  await page.getByRole('button', { name: 'Выбрать папку' }).click()
  await expect(page.getByRole('heading', { name: 'Главная' })).toBeVisible()
  const session2 = await currentSession(page)
  expect(session2).not.toBe(session1)
  await page.evaluate(id => (window as unknown as MockWindow).atlasHotkey.publish(id, 9), session1)
  await expect(dialog).toHaveCount(0)
  await page.evaluate(id => (window as unknown as MockWindow).atlasHotkey.publish(id, 1), session2)
  await expect(dialog).toBeVisible()
  await expect(textarea).toBeFocused()
  await expect.poll(() => page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.acknowledges))
    .toContainEqual({ sessionId: session2, seq: 1 })
  await textarea.press('Escape')
  await expect(dialog).toBeHidden()

  // Disabling the hotkey ignores deferred and late calls.
  await page.getByRole('button', { name: 'Заметки', exact: true }).click()
  const settings2 = page.locator('dialog.notes-settings-dialog')
  await settings2.getByLabel('Глобальное сочетание').fill('')
  await settings2.getByRole('button', { name: 'Сохранить настройки' }).click()
  await expect(settings2.getByRole('status').filter({ hasText: 'Настройки заметок сохранены.' })).toBeVisible()
  await settings2.getByRole('button', { name: 'Закрыть' }).click()
  const acknowledgementsBefore = await page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.acknowledges.length)
  await page.evaluate(id => {
    const mock = (window as unknown as MockWindow).atlasHotkey
    mock.pendingCall = { pending: true, sessionId: id, seq: 2 }
    window.dispatchEvent(new Event('focus'))
    mock.publish(id, 3)
  }, session2)
  await page.waitForTimeout(150)
  await expect(dialog).toHaveCount(0)
  expect(await page.evaluate(() => (window as unknown as MockWindow).atlasHotkey.acknowledges.length)).toBe(acknowledgementsBefore)
})
