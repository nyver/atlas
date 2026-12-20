// @vitest-environment happy-dom
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { nextTick } from 'vue'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import WorkspaceTree from '../src/features/explorer/WorkspaceTree.vue'
import { useWorkspace } from '../src/features/workspace/store'
import { app, vault } from '../wailsjs/go/models'

const session = () => new app.SessionInfo({
  sessionId: 's1', vaultId: 'v1', name: 'База', rootId: 'root', initialFileId: '', fts5: true,
  layout: { tabs: [], activeId: '', sidebarWidth: 280, assistantWidth: 360, missing: [] },
})

const node = (id: string, path: string, kind = 'note') => new vault.Node({
  id, name: path.split('/').at(-1) ?? path, path, kind, readOnly: false,
})

function setup() {
  const pinia = createPinia()
  setActivePinia(pinia)
  const store = useWorkspace()
  store.active = session()
  store.folders.root = {
    items: [node('note', 'Заметка.md'), node('folder', 'Папка', 'directory')],
    next: '', skipped: 0, expanded: true, loading: false, loaded: true, error: '',
  }
  store.journal = [new vault.JournalEntry({
    id: 'e1', kind: 'copy', object: 'Заметка (копия).md', oldPath: 'Заметка.md', newPath: 'Заметка (копия).md', at: '',
  })]
  const wrapper = mount(WorkspaceTree, { global: { plugins: [pinia] }, attachTo: document.body })
  return { store, wrapper }
}

