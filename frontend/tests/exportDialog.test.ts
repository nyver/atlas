// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { bindings, BridgeError } from '../src/bridge'
import ExportDialog from '../src/features/export/ExportDialog.vue'
import PrivacyEditor from '../src/features/export/PrivacyEditor.vue'
import { useWorkspace } from '../src/features/workspace/store'

vi.mock('../src/bridge', () => ({
  BridgeError: class BridgeError extends Error {
    constructor(readonly code: string, message: string, readonly retryable = false) {
      super(message)
    }
  },
  explanation: (reason: unknown) => reason instanceof Error ? reason.message : 'Ошибка',
  call: async (request: () => Promise<{ value?: unknown }>) => (await request()).value,
  bindings: new Proxy({} as Record<string, ReturnType<typeof vi.fn>>, {
    get: (target, name) => {
      if (typeof name !== 'string') return undefined
      target[name] ??= vi.fn().mockResolvedValue({ value: {} })
      return target[name]
    },
  }),
}))

const mocked = bindings as unknown as Record<string, ReturnType<typeof vi.fn>>
const ok = (value: unknown) => ({ value })

function privacyView(overrides: Record<string, unknown> = {}) {
  return { revision: 'r1', folders: [], needsReview: false, configured: false, ...overrides }
}

function emptySummary() {
  return { documents: [], assets: [], exclusions: [], warnings: [] }
}

function exportPlan(overrides: Record<string, unknown> = {}) {
  return {
    id: 'plan-1', kind: 'note', format: 'html', state: 'ready', canConfirm: true,
    createdAt: '2026-12-20T10:00:00Z', expiresAt: '2026-12-20T10:30:00Z',
    destination: { kind: 'file', path: 'C:\\out\\note.html', name: 'note.html', directory: 'C:\\out' },
    summary: emptySummary(), issues: [], expired: false,
    ...overrides,
  }
}

function completedTask(id: string, kind: string, overrides: Record<string, unknown> = {}) {
  return { id, kind, state: 'completed', phase: 'done', done: 1, total: 1, message: '', ...overrides }
}

function setupWorkspace(rootItems: unknown[] = []) {
  const pinia = createPinia()
  setActivePinia(pinia)
  const workspace = useWorkspace()
  workspace.folders.root = {
    items: rootItems as never[], next: '', skipped: 0, expanded: true, loading: false, loaded: true, error: '',
  }
  return { pinia, workspace }
}

async function mountDialog(options: {
  pinia: ReturnType<typeof createPinia>
  dirty?: boolean
  initialMode?: 'note' | 'site'
  folderId?: string
}) {
  const previous = document.createElement('button')
  previous.textContent = 'opener'
  document.body.appendChild(previous)
  previous.focus()
  const wrapper = mount(ExportDialog, {
    global: { plugins: [options.pinia] }, attachTo: document.body,
    props: {
      sessionId: 's1', initialMode: options.initialMode ?? 'note', rootId: 'root',
      folderId: options.folderId ?? 'root',
      note: { fileId: 'note', path: 'Заметка.md', name: 'Заметка.md', dirty: options.dirty ?? false },
    },
  })
  await flushPromises()
  await nextTick()
  return { wrapper, previous }
}

function findButton(wrapper: ReturnType<typeof mount>, text: string) {
  const button = wrapper.findAll('button').find(item => item.text().includes(text))
  if (!button) throw new Error('button not found: ' + text)
  return button
}

