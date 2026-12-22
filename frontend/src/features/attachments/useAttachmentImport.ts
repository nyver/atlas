import { nextTick, ref, type Ref } from 'vue'
import { storeToRefs } from 'pinia'
import { BridgeError, explanation } from '../../bridge'
import { useGit } from '../git/store'
import { isMarkdown } from '../preview/formats'
import { useWorkspace, type Tab } from '../workspace/store'
import type { useWorkspaceDialog } from '../workspace/dialog'
import type AreaPane from '../editor/AreaPane.vue'
import {
  attachmentOperation, attachmentSourceName, chooseAttachmentFiles, importAttachment, markdownAttachmentLink,
  readFileBase64, type AttachmentView,
} from './api'

type AttachmentPlacement = number | { from: number; to: number }
type AttachmentItemStatus = 'pending' | 'importing' | 'done' | 'failed' | 'uncertain' | 'stopped'

interface AttachmentBatchItem {
  id: string
  operationId: string
  name: string
  size: number
  source: 'file' | 'picked'
  file?: File
  pickedId?: string
  sourceName?: string
  status: AttachmentItemStatus
  error?: string
  attachment?: AttachmentView
}

interface AttachmentBatch {
  id: string
  sessionId: string
  tabKey: string
  fileId: string
  notePath: string
  baseRevision: string
  editSeq: number
  placement: AttachmentPlacement
  items: AttachmentBatchItem[]
  running: boolean
  stopped: boolean
  needsRecovery: boolean
  recoveryReason: string
  linksRecovered: string[]
  recoveryNotePath: string
  inserted: boolean
}

interface AttachmentImportContext {
  sessionId: string
  tabKey: string
  fileId: string
  notePath: string
  baseRevision: string
  editSeq: number
  placement: AttachmentPlacement
}

interface AttachmentSeed {
  name: string
  size: number
  file?: File
  pickedId?: string
  sourceName?: string
}

type Pane = InstanceType<typeof AreaPane>

interface ImportContext {
  editor: Readonly<Ref<Pane | undefined>>
  paneForTab(tab: Tab): Pane | undefined
  activeInArea(tab: Tab): boolean
  commitCurrentTable(): boolean
  ask: ReturnType<typeof useWorkspaceDialog>['ask']
}

