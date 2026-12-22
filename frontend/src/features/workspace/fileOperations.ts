import { ref, type Ref } from 'vue'
import { bindings, BridgeError, call, explanation, type app, type vault } from '../../bridge'
import { app as models } from '../../../wailsjs/go/models'
import { keyOf, type Tab } from './documents'
import type { Folder } from './store'

export interface UndoPrompt {
  entryId: string
  last: boolean
  conflict: vault.UndoConflict
  preview?: vault.DeletePreview
  confirmChangedCopy?: boolean
}

export interface UndoOptions {
  acceptAlternative?: boolean
  confirmChangedCopy?: boolean
  planId?: string
  acceptRisk?: boolean
}

interface FileContext {
  tabs: Ref<Tab[]>
  notice: Ref<string>
  error: Ref<string>
  active: Ref<app.SessionInfo | undefined>
  selectedFolder: Ref<string>
  journal: Ref<vault.JournalEntry[]>
  folders: Record<string, Folder>
  sessionRef(): { sessionId: string }
  hasPendingCell(key: string): boolean
  loadFolder(id: string): Promise<void>
  loadJournal(): Promise<void>
  refreshTab(tab: Tab): Promise<void>
  refreshMissingUnder(path: string): Promise<void>
  reloadBookmarks(): void
  openNoteBuffers(): vault.OpenNoteBuffer[]
}