describe('ExportDialog', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.clearAllMocks()
    mocked.PrivacySettings.mockResolvedValue(ok(privacyView()))
  })

  it('готовит заметку, показывает состав, подтверждает запись и возвращает фокус', async () => {
    const { pinia } = setupWorkspace()
    const plan = exportPlan({
      summary: {
        documents: [{ path: 'Заметка.md', title: 'Заметка', revision: 'sha256:abc' }],
        assets: [{ key: 'raster:pic.png', kind: 'image', path: 'pic.png', width: 4, height: 3, usedBy: ['Заметка.md'] }],
        exclusions: [{ code: 'private', message: 'Цель находится в приватной папке.', path: 'Заметка.md', line: 4, target: 'Личное/тайна.png' }],
        warnings: [],
      },
    })
    mocked.ChooseNoteExportDestination.mockResolvedValue(ok({ cancelled: false, destinationId: 'dest-1', path: 'C:\\out\\note.html', name: 'note.html', directory: 'C:\\out' }))
    mocked.BeginNoteExport.mockResolvedValue(ok(completedTask('prep-1', 'prepare_note', { plan })))
    mocked.ConfirmExportPlan.mockResolvedValue(ok(completedTask('write-1', 'write', {
      plan, result: { status: 'completed', kind: 'file', path: 'C:\\out\\note.html', files: 1, bytes: 120 },
    })))
    const { wrapper, previous } = await mountDialog({ pinia })
    expect(wrapper.text()).toContain('Заметка.md')
    await findButton(wrapper, 'Автономный HTML').trigger('click')
    await flushPromises()
    expect(mocked.ChooseNoteExportDestination).toHaveBeenCalledWith({ sessionId: 's1', fileId: 'note', format: 'html' })
    expect(mocked.BeginNoteExport).toHaveBeenCalledWith(expect.objectContaining({
      sessionId: 's1', fileId: 'note', format: 'html', destinationId: 'dest-1', dirty: false,
    }))
    expect(wrapper.text()).toContain('Проверьте состав перед выдачей')
    expect(wrapper.text()).toContain('C:\\out\\note.html')
    expect(wrapper.text()).toContain('Приватная папка')
    expect(wrapper.text()).toContain('Личное/тайна.png')
    expect(wrapper.text()).toContain('4×3')
    await findButton(wrapper, 'Сохранить HTML').trigger('click')
    await flushPromises()
    await nextTick()
    expect(mocked.ConfirmExportPlan).toHaveBeenCalledWith({ sessionId: 's1', planId: 'plan-1' })
    expect(wrapper.text()).toContain('Файл сохранён')
    expect(wrapper.text()).toContain('C:\\out\\note.html')
    expect(document.activeElement).toBe(wrapper.find('.export-result').element)
    await findButton(wrapper, 'Закрыть').trigger('click')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
    expect(document.activeElement).toBe(previous)
  })

  it('предлагает выбор версии при несохранённых правках и сохраняет состояние при отказе сохранения', async () => {
    const { pinia } = setupWorkspace()
    mocked.ChooseNoteExportDestination.mockResolvedValue(ok({ cancelled: false, destinationId: 'dest-pdf', path: 'C:\\out\\note.pdf', name: 'note.pdf', directory: 'C:\\out' }))
    mocked.BeginNoteExport.mockResolvedValue(ok(completedTask('prep-pdf', 'prepare_note', { plan: exportPlan({ format: 'pdf' }) })))
    const { wrapper } = await mountDialog({ pinia, dirty: true })
    await findButton(wrapper, 'PDF').trigger('click')
    expect(wrapper.text()).toContain('Несохранённые правки')
    expect(mocked.ChooseNoteExportDestination).not.toHaveBeenCalled()
    expect(wrapper.emitted('save')).toBeUndefined()
    await findButton(wrapper, 'Сохранить и обновить').trigger('click')
    expect(wrapper.emitted('save')).toHaveLength(1)
    const exposed = wrapper.vm as unknown as { noteSaveFailed: (message: string) => void; noteSaved: () => void }
    exposed.noteSaveFailed('Не удалось сохранить заметку.')
    await flushPromises()
    expect(wrapper.text()).toContain('Не удалось сохранить заметку.')
    expect(wrapper.text()).toContain('Сохранить и обновить')
    expect(mocked.BeginNoteExport).not.toHaveBeenCalled()
    await findButton(wrapper, 'Сохранить и обновить').trigger('click')
    exposed.noteSaved()
    await flushPromises()
    expect(mocked.BeginNoteExport).toHaveBeenCalledWith(expect.objectContaining({ format: 'pdf', dirty: false, destinationId: 'dest-pdf' }))
    wrapper.unmount()
  })

  it('явно экспортирует сохранённую версию с предупреждением и отменяет выбор', async () => {
    const { pinia } = setupWorkspace()
    mocked.BeginNoteExport.mockResolvedValue(ok(completedTask('prep-print', 'prepare_note', {
      plan: exportPlan({
        format: 'print', destination: undefined,
        summary: {
          ...emptySummary(), documents: [{ path: 'Заметка.md', title: 'Заметка', revision: 'r', unsaved: true }],
          warnings: [{ code: 'unsaved', message: 'Подготовлена сохранённая версия файла.' }], unsaved: true,
        },
      }),
    })))
    mocked.ConfirmExportPlan.mockResolvedValue(ok(completedTask('print-1', 'print', {
      result: { status: 'completed', kind: 'print', printState: 'dialog_opened', message: 'Диалог печати открыт. Атлас не подтверждает физическую печать.' },
    })))
    const { wrapper } = await mountDialog({ pinia, dirty: true })
    await findButton(wrapper, 'Печать').trigger('click')
    expect(wrapper.text()).toContain('Экспортировать сохранённую версию')
    await findButton(wrapper, 'Отмена').trigger('click')
    expect(wrapper.text()).not.toContain('Несохранённые правки')
    await findButton(wrapper, 'Печать').trigger('click')
    await findButton(wrapper, 'Экспортировать сохранённую версию').trigger('click')
    await flushPromises()
    expect(mocked.BeginNoteExport).toHaveBeenCalledWith(expect.objectContaining({ format: 'print', destinationId: '', dirty: true }))
    expect(wrapper.text()).toContain('Подготовлена сохранённая версия файла.')
    await findButton(wrapper, 'Открыть диалог печати').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Диалог печати открыт')
    expect(wrapper.text()).not.toContain('Файл сохранён')
    wrapper.unmount()
  })

  it('требует нового просмотра после подтверждения пропусков и умеет повторить подготовку', async () => {
    const { pinia } = setupWorkspace()
    const pendingPlan = exportPlan({
      id: 'plan-1', state: 'needs_review', canConfirm: false,
      issues: [{ id: 'issue-1', code: 'render_failed', message: 'Не удалось подготовить схему.', path: 'Заметка.md', line: 5, target: 'Mermaid', retryable: true, status: 'pending' }],
    })
    const skippedPlan = exportPlan({
      id: 'plan-2', state: 'ready', canConfirm: true,
      issues: [{ id: 'issue-1', code: 'render_failed', message: 'Не удалось подготовить схему.', path: 'Заметка.md', line: 5, target: 'Mermaid', retryable: true, status: 'skipped' }],
    })
    mocked.ChooseNoteExportDestination.mockResolvedValue(ok({ cancelled: false, destinationId: 'dest-1', path: 'C:\\out\\note.html' }))
    mocked.BeginNoteExport.mockResolvedValue(ok(completedTask('prep-1', 'prepare_note', { plan: pendingPlan })))
    mocked.SkipExportIssues.mockResolvedValue(ok(skippedPlan))
    const { wrapper } = await mountDialog({ pinia })
    await findButton(wrapper, 'Автономный HTML').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Требует решения')
    expect(wrapper.findAll('button').some(button => button.text().includes('Сохранить HTML'))).toBe(false)
    const skipButton = findButton(wrapper, 'Подтвердить пропуск отмеченных')
    expect(skipButton.attributes('disabled')).toBeDefined()
    await wrapper.find('.issue-check input').setValue(true)
    await findButton(wrapper, 'Подтвердить пропуск отмеченных (1)').trigger('click')
    await flushPromises()
    expect(mocked.SkipExportIssues).toHaveBeenCalledWith({ sessionId: 's1', planId: 'plan-1', issueIds: ['issue-1'] })
    expect(wrapper.text()).toContain('Состав обновлён')
    expect(wrapper.text()).toContain('Пропуск подтверждён')
    expect(wrapper.findAll('button').some(button => button.text().includes('Сохранить HTML'))).toBe(true)
    wrapper.unmount()
  })

  it('показывает ошибку подтверждения, сохраняет состав и готовит его заново без нового диалога места', async () => {
    const { pinia } = setupWorkspace()
    mocked.ChooseNoteExportDestination.mockResolvedValue(ok({ cancelled: false, destinationId: 'dest-1', path: 'C:\\out\\note.html' }))
    mocked.BeginNoteExport.mockResolvedValueOnce(ok(completedTask('prep-1', 'prepare_note', { plan: exportPlan() })))
    mocked.BeginNoteExport.mockResolvedValueOnce(ok(completedTask('prep-2', 'prepare_note', { plan: exportPlan({ id: 'plan-2' }) })))
    mocked.ConfirmExportPlan.mockRejectedValueOnce(new BridgeError('EXPORT_PLAN_STALE', 'Состав изменился. Подготовьте новый просмотр.', true))
    const { wrapper } = await mountDialog({ pinia })
    await findButton(wrapper, 'Автономный HTML').trigger('click')
    await flushPromises()
    await findButton(wrapper, 'Сохранить HTML').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Состав изменился. Подготовьте новый просмотр.')
    await findButton(wrapper, 'Подготовить заново').trigger('click')
    await flushPromises()
    expect(mocked.ChooseNoteExportDestination).toHaveBeenCalledTimes(1)
    expect(mocked.BeginNoteExport).toHaveBeenCalledTimes(2)
    expect(wrapper.text()).toContain('Проверьте состав перед выдачей')
    wrapper.unmount()
  })

  it('закрывается с клавиатуры и возвращает фокус открывшему элементу', async () => {
    const { pinia } = setupWorkspace()
    const { wrapper, previous } = await mountDialog({ pinia })
    await wrapper.find('dialog').trigger('cancel')
    expect(wrapper.emitted('close')).toHaveLength(1)
    wrapper.unmount()
    expect(document.activeElement).toBe(previous)
  })

  it('отменяет длительную подготовку и возвращает форму с сохранённым выбором', async () => {
    const { pinia } = setupWorkspace()
    mocked.ChooseNoteExportDestination.mockResolvedValue(ok({ cancelled: false, destinationId: 'dest-1', path: 'C:\\out\\note.html' }))
    mocked.BeginNoteExport.mockResolvedValue(ok({ id: 'prep-long', kind: 'prepare_note', state: 'running', phase: 'build', done: 0, total: 2, message: 'Подготовка' }))
    mocked.ExportTaskStatus.mockResolvedValue(ok({ id: 'prep-long', kind: 'prepare_note', state: 'cancelled', phase: 'done', done: 0, total: 2, message: '' }))
    const { wrapper } = await mountDialog({ pinia })
    await findButton(wrapper, 'Автономный HTML').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('Подготовка экспорта')
    await findButton(wrapper, 'Отменить').trigger('click')
    await new Promise(resolve => setTimeout(resolve, 120))
    await flushPromises()
    expect(mocked.CancelExportTask).toHaveBeenCalledWith({ sessionId: 's1', taskId: 'prep-long' })
    expect(wrapper.text()).toContain('Подготовка отменена. Выбранные параметры сохранены.')
    expect(wrapper.text()).toContain('Автономный HTML')
    wrapper.unmount()
  })

  it('собирает сайт из папки с исключением заметки и показывает приватные папки', async () => {
    const { pinia, workspace } = setupWorkspace([
      { id: 'folder-1', name: 'Статьи', path: 'Статьи', kind: 'directory', readOnly: false },
    ])
    workspace.folders['folder-1'] = {
      items: [
        { id: 'note-1', name: 'Первая.md', path: 'Статьи/Первая.md', kind: 'note', readOnly: false },
      ] as never[],
      next: '', skipped: 0, expanded: true, loading: false, loaded: true, error: '',
    }
    mocked.PrivacySettings.mockResolvedValue(ok(privacyView({
      configured: true, folders: [{ path: 'Личное', identity: 'id', available: true }],
    })))
    mocked.ChooseSiteExportDestination.mockResolvedValue(ok({ cancelled: false, destinationId: 'dest-site', directory: 'C:\\out' }))
    mocked.BeginSiteExport.mockResolvedValue(ok(completedTask('site-prep', 'prepare_site', {
      plan: exportPlan({
        kind: 'site', format: 'site', id: 'site-plan',
        destination: { kind: 'folder', path: 'C:\\out\\Статьи', name: 'Статьи', directory: 'C:\\out' },
        summary: {
          ...emptySummary(), documents: [{ path: 'Статьи/Вторая.md', title: 'Вторая', revision: 'r2' }],
          exclusions: [{ code: 'private', message: 'Папка исключена настройками приватности.', path: 'Личное/Тайна.md', line: 0, target: 'Личное/Тайна.md' }],
        },
      }),
    })))
    const { wrapper } = await mountDialog({ pinia, initialMode: 'site', folderId: 'root' })
    expect(wrapper.text()).toContain('Личное')
    const folderRadio = wrapper.find('input[type="radio"][value="folder"]')
    const rootRadio = wrapper.find('input[type="radio"][value="root"]')
    expect((rootRadio.element as HTMLInputElement).checked).toBe(true)
    await folderRadio.setValue()
    await flushPromises()
    expect((folderRadio.element as HTMLInputElement).checked).toBe(true)
    await nextTick()
    const checkbox = wrapper.find('.selection-list input[type="checkbox"]')
    expect(checkbox.exists()).toBe(true)
    await checkbox.setValue(false)
    await findButton(wrapper, 'Подготовить сайт').trigger('click')
    await flushPromises()
    expect(mocked.ChooseSiteExportDestination).toHaveBeenCalledWith({ sessionId: 's1' })
    expect(mocked.BeginSiteExport).toHaveBeenCalledWith({
      sessionId: 's1', root: false, includeDirIds: ['folder-1'], excludeDirIds: [], includeNoteIds: [],
      excludeNoteIds: ['note-1'], destinationId: 'dest-site',
    })
    expect(wrapper.text()).toContain('Статьи/Вторая.md')
    expect(wrapper.text()).toContain('Личное/Тайна.md')
    expect(wrapper.text()).toContain('Приватные папки профиля')
    wrapper.unmount()
  })
})