export function useAttachmentImport({ editor, paneForTab, activeInArea, commitCurrentTable, ask }: ImportContext) {
  const store = useWorkspace()
  const { active, tabs, current, error, notice } = storeToRefs(store)
  const { settings: gitSettings } = storeToRefs(useGit())
  const attachmentBatch = ref<AttachmentBatch>()

  function captureAttachmentContext(tab: Tab, placement: AttachmentPlacement): AttachmentImportContext {
    return {
      sessionId: active.value?.sessionId ?? '',
      tabKey: tab.key,
      fileId: tab.fileId,
      notePath: tab.path,
      baseRevision: tab.base.revision,
      editSeq: tab.editSeq,
      placement,
    }
  }

  function attachmentSelectionPlacement(tab: Tab): { from: number; to: number } {
    const selection = store.state(tab)?.selection.main
    return { from: selection?.from ?? 0, to: selection?.to ?? 0 }
  }

  function attachmentStatusLabel(status: AttachmentItemStatus) {
    switch (status) {
      case 'pending': return 'Ожидает'
      case 'importing': return 'Копирование…'
      case 'done': return 'Вложено'
      case 'failed': return 'Ошибка'
      case 'uncertain': return 'Не подтверждено'
      case 'stopped': return 'Остановлено'
    }
  }

  function attachmentSourcePayload(item: AttachmentBatchItem): Promise<{ base64?: string; sourceName?: string; pickedId?: string }> {
    if (item.source === 'picked' && item.pickedId) return Promise.resolve({ pickedId: item.pickedId })
    if (!item.file) return Promise.reject(new BridgeError('INVALID_OPERATION', 'Исходный файл больше недоступен.', false))
    if (item.file.size > 25 * 1024 * 1024) {
      return Promise.reject(new BridgeError('LIMIT', 'Файл больше 25 МиБ.', false))
    }
    return readFileBase64(item.file).then(base64 => ({ base64, sourceName: item.sourceName ?? '' }))
  }

  async function importAttachmentItem(batch: AttachmentBatch, item: AttachmentBatchItem): Promise<AttachmentView | undefined> {
    const payload = await attachmentSourcePayload(item)
    if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return undefined
    try {
      return await importAttachment({
        sessionId: batch.sessionId, fromId: batch.fileId, operationId: item.operationId,
        expectedNoteRevision: batch.baseRevision, confirmed: true, ...payload,
      })
    } catch (reason) {
      if (!(reason instanceof BridgeError) || reason.code !== 'BRIDGE_UNAVAILABLE') throw reason
    }
    // The reply was lost. Ask the backend for the confirmed operation result
    // before doing anything else; never blindly repeat the copy.
    try {
      const operation = await attachmentOperation(batch.sessionId, item.operationId)
      if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return undefined
      if (operation.status === 'saved') {
        if (operation.attachment) return operation.attachment
        item.status = 'uncertain'
        item.error = 'Результат импорта не подтверждён. Проверьте файл перед повтором.'
        batch.stopped = true
        batch.needsRecovery = true
        return undefined
      }
      if (operation.status === 'failed') {
        throw new BridgeError('ATTACHMENT_FAILED', 'Импорт файла не подтверждён. Повторите попытку.', true)
      }
      item.status = 'uncertain'
      item.error = operation.status === 'uncertain'
        ? 'Результат импорта не подтверждён. Проверьте файл перед повтором.'
        : 'Результат импорта неизвестен. Проверьте файл перед повтором.'
      batch.stopped = true
      batch.needsRecovery = true
      return undefined
    } catch (statusReason) {
      if (statusReason instanceof BridgeError && statusReason.code === 'ATTACHMENT_FAILED') throw statusReason
      if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return undefined
      // If even the status request is unavailable, the outcome is uncertain:
      // stop the batch and require checking the file instead of writing again.
      item.status = 'uncertain'
      item.error = statusReason instanceof BridgeError && statusReason.code === 'ATTACHMENT_FAILED'
        ? statusReason.message
        : 'Связь прервалась. Результат импорта неизвестен — проверьте файл перед повтором.'
      batch.stopped = true
      batch.needsRecovery = true
      return undefined
    }
  }

  async function beginAttachmentBatch(context: AttachmentImportContext, seeds: AttachmentSeed[], placement: AttachmentPlacement) {
    if (!seeds.length) return
    if (!active.value || active.value.sessionId !== context.sessionId) return
    if (attachmentBatch.value?.running) {
      notice.value = 'Дождитесь завершения импорта вложений или остановите его.'
      return
    }
    const folder = store.attachmentSettings?.settings.folder ?? '98 Вложения'
    const template = store.attachmentSettings?.settings.template ?? '{date}-{id}'
    const summary = `Файлы будут скопированы в папку «${folder}» (шаблон «${template}»):\n` +
      seeds.map((seed, index) => `${index + 1}. ${seed.name}`).join('\n')
    const choice = await ask({
      title: 'Вложить файлы', message: summary, primary: 'Вложить',
    })
    if (choice !== 'primary') return
    if (!active.value || active.value.sessionId !== context.sessionId) return
    const batch: AttachmentBatch = {
      id: crypto.randomUUID(), ...context, placement,
      items: seeds.map(seed => ({
        id: crypto.randomUUID(), operationId: crypto.randomUUID(), name: seed.name, size: seed.size,
        source: seed.pickedId ? 'picked' : 'file', file: seed.file, pickedId: seed.pickedId, sourceName: seed.sourceName,
        status: 'pending',
      })),
      running: true, stopped: false, needsRecovery: false, recoveryReason: '', linksRecovered: [], recoveryNotePath: '', inserted: false,
    }
    attachmentBatch.value = batch
    // Ref wraps the batch in a reactive proxy; continue with that same instance
    // so identity checks inside the runner and render state updates agree.
    if (attachmentBatch.value) void runAttachmentBatch(attachmentBatch.value)
  }

  async function startPickedImport() {
    if (gitSettings.value?.readOnly) return
    const tab = current.value
    if (!tab || tab.base.readOnly || tab.missing || !isMarkdown(tab.path)) return
    if (tab.pendingCell) {
      notice.value = 'Подтвердите или отмените правку ячейки перед вложением.'
      return
    }
    const context = captureAttachmentContext(tab, attachmentSelectionPlacement(tab))
    const ref = store.sessionRef()
    try {
      const picked = await chooseAttachmentFiles(ref.sessionId)
      if (ref.sessionId !== active.value?.sessionId || picked.cancelled || !picked.items.length) return
      await beginAttachmentBatch(context, picked.items.map(item => ({
        name: item.name, size: item.size, pickedId: item.id,
      })), context.placement)
    } catch (reason) {
      if (ref.sessionId === active.value?.sessionId) error.value = explanation(reason)
    }
  }

  async function startDroppedImport(tabKey: string | undefined, files: File[], placement: AttachmentPlacement) {
    if (gitSettings.value?.readOnly) return
    const tab = tabKey ? tabs.value.find(candidate => candidate.key === tabKey) : current.value
    if (!tab || tab.base.readOnly || tab.missing || !isMarkdown(tab.path) || !files.length) return
    if (tab.pendingCell) {
      notice.value = 'Подтвердите или отмените правку ячейки перед вложением.'
      return
    }
    const context = captureAttachmentContext(tab, placement)
    await beginAttachmentBatch(context, files.map(file => {
      const sourceName = attachmentSourceName(file)
      return { name: file.name || sourceName || 'clipboard', size: file.size, file, sourceName }
    }), placement)
  }

  function pasteAttachments(tabKey: string, files: File[], range: { from: number; to: number }) {
    void startDroppedImport(tabKey, files, { from: range.from, to: range.to })
  }

  function dropAttachments(tabKey: string, files: File[], position: number) {
    void startDroppedImport(tabKey, files, position)
  }

  function attachmentResultItems(batch: AttachmentBatch) {
    return batch.items.filter(item => item.status === 'done' && item.attachment)
  }

  function recoveryReferencePath(batch: AttachmentBatch) {
    const tab = tabs.value.find(candidate => candidate.key === batch.tabKey) ?? current.value
    return tab && isMarkdown(tab.path) ? tab.path : batch.notePath
  }

  function collectAttachmentRecoveryLinks(batch: AttachmentBatch) {
    const fromPath = recoveryReferencePath(batch)
    batch.recoveryNotePath = fromPath
    batch.linksRecovered = attachmentResultItems(batch).map(item => markdownAttachmentLink(item.attachment!, fromPath))
    return batch.linksRecovered
  }

  function getRecoveredAttachmentLinks() {
    const batch = attachmentBatch.value
    if (!batch) return
    collectAttachmentRecoveryLinks(batch)
    notice.value = `Ссылки рассчитаны относительно «${batch.recoveryNotePath}».`
  }

  async function insertRecoveredAttachmentLinks() {
    const batch = attachmentBatch.value
    if (!batch || batch.running) return
    const tab = current.value
    if (!tab || tab.base.readOnly || gitSettings.value?.readOnly || tab.missing || !isMarkdown(tab.path)) {
      notice.value = 'Откройте доступную для правки Markdown-заметку.'
      return
    }
    if (!commitCurrentTable()) return
    const links = attachmentResultItems(batch).map(item => markdownAttachmentLink(item.attachment!, tab.path))
    if (!links.length) return
    if (tab.mode === 'read') tab.mode = 'edit'
    await nextTick()
    if (attachmentBatch.value !== batch || current.value?.key !== tab.key) return
    if (!editor.value?.insertLinks(links)) {
      notice.value = 'Редактор недоступен для вставки ссылок.'
      return
    }
    batch.linksRecovered = links
    batch.recoveryNotePath = tab.path
    batch.recoveryReason = 'Ссылки вставлены в текущую заметку.'
    notice.value = `Ссылки вставлены в «${tab.path}».`
  }

  async function finalizeAttachmentBatch(batch: AttachmentBatch) {
    if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
    const doneItems = attachmentResultItems(batch)
    const failed = batch.items.find(item => item.status === 'failed')
    if (failed?.error) error.value = failed.error
    if (!doneItems.length) {
      batch.running = false
      if (!failed && batch.stopped) notice.value = 'Импорт вложений остановлен.'
      return
    }
    // Published files also belong in the tree when the editor needs recovery.
    void store.reloadFolders(doneItems.map(item => item.attachment!.path))
    const links = doneItems.map(item => markdownAttachmentLink(item.attachment!, batch.notePath))
    const tab = tabs.value.find(candidate => candidate.key === batch.tabKey)
    const pane = tab ? paneForTab(tab) : undefined
    let contextValid = !batch.stopped && !batch.needsRecovery && !!tab && !!pane && activeInArea(tab) &&
      tab.fileId === batch.fileId && tab.path === batch.notePath && tab.base.revision === batch.baseRevision &&
      tab.editSeq === batch.editSeq && !tab.pendingCell && !tab.base.readOnly && !gitSettings.value?.readOnly &&
      !tab.missing && isMarkdown(tab.path)
    let recoveryReason = batch.recoveryReason
    if (!contextValid || !recoveryReason) {
      if (tab && !tab.pendingCell && tab.base.revision === batch.baseRevision && tab.editSeq === batch.editSeq && contextValid) {
        const text = store.text(tab)
        const clamp = (value: number) => Math.max(0, Math.min(text.length, Math.trunc(value)))
        const from = typeof batch.placement === 'number' ? clamp(batch.placement) : clamp(batch.placement.from)
        const to = typeof batch.placement === 'number' ? clamp(batch.placement) : clamp(batch.placement.to)
        const insert = links.join('\n')
        if (text.length - (Math.abs(to - from)) + insert.length > 5 * 1024 * 1024) {
          contextValid = false
          recoveryReason = 'Превышен лимит текста заметки. Созданные файлы сохранены — получите ссылки отдельно.'
        } else if (tab.mode === 'read') {
          tab.mode = 'edit'
        }
        if (contextValid) {
          await nextTick()
          if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
          const currentPane = paneForTab(tab)
          if (!currentPane || !activeInArea(tab) || tab.editSeq !== batch.editSeq ||
            tab.base.revision !== batch.baseRevision || tab.pendingCell) {
            recoveryReason = 'Активная вкладка изменилась. Созданные файлы сохранены — получите ссылки для текущей заметки.'
          } else if (!currentPane.insertLinks(links, batch.placement)) {
            recoveryReason = 'Редактор недоступен для вставки ссылок.'
          } else {
            batch.inserted = true
          }
        }
      }
    }
    if (!batch.inserted) {
      if (!recoveryReason) {
        if (!tab) {
          recoveryReason = 'Целевая вкладка недоступна. Созданные файлы сохранены — получите ссылки для текущей заметки.'
        } else if (!activeInArea(tab)) {
          recoveryReason = 'Активная вкладка изменилась. Созданные файлы сохранены — получите ссылки для текущей заметки.'
        } else if (tab.pendingCell) {
          recoveryReason = 'В таблице есть незавершённая правка ячейки. Созданные файлы сохранены — получите ссылки заново.'
        } else if (tab.base.revision !== batch.baseRevision || tab.editSeq !== batch.editSeq) {
          recoveryReason = 'Заметка или буфер изменились во время импорта. Созданные файлы сохранены — получите ссылки заново.'
        } else if (tab.base.readOnly || gitSettings.value?.readOnly || tab.missing) {
          recoveryReason = 'Заметка доступна только для чтения. Созданные файлы сохранены — получите ссылки в доступной заметке.'
        } else {
          recoveryReason = 'Результат нельзя вставить автоматически. Созданные файлы сохранены — получите ссылки заново.'
        }
      }
      batch.needsRecovery = true
      batch.recoveryReason = recoveryReason
    } else {
      batch.needsRecovery = false
      batch.recoveryReason = ''
      notice.value = failed
        ? `Вложено файлов: ${doneItems.length}. Не вложено: ${batch.items.filter(item => !['done', 'stopped'].includes(item.status)).length}.`
        : `Вложено файлов: ${doneItems.length}.`
    }
    batch.running = false
  }

  async function runAttachmentBatch(batch: AttachmentBatch) {
    if (attachmentBatch.value !== batch) return
    batch.running = true
    try {
      for (const item of batch.items) {
        if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
        if (item.status !== 'pending') continue
        if (batch.stopped) {
          item.status = 'stopped'
          continue
        }
        item.status = 'importing'
        item.error = undefined
        try {
          const attachment = await importAttachmentItem(batch, item)
          if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
          if (attachment) {
            item.attachment = attachment
            item.status = 'done'
          } else if (item.status === 'importing') {
            item.status = 'failed'
            item.error = 'Файл не вложен.'
          }
        } catch (reason) {
          if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
          item.status = 'failed'
          item.error = explanation(reason)
        }
      }
      if (attachmentBatch.value !== batch || active.value?.sessionId !== batch.sessionId) return
      for (const item of batch.items) {
        if (item.status === 'pending') item.status = 'stopped'
      }
      await finalizeAttachmentBatch(batch)
    } finally {
      batch.running = false
      if (attachmentBatch.value === batch && active.value?.sessionId !== batch.sessionId) attachmentBatch.value = undefined
    }
  }

  function stopAttachmentImport() {
    const batch = attachmentBatch.value
    if (!batch?.running || batch.stopped) return
    batch.stopped = true
    notice.value = 'Импорт остановится после текущего файла.'
  }

  function closeAttachmentBatch() {
    if (attachmentBatch.value?.running) return
    attachmentBatch.value = undefined
  }

  return {
    attachmentBatch, startPickedImport, pasteAttachments, dropAttachments, getRecoveredAttachmentLinks,
    insertRecoveredAttachmentLinks, stopAttachmentImport, closeAttachmentBatch, attachmentStatusLabel,
  }
}