describe('Компонент дерева: операции и журнал', () => {
  beforeEach(() => {
    document.body.innerHTML = ''
    HTMLDialogElement.prototype.showModal = function showModal() { this.setAttribute('open', '') }
    HTMLDialogElement.prototype.close = function close() { this.removeAttribute('open') }
    vi.restoreAllMocks()
  })

  it('пункты меню «Копировать» и «Дублировать» вызывают действия store', async () => {
    const { store, wrapper } = setup()
    const duplicate = vi.spyOn(store, 'duplicateNode').mockResolvedValue(true)
    const row = wrapper.find('[data-node-id="note"]')
    await row.trigger('contextmenu', { clientX: 10, clientY: 10 })
    await nextTick()
    const copy = wrapper.findAll('.tree-menu button').find(button => button.text().includes('Копировать'))
    expect(copy).toBeTruthy()
    await copy!.trigger('click')
    expect(store.clipboard?.id).toBe('note')
    await row.trigger('contextmenu', { clientX: 10, clientY: 10 })
    await nextTick()
    const duplicateButton = wrapper.findAll('.tree-menu button').find(button => button.text().includes('Дублировать'))
    expect(duplicateButton).toBeTruthy()
    await duplicateButton!.trigger('click')
    await flushPromises()
    expect(duplicate).toHaveBeenCalledWith(expect.objectContaining({ id: 'note' }))
    wrapper.unmount()
  })

  it('горячие клавиши Ctrl+C, Ctrl+D и Ctrl+Z работают с фокусом в дереве', async () => {
    const { store, wrapper } = setup()
    const duplicate = vi.spyOn(store, 'duplicateNode').mockResolvedValue(true)
    const undo = vi.spyOn(store, 'undoLast').mockResolvedValue(true)
    const row = wrapper.find('[data-node-id="note"]')
    await row.trigger('focus')
    await row.trigger('keydown', { key: 'c', code: 'KeyC', ctrlKey: true })
    expect(store.clipboard?.id).toBe('note')
    await row.trigger('keydown', { key: 'd', code: 'KeyD', ctrlKey: true })
    await flushPromises()
    expect(duplicate).toHaveBeenCalledWith(expect.objectContaining({ id: 'note' }))
    await row.trigger('keydown', { key: 'z', code: 'KeyZ', ctrlKey: true })
    await flushPromises()
    expect(undo).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('Ctrl+V вставляет скопированный объект в выбранную папку', async () => {
    const { store, wrapper } = setup()
    const paste = vi.spyOn(store, 'pasteInto').mockResolvedValue(true)
    store.clipboard = node('note', 'Заметка.md') as vault.Node
    const folder = wrapper.find('[data-node-id="folder"]')
    await folder.trigger('focus')
    await folder.trigger('keydown', { key: 'v', code: 'KeyV', ctrlKey: true })
    await flushPromises()
    expect(paste).toHaveBeenCalledWith(expect.objectContaining({ id: 'folder' }))
    wrapper.unmount()
  })

  it('обычное удаление предлагает корзину, а Shift+Delete — безвозвратное удаление', async () => {
    const { store, wrapper } = setup()
    vi.spyOn(store, 'previewDelete').mockResolvedValue({
      nodeId: 'note', path: 'Заметка.md', kind: 'note', total: 1, counts: { note: 1 }, busy: [],
    } as unknown as vault.DeletePreview)
    const remove = vi.spyOn(store, 'deleteNode').mockResolvedValue(true)
    const row = wrapper.find('[data-node-id="note"]')
    await row.trigger('keydown', { key: 'Delete' })
    await flushPromises()
    await nextTick()
    expect(wrapper.find('#delete-title').exists()).toBe(true)
    let button = wrapper.findAll('dialog button').find(item => item.text() === 'Удалить в корзину')
    expect(button).toBeTruthy()
    await button!.trigger('click')
    await flushPromises()
    expect(remove).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'note' }), false)

    if (wrapper.find('dialog[open]').exists()) {
      await wrapper.find('dialog[open] .dialog-actions button').trigger('click')
    }
    await row.trigger('keydown', { key: 'Delete', shiftKey: true })
    await flushPromises()
    await nextTick()
    button = wrapper.findAll('dialog button').find(item => item.text() === 'Удалить безвозвратно')
    expect(button).toBeTruthy()
    await button!.trigger('click')
    await flushPromises()
    expect(remove).toHaveBeenLastCalledWith(expect.objectContaining({ id: 'note' }), true)
    wrapper.unmount()
  })

  it('предупреждает о ссылках, требует согласие с риском и повторно проверяет план удаления', async () => {
    const { store, wrapper } = setup()
    const preview = vi.spyOn(store, 'previewDelete').mockResolvedValue({
      nodeId: 'note', path: 'Заметка.md', kind: 'note', total: 1, counts: { note: 1 }, busy: [],
      planId: 'plan-1', linkCount: 1, partial: false,
      links: [{ sourcePath: 'Источник.md', line: 3, unsaved: true, target: 'Заметка.md', state: 'resolved' }],
    } as unknown as vault.DeletePreview)
    const remove = vi.spyOn(store, 'deleteNode').mockResolvedValue(true)
    const row = wrapper.find('[data-node-id="note"]')
    await row.trigger('keydown', { key: 'Delete' })
    await flushPromises()
    await nextTick()
    expect(wrapper.text()).toContain('Ссылок: 1')
    expect(wrapper.text()).toContain('Источник.md · строка 3')
    expect(wrapper.text()).toContain('несохранённая версия')
    const button = wrapper.findAll('dialog button').find(item => item.text() === 'Удалить в корзину')!
    expect(button.attributes('disabled')).toBeDefined()
    const risk = wrapper.find('.delete-risk-check input')
    await risk.setValue(true)
    expect(button.attributes('disabled')).toBeUndefined()
    await button.trigger('click')
    await flushPromises()
    expect(remove).toHaveBeenCalledWith(expect.objectContaining({ id: 'note' }), false,
      expect.objectContaining({ planId: 'plan-1', acceptRisk: true }))
    expect(preview).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('при отмене копии со ссылками показывает источники и требует согласие с риском', async () => {
    const { store, wrapper } = setup()
    store.undoPrompt = {
      entryId: 'e1', last: false, confirmChangedCopy: false,
      conflict: new vault.UndoConflict({ kind: 'delete_risk', path: 'Копия.md', message: 'На копию есть ссылки.' }),
      preview: {
        planId: 'plan-copy', linkCount: 1, partial: false,
        links: [{ sourcePath: 'Источник.md', line: 2, unsaved: false, target: 'Копия.md', state: 'resolved' }],
      } as unknown as vault.DeletePreview,
    }
    const accept = vi.spyOn(store, 'acceptUndoPrompt').mockResolvedValue(true)
    await nextTick()
    await nextTick()
    expect(wrapper.text()).toContain('Удаление копии со ссылками')
    expect(wrapper.text()).toContain('Источник.md · строка 2')
    const button = wrapper.findAll('dialog button').find(item => item.text() === 'Удалить копию')!
    expect(button.attributes('disabled')).toBeDefined()
    await wrapper.find('.delete-risk-check input').setValue(true)
    await button.trigger('click')
    await flushPromises()
    expect(accept).toHaveBeenCalled()
    wrapper.unmount()
  })

  it('кнопка «Отменить» в журнале вызывает отмену записи', async () => {
    const { store, wrapper } = setup()
    const undoEntry = vi.spyOn(store, 'undoEntry').mockResolvedValue(true)
    const button = wrapper.find('.tree-journal .journal-entry button')
    expect(button.text()).toBe('Отменить')
    expect(wrapper.find('.tree-journal').text()).toContain('Заметка (копия).md')
    await button.trigger('click')
    await flushPromises()
    expect(undoEntry).toHaveBeenCalledWith('e1')
    wrapper.unmount()
  })

  it('подтверждение восстановления под свободным именем показывает отказ без закрытия окна', async () => {
    const { store, wrapper } = setup()
    store.undoPrompt = {
      entryId: 'e1', last: false,
      conflict: new vault.UndoConflict({
        kind: 'name', path: 'Заметка.md', proposedName: 'Заметка (копия).md',
        proposedPath: 'Заметка (копия).md', message: 'Исходный путь занят.',
      }),
    }
    const accept = vi.spyOn(store, 'acceptUndoPrompt').mockImplementation(async () => {
      store.error = 'Объект изъят из корзины'
      return false
    })
    await nextTick()
    await nextTick()
    expect(wrapper.text()).toContain('Заметка (копия).md')
    const button = wrapper.findAll('dialog button').find(item => item.text() === 'Восстановить под свободным именем')
    expect(button).toBeTruthy()
    await button!.trigger('click')
    await flushPromises()
    expect(accept).toHaveBeenCalled()
    expect(wrapper.text()).toContain('Объект изъят из корзины')
    wrapper.unmount()
  })
})