export function createFileOperations(context: FileContext) {
  const {
    tabs, notice, error, active, selectedFolder, journal, folders, sessionRef, hasPendingCell,
    loadFolder, loadJournal, refreshTab, refreshMissingUnder, reloadBookmarks, openNoteBuffers,
  } = context
  const clipboard = ref<vault.Node>()
  const undoPrompt = ref<UndoPrompt>()
  function operationBlockers(node: vault.Node): Tab[] {
    const prefix = node.path.toLowerCase()
    const seen = new Set<string>()
    return tabs.value.filter(tab => {
      const path = tab.path.toLowerCase()
      const blocked = (path === prefix || path.startsWith(prefix + '/')) &&
        (tab.dirty || tab.saving || tab.uncertain || hasPendingCell(keyOf(tab)))
      if (!blocked || seen.has(keyOf(tab))) return false
      seen.add(keyOf(tab))
      return true
    })
  }

  function blockerMessage(blockers: Tab[]): string {
    return 'Сохраните или отмените несохранённые правки: ' + blockers.map(tab => tab.path).join(', ')
  }

  async function previewDelete(node: vault.Node, permanent = false): Promise<vault.DeletePreview> {
    const blockers = operationBlockers(node)
    if (blockers.length) throw new BridgeError('NODE_BUSY', blockerMessage(blockers))
    return call(() => bindings.DeletePreview({
      ...sessionRef(), nodeId: node.id, permanent, buffers: openNoteBuffers(),
    } as unknown as models.NodeRequest))
  }

  function folderIdFor(path: string): string {
    if (path === '.') return active.value?.rootId ?? ''
    const key = path.toLowerCase()
    for (const folder of Object.values(folders)) {
      const found = folder.items.find(item => item.kind === 'directory' && item.path.toLowerCase() === key)
      if (found) return found.id
    }
    return ''
  }

  function parentPath(path: string): string {
    return path.includes('/') ? path.slice(0, path.lastIndexOf('/')) : '.'
  }

  async function reloadFolders(paths: string[]) {
    const ids = new Set<string>()
    const rootId = active.value?.rootId
    if (rootId) ids.add(rootId)
    for (const path of paths) {
      const id = folderIdFor(parentPath(path))
      if (id) ids.add(id)
    }
    await Promise.all([...ids].map(id => loadFolder(id)))
  }

  // adoptMovedNode keeps open tabs attached to their files: the moved root gets
  // a new session ID, rebased descendants keep theirs but change path.
  function adoptMovedNode(oldNode: vault.Node, fresh: vault.Node) {
    const prefix = oldNode.path.toLowerCase()
    const seen = new Set<string>()
    for (const tab of tabs.value) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
      const path = tab.path.toLowerCase()
      if (tab.fileId === oldNode.id) {
        tab.fileId = fresh.id
        tab.path = fresh.path
        tab.base = { ...tab.base, fileId: fresh.id, path: fresh.path }
      } else if (path.startsWith(prefix + '/')) {
        const next = fresh.path + tab.path.slice(oldNode.path.length)
        tab.path = next
        tab.base = { ...tab.base, path: next }
      }
    }
  }

  function adoptMovedByPath(fromPath: string, fresh: vault.Node) {
    if (!fromPath) return
    const prefix = fromPath.toLowerCase()
    const seen = new Set<string>()
    for (const tab of tabs.value) {
      if (seen.has(keyOf(tab))) continue
      seen.add(keyOf(tab))
      const key = tab.path.toLowerCase()
      if (key === prefix) {
        tab.fileId = fresh.id
        tab.path = fresh.path
        tab.base = { ...tab.base, fileId: fresh.id, path: fresh.path }
      } else if (key.startsWith(prefix + '/')) {
        const next = fresh.path + tab.path.slice(fromPath.length)
        tab.path = next
        tab.base = { ...tab.base, path: next }
      }
    }
  }

  function linkNotice(links: vault.LinkReport) {
    const updated = links.updated?.length ?? 0
    const skipped = links.skipped ?? []
    if (!updated && !skipped.length) return
    let message = `Ссылки обновлены: ${updated}.`
    if (skipped.length) {
      message += ` Пропущено: ${skipped.length} — ` +
        skipped.slice(0, 5).map(item => `${item.path} (${item.reason})`).join(', ')
      if (skipped.length > 5) message += '…'
    }
    notice.value = message
  }

  async function renameNode(node: vault.Node, newName: string): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.RenameNode({ ...ref, nodeId: node.id, name: newName, operationId: crypto.randomUUID() }))
      if (ref.sessionId !== active.value?.sessionId) return false
      adoptMovedNode(node, result.node)
      await reloadFolders([node.path, result.node.path])
      linkNotice(result.links)
      await loadJournal()
      reloadBookmarks()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function moveNode(node: vault.Node, targetDirId: string): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.MoveNode({ ...ref, nodeId: node.id, targetDirId, operationId: crypto.randomUUID() }))
      if (ref.sessionId !== active.value?.sessionId) return false
      adoptMovedNode(node, result.node)
      await reloadFolders([node.path, result.node.path])
      linkNotice(result.links)
      await loadJournal()
      reloadBookmarks()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function deleteNode(
    node: vault.Node, permanent = false, options: { planId?: string; acceptRisk?: boolean } = {},
  ): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      await call(() => bindings.DeleteNode({
        ...ref, nodeId: node.id, operationId: crypto.randomUUID(), permanent,
        ...(options.planId !== undefined ? { planId: options.planId } : {}),
        ...(options.acceptRisk !== undefined ? { acceptRisk: options.acceptRisk } : {}),
        buffers: openNoteBuffers(),
      } as unknown as models.DeleteNodeRequest))
      if (ref.sessionId !== active.value?.sessionId) return false
      const prefix = node.path.toLowerCase()
      for (const tab of tabs.value) {
        const path = tab.path.toLowerCase()
        if (path === prefix || path.startsWith(prefix + '/')) tab.missing = true
      }
      if (selectedFolder.value === node.id) {
        selectedFolder.value = folderIdFor(parentPath(node.path)) || active.value?.rootId || ''
      }
      await reloadFolders([node.path])
      await loadJournal()
      reloadBookmarks()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  function copyToClipboard(node: vault.Node) {
    clipboard.value = node
    notice.value = `Скопировано: ${node.path}`
  }

  async function previewMove(node: vault.Node, target: vault.Node | string, _signal?: AbortSignal): Promise<vault.MovePreview> {
    void _signal
    const targetDirId = typeof target === 'string' ? target : target.id
    return call(() => bindings.MovePreview({ ...sessionRef(), nodeId: node.id, targetDirId }))
  }

  async function copyNode(node: vault.Node, targetDirId: string): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.CopyNode({
        ...ref, nodeId: node.id, targetDirId, operationId: crypto.randomUUID(),
      }))
      if (ref.sessionId !== active.value?.sessionId) return false
      await reloadFolders([result.node.path])
      notice.value = `Копия создана: ${result.node.path}`
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function duplicateNode(node: vault.Node): Promise<boolean> {
    const blockers = operationBlockers(node)
    if (blockers.length) {
      error.value = blockerMessage(blockers)
      return false
    }
    const ref = sessionRef()
    try {
      const result = await call(() => bindings.DuplicateNode({ ...ref, nodeId: node.id, operationId: crypto.randomUUID() }))
      if (ref.sessionId !== active.value?.sessionId) return false
      await reloadFolders([node.path, result.node.path])
      notice.value = `Копия создана: ${result.node.path}`
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function pasteInto(target?: vault.Node): Promise<boolean> {
    const source = clipboard.value
    if (!source) {
      notice.value = 'Буфер копирования пуст.'
      return false
    }
    let targetDirId: string
    if (target) {
      targetDirId = target.kind === 'directory' ? target.id : (folderIdFor(parentPath(target.path)) || active.value?.rootId || '')
    } else {
      targetDirId = selectedFolder.value || active.value?.rootId || ''
    }
    if (!targetDirId) return false
    return copyNode(source, targetDirId)
  }

  async function applyUndoReport(report: vault.UndoReport) {
    reloadBookmarks()
    const previous = report.previousPath ?? ''
    const nextPath = report.path ?? ''
    if (report.kind === 'refactor') {
      const files = report.files ?? []
      const removed = (report as unknown as { removed?: string[] }).removed ?? []
      await reloadFolders([...files, ...removed])
      const removedKeys = removed.map(path => path.toLowerCase())
      for (const tab of tabs.value.slice()) {
        const path = tab.path.toLowerCase()
        if (removedKeys.some(item => path === item || path.startsWith(item + '/'))) {
          tab.missing = true
          continue
        }
        if (!tab.dirty && files.some(item => item.toLowerCase() === path)) await refreshTab(tab)
      }
      notice.value = removed.length
        ? 'Результат рефакторинга отменён, созданная заметка перемещена в корзину.'
        : 'Операция рефакторинга отменена.'
      return
    }
    if (report.kind === 'rename' || report.kind === 'move') {
      if (report.node) adoptMovedByPath(previous, report.node)
      await reloadFolders([previous, nextPath])
      const links = report.links
      if (links?.updated?.length || links?.skipped?.length) linkNotice(links)
      else notice.value = 'Операция отменена.'
      return
    }
    if (report.kind === 'delete') {
      if (nextPath) await refreshMissingUnder(nextPath)
      await reloadFolders([previous, nextPath])
      notice.value = previous && nextPath && previous !== nextPath
        ? `Объект восстановлен как ${nextPath}.`
        : 'Объект восстановлен из корзины.'
      return
    }
    if (report.kind === 'copy') {
      if (previous) {
        const prefix = previous.toLowerCase()
        for (const tab of tabs.value) {
          const key = tab.path.toLowerCase()
          if (key === prefix || key.startsWith(prefix + '/')) tab.missing = true
        }
        await reloadFolders([previous])
      }
      notice.value = 'Копия удалена в корзину.'
      return
    }
    await reloadFolders([previous, nextPath].filter(Boolean))
    notice.value = 'Операция отменена.'
  }

  async function requestUndo(entryId: string | undefined, options: UndoOptions, last: boolean): Promise<boolean> {
    const ref = sessionRef()
    try {
      const request = { ...ref, ...options, buffers: openNoteBuffers() } as unknown as models.UndoOperationRequest
      const report = await call(() => last
        ? bindings.UndoLastOperation(request)
        : bindings.UndoOperation({ ...request, entryId } as models.UndoOperationRequest))
      if (ref.sessionId !== active.value?.sessionId) return false
      if (report.conflict) {
        undoPrompt.value = {
          entryId: report.entryId || entryId || '', last, conflict: report.conflict,
          preview: report.deletePreview, confirmChangedCopy: options.confirmChangedCopy === true,
        }
        if (report.kind === 'refactor') {
          const files = report.files ?? []
          const removed = (report as unknown as { removed?: string[] }).removed ?? []
          await reloadFolders([...files, ...removed])
          const removedKeys = removed.map(path => path.toLowerCase())
          for (const tab of tabs.value.slice()) {
            const path = tab.path.toLowerCase()
            if (removedKeys.some(item => path === item || path.startsWith(item + '/'))) {
              tab.missing = true
              continue
            }
            if (!tab.dirty && files.some(item => item.toLowerCase() === path)) await refreshTab(tab)
          }
          await loadJournal()
        }
        return false
      }
      undoPrompt.value = undefined
      await applyUndoReport(report)
      await loadJournal()
      return true
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
      return false
    }
  }

  async function undoLast(options: UndoOptions = {}): Promise<boolean> {
    if (!journal.value.length) {
      notice.value = 'Отменять нечего.'
      return false
    }
    return requestUndo(undefined, options, true)
  }

  async function undoEntry(entryId: string, options: UndoOptions = {}): Promise<boolean> {
    return requestUndo(entryId, options, false)
  }

  async function acceptUndoPrompt(): Promise<boolean> {
    const prompt = undoPrompt.value
    if (!prompt) return false
    const options: UndoOptions = prompt.conflict.kind === 'name'
      ? { acceptAlternative: true }
      : prompt.conflict.kind === 'delete_risk'
        ? { acceptRisk: true, planId: prompt.preview?.planId, confirmChangedCopy: prompt.confirmChangedCopy === true }
        : { confirmChangedCopy: true }
    return requestUndo(prompt.last ? undefined : prompt.entryId, options, prompt.last)
  }

  function cancelUndoPrompt() {
    undoPrompt.value = undefined
  }

  return {
    clipboard, undoPrompt, reloadFolders, operationBlockers, previewDelete, renameNode, moveNode, deleteNode,
    copyToClipboard, previewMove, copyNode, duplicateNode, pasteInto, undoLast, undoEntry, acceptUndoPrompt, cancelUndoPrompt,
  }
}