describe('PrivacyEditor', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    vi.clearAllMocks()
    mocked.PrivacySettings.mockResolvedValue(ok(privacyView()))
  })

  it('добавляет и удаляет приватную папку, требует пересмотра и явного сброса', async () => {
    const { workspace } = setupWorkspace([
      { id: 'folder-1', name: 'Личное', path: 'Личное', kind: 'directory', readOnly: false },
    ])
    let current = privacyView()
    mocked.PrivacySettings.mockImplementation(async () => ok(current))
    mocked.AddPrivateFolder.mockImplementation(async () => {
      current = privacyView({ configured: true, revision: 'r2', folders: [{ path: 'Личное', identity: 'id', available: true }] })
      return ok(current)
    })
    mocked.RemovePrivateFolder.mockImplementation(async () => {
      current = privacyView({ configured: true, revision: 'r3', folders: [] })
      return ok(current)
    })
    mocked.ResetPrivacy.mockImplementation(async () => {
      current = privacyView({ configured: true, revision: 'r4', folders: [] })
      return ok(current)
    })
    const pinia2 = createPinia()
    setActivePinia(pinia2)
    const store = useWorkspace()
    store.folders = workspace.folders
    const { useExport } = await import('../src/features/export/store')
    const exportStore = useExport()
    exportStore.bind('s1')
    await flushPromises()
    const wrapper = mount(PrivacyEditor, { global: { plugins: [pinia2] }, attachTo: document.body, props: { selectedFolderId: 'folder-1' } })
    await flushPromises()
    expect(wrapper.text()).toContain('Приватные папки не настроены')
    await wrapper.find('select').setValue('folder-1')
    await wrapper.find('.privacy-add button').trigger('click')
    await flushPromises()
    expect(mocked.AddPrivateFolder).toHaveBeenCalledWith({ sessionId: 's1', folderId: 'folder-1', expectedRevision: 'r1' })
    expect(wrapper.text()).toContain('Личное')
    await wrapper.findAll('button').find(button => button.text().includes('Убрать из приватных'))!.trigger('click')
    await flushPromises()
    expect(mocked.RemovePrivateFolder).toHaveBeenCalledWith({ sessionId: 's1', path: 'Личное', expectedRevision: 'r2' })
    await wrapper.findAll('button').find(button => button.text().includes('Очистить список'))!.trigger('click')
    expect(mocked.ResetPrivacy).not.toHaveBeenCalled()
    await wrapper.findAll('button').find(button => button.text().includes('Подтвердить очистку'))!.trigger('click')
    await flushPromises()
    expect(mocked.ResetPrivacy).toHaveBeenCalledWith({ sessionId: 's1', confirm: true })
    wrapper.unmount()
  })
})
