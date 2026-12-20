<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useWorkspace } from '../workspace/store'
import RefactorDialog from '../refactor/RefactorDialog.vue'
import { useRefactor } from '../refactor/store'
import { createDropController, dropInvalidReason, type DropState } from './treeDrag'
import { explanation, type vault } from '../../bridge'

const store = useWorkspace()
const refactor = useRefactor()
const { active, folders, selectedFolder, current, journal, clipboard, undoPrompt } = storeToRefs(store)
const emit = defineEmits<{ open: [node: vault.Node] }>()

type Row = { node: vault.Node; depth: number; parent: string }
type Marker = { marker: 'more' | 'failure' | 'empty' | 'loading'; id: string; depth: number }
const rows = computed(() => {
  const visible: (Row | Marker)[] = []
  function walk(id: string, depth: number) {
    const folder = folders.value[id]
    if (!folder?.expanded) return
    for (const node of folder.items) {
      visible.push({ node, depth, parent: id })
      if (node.kind === 'directory') walk(node.id, depth + 1)
    }
    if (folder.error) visible.push({ marker: 'failure', id, depth })
    else if (folder.loading) visible.push({ marker: 'loading', id, depth })
    else if (!folder.items.length) visible.push({ marker: 'empty', id, depth })
    if (folder.next && !folder.error) visible.push({ marker: 'more', id, depth })
  }
  if (active.value) walk(active.value.rootId, 0)
  return visible
})

const selectedNode = ref<{ node: vault.Node; parent: string }>()

function rememberRow(row: Row) {
  selectedNode.value = { node: row.node, parent: row.parent }
}

function chooseRoot() {
  if (active.value) selectedFolder.value = active.value.rootId
  selectedNode.value = undefined
}

function choose(row: Row) {
  rememberRow(row)
  if (row.node.kind === 'directory') {
    selectedFolder.value = row.node.id
    const folder = folders.value[row.node.id]
    if (folder?.loaded) folder.expanded = !folder.expanded
    else void store.loadFolder(row.node.id)
    return
  }
  selectedFolder.value = row.parent
  emit('open', row.node)
}

type Operation = { kind: 'rename' | 'move' | 'delete'; node: vault.Node; parent: string }
const menu = ref<{ node: vault.Node; parent: string; x: number; y: number }>()
const operation = ref<Operation>()
const nameInput = ref('')
const targetId = ref('')
const permanent = ref(false)
const preview = ref<vault.DeletePreview>()
const acceptRisk = ref(false)
const previewBusy = ref(false)
const undoAcceptRisk = ref(false)
const dialogError = ref('')
const busyPaths = ref<string[]>([])
const working = ref(false)
const undoWorking = ref(false)
type PendingPreview = { kind: 'rename' | 'move'; node: vault.Node; name?: string; targetDirId?: string }
const pendingPreview = ref<PendingPreview>()
const previewOpen = ref(false)
const previewTitle = ref('')
const previewConfirmLabel = ref('Применить')
const previewWorking = ref(false)
const previewError = ref('')
const renameDialog = useTemplateRef<HTMLDialogElement>('renameDialog')
const moveDialog = useTemplateRef<HTMLDialogElement>('moveDialog')
const deleteDialog = useTemplateRef<HTMLDialogElement>('deleteDialog')
const undoDialog = useTemplateRef<HTMLDialogElement>('undoDialog')
const menuList = useTemplateRef<HTMLUListElement>('menuList')
let origin: HTMLElement | null = null

const kindLabels: Record<string, string> = {
  delete: 'Удаление', rename: 'Переименование', move: 'Перемещение', copy: 'Копирование', refactor: 'Рефакторинг',
}
const operationLabels: Record<string, string> = {
  replace: 'Замена текста', rename_tag: 'Переименование тега', rename_heading: 'Переименование заголовка',
  set_property: 'Установка свойства', remove_property: 'Удаление свойства', fix_links: 'Исправление ссылок',
}

function kindLabel(kind: string) {
  return kindLabels[kind] ?? kind
}

function operationLabel(operation?: string) {
  return operation ? (operationLabels[operation] ?? operation) : ''
}

function dropTargetLabel(path: string) {
  return path === '.' || !path ? (active.value?.name ?? '') : path
}

function dropReasonLabel(state: DropState) {
  switch (state.reason) {
    case 'own-subtree': return 'Нельзя переместить папку в собственную.'
    case 'same-parent': return 'Объект уже находится в этой папке.'
    case 'occupied': return 'В этой папке уже есть объект с таким именем.'
    case 'not-directory': return 'Цель должна быть папкой.'
    case 'preview': return state.message || 'Перемещение в эту папку недоступно.'
    default: return 'Цель недоступна.'
  }
}

function occupiedPaths() {
  const paths = new Set<string>()
  for (const folder of Object.values(folders.value)) {
    for (const item of folder.items) paths.add(item.path.toLowerCase())
  }
  return paths
}

async function openMovePreview(source: vault.Node, targetDirId: string): Promise<boolean> {
  if (!active.value) return false
  const ok = await refactor.preview(active.value.sessionId, { operation: 'move', nodeId: source.id, targetDirId })
  if (!ok) {
    store.error = refactor.error || 'Не удалось построить предпросмотр перемещения.'
    return false
  }
  pendingPreview.value = { kind: 'move', node: source, targetDirId }
  previewTitle.value = 'Предпросмотр перемещения'
  previewConfirmLabel.value = 'Переместить'
  previewError.value = ''
  previewOpen.value = true
  return true
}

const drop = createDropController({
  preview: (source, target, signal) => store.previewMove(source, target, signal),
  move: (source, targetDirId) => openMovePreview(source, targetDirId),
  invalidReason: (source, target) => dropInvalidReason(source, target, occupiedPaths()),
  describeError: explanation,
})

watch(undoPrompt, async prompt => {
  undoAcceptRisk.value = false
  await nextTick()
  if (prompt) {
    if (undoDialog.value && !undoDialog.value.open) undoDialog.value.showModal()
  } else {
    undoDialog.value?.close()
  }
})

onMounted(() => window.addEventListener('keydown', dragEscape))
onBeforeUnmount(() => window.removeEventListener('keydown', dragEscape))

const previewKindLabels: Record<string, string> = {
  directory: 'Папки', note: 'Заметки', source: 'Исходники схем', image: 'Изображения', unsupported: 'Прочие файлы',
}
const previewRows = computed(() => {
  const counts = preview.value?.counts ?? {}
  return Object.entries(counts).filter(([, count]) => count > 0)
    .map(([kind, count]) => ({ label: previewKindLabels[kind] ?? kind, count }))
})
const deleteRiskRequired = computed(() => {
  const value = preview.value
  return !!value && ((value.linkCount ?? 0) > 0 || (value.links?.length ?? 0) > 0 || !!value.partial)
})
const deleteLinks = computed(() => preview.value?.links ?? [])

const folderChoices = computed(() => {
  const choices: { id: string; label: string; depth: number; disabled: boolean }[] = []
  const root = active.value
  const moved = operation.value?.node
  if (!root || !moved) return choices
  const movedKey = moved.path.toLowerCase()
  const parentKey = (moved.path.includes('/') ? moved.path.slice(0, moved.path.lastIndexOf('/')) : '.').toLowerCase()
  choices.push({ id: root.rootId, label: root.name, depth: 0, disabled: parentKey === '.' })
  function walk(id: string, depth: number) {
    const folder = folders.value[id]
    if (!folder?.loaded) return
    for (const item of folder.items) {
      if (item.kind !== 'directory') continue
      const key = item.path.toLowerCase()
      choices.push({
        id: item.id, label: item.name, depth,
        disabled: key === movedKey || key.startsWith(movedKey + '/') || key === parentKey,
      })
      walk(item.id, depth + 1)
    }
  }
  walk(root.rootId, 1)
  return choices
})

function openMenu(row: Row, event: MouseEvent | KeyboardEvent) {
  origin = event.currentTarget instanceof HTMLElement ? event.currentTarget : null
  const rect = origin?.getBoundingClientRect()
  const x = event instanceof MouseEvent ? event.clientX : (rect?.left ?? 0)
  const y = event instanceof MouseEvent ? event.clientY : (rect?.bottom ?? 0)
  menu.value = { node: row.node, parent: row.parent, x: Math.min(x, window.innerWidth - 220), y: Math.min(y, window.innerHeight - 260) }
  void nextTick(() => menuList.value?.querySelector<HTMLButtonElement>('button')?.focus())
}

function closeMenu(restoreFocus = true) {
  menu.value = undefined
  if (restoreFocus) origin?.focus()
}

function menuBlur(event: FocusEvent) {
  if (menuList.value && event.relatedTarget instanceof Node && menuList.value.contains(event.relatedTarget)) return
  closeMenu(false)
}

function menuKey(event: KeyboardEvent) {
  const items = Array.from(menuList.value?.querySelectorAll<HTMLButtonElement>('button') ?? [])
  if (!items.length) return
  const at = items.indexOf(document.activeElement as HTMLButtonElement)
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    const next = event.key === 'ArrowDown' ? (at + 1) % items.length : (at - 1 + items.length) % items.length
    items[next]?.focus()
  } else if (event.key === 'Home') {
    event.preventDefault()
    items[0]?.focus()
  } else if (event.key === 'End') {
    event.preventDefault()
    items[items.length - 1]?.focus()
  }
}

function rowKey(row: Row, event: KeyboardEvent) {
  if (event.key !== 'F2' && event.key !== 'Delete' && event.key !== 'ContextMenu') return
  origin = event.currentTarget instanceof HTMLElement ? event.currentTarget : null
  event.preventDefault()
  if (event.key === 'F2') startRename(row)
  else if (event.key === 'Delete') void startDelete(row, event.shiftKey)
  else openMenu(row, event)
}

function treeKey(event: KeyboardEvent) {
  if (!(event.ctrlKey || event.metaKey) || event.altKey || event.shiftKey) return
  if (event.target instanceof Element &&
    event.target.closest('dialog, input, textarea, select, [contenteditable="true"]')) return
  const code = (!event.code || event.code === 'Unidentified') && /^[a-z]$/iu.test(event.key)
    ? 'Key' + event.key.toUpperCase() : event.code
  if (code !== 'KeyC' && code !== 'KeyV' && code !== 'KeyD' && code !== 'KeyZ') return
  event.preventDefault()
  const row = selectedNode.value
  if (code === 'KeyZ') {
    void store.undoLast()
  } else if (code === 'KeyV') {
    void store.pasteInto(row?.node)
  } else if (code === 'KeyC') {
    if (row) store.copyToClipboard(row.node)
  } else if (code === 'KeyD') {
    if (row) void store.duplicateNode(row.node)
  }
}

function startDrag(row: Row, event: DragEvent) {
  if (working.value) {
    event.preventDefault()
    return
  }
  drop.start(row.node)
  if (event.dataTransfer) {
    event.dataTransfer.effectAllowed = 'move'
    event.dataTransfer.setData('text/plain', row.node.path)
  }
}

function dragOver(row: Row, event: DragEvent) {
  if (!drop.state.sourceId) return
  if (event.dataTransfer) event.dataTransfer.dropEffect = drop.state.status === 'invalid' ? 'none' : 'move'
  void drop.hover(row.node)
}

function dragLeave(row: Row, event: DragEvent) {
  const target = event.currentTarget
  if (target instanceof HTMLElement && event.relatedTarget instanceof Node && target.contains(event.relatedTarget)) return
  drop.leave(row.node)
}

async function dropOn(row: Row, event: DragEvent) {
  event.preventDefault()
  await drop.drop(row.node)
}

function dragEnd() {
  drop.end()
}

function dragEscape(event: KeyboardEvent) {
  if (event.key === 'Escape' && drop.state.sourceId) {
    event.preventDefault()
    drop.cancel()
  }
}

function startRename(row: Row) {
  closeMenu(false)
  operation.value = { kind: 'rename', node: row.node, parent: row.parent }
  nameInput.value = row.node.name
  dialogError.value = ''
  renameDialog.value?.showModal()
  const input = renameDialog.value?.querySelector<HTMLInputElement>('input')
  input?.focus()
  input?.select()
}

function startMove(row: Row) {
  closeMenu(false)
  operation.value = { kind: 'move', node: row.node, parent: row.parent }
  targetId.value = row.parent
  dialogError.value = ''
  moveDialog.value?.showModal()
}

async function refreshDeletePreview() {
  const op = operation.value
  if (!op || op.kind !== 'delete' || previewBusy.value) return
  previewBusy.value = true
  acceptRisk.value = false
  preview.value = undefined
  dialogError.value = ''
  try {
    const value = await store.previewDelete(op.node, permanent.value)
    if (!operation.value || operation.value.node.id !== op.node.id) return
    preview.value = value
    if (value.busy?.length) busyPaths.value = value.busy.map(item => item.path)
  } catch (reason) {
    if (operation.value?.node.id === op.node.id) dialogError.value = explanation(reason)
  } finally {
    previewBusy.value = false
  }
}

async function startDelete(row: Row, permanentDelete = false) {
  closeMenu(false)
  operation.value = { kind: 'delete', node: row.node, parent: row.parent }
  permanent.value = permanentDelete
  preview.value = undefined
  acceptRisk.value = false
  dialogError.value = ''
  busyPaths.value = store.operationBlockers(row.node).map(tab => tab.path)
  deleteDialog.value?.showModal()
  if (busyPaths.value.length) return
  void refreshDeletePreview()
}

function closeDialog() {
  const nodeID = operation.value?.node.id ?? ''
  renameDialog.value?.close()
  moveDialog.value?.close()
  deleteDialog.value?.close()
  previewOpen.value = false
  pendingPreview.value = undefined
  operation.value = undefined
  working.value = false
  void nextTick(() => {
    if (origin?.isConnected) origin.focus()
    else if (nodeID) document.querySelector<HTMLButtonElement>(`.tree-row[data-node-id="${CSS.escape(nodeID)}"]`)?.focus()
  })
}

async function startRenamePreview() {
  const op = operation.value
  if (!op || working.value || !active.value) return
  working.value = true
  dialogError.value = ''
  const ok = await refactor.preview(active.value.sessionId, {
    operation: 'rename', nodeId: op.node.id, name: nameInput.value.trim(),
  })
  working.value = false
  if (!ok) {
    dialogError.value = refactor.error || 'Не удалось построить предпросмотр ссылок.'
    return
  }
  renameDialog.value?.close()
  pendingPreview.value = { kind: 'rename', node: op.node, name: nameInput.value.trim() }
  previewTitle.value = 'Предпросмотр переименования'
  previewConfirmLabel.value = 'Переименовать'
  previewError.value = ''
  previewOpen.value = true
}

async function confirmRename() {
  await startRenamePreview()
}

async function confirmMove() {
  const op = operation.value
  if (!op || working.value || !targetId.value || !active.value) return
  working.value = true
  dialogError.value = ''
  const ok = await refactor.preview(active.value.sessionId, {
    operation: 'move', nodeId: op.node.id, targetDirId: targetId.value,
  })
  working.value = false
  if (!ok) {
    dialogError.value = refactor.error || 'Не удалось построить предпросмотр ссылок.'
    return
  }
  moveDialog.value?.close()
  pendingPreview.value = { kind: 'move', node: op.node, targetDirId: targetId.value }
  previewTitle.value = 'Предпросмотр перемещения'
  previewConfirmLabel.value = 'Переместить'
  previewError.value = ''
  previewOpen.value = true
}

function closeRefactorPreview() {
  if (!previewWorking.value) closeDialog()
}

async function confirmRefactorPreview(exclude: string[]) {
  void exclude
  const pending = pendingPreview.value
  if (!pending || previewWorking.value) return
  previewWorking.value = true
  previewError.value = ''
  const job = pending.kind === 'rename' && pending.name !== undefined
    ? store.renameNode(pending.node, pending.name)
    : pending.targetDirId !== undefined ? store.moveNode(pending.node, pending.targetDirId) : Promise.resolve(false)
  const ok = await job
  previewWorking.value = false
  if (ok) {
    closeDialog()
  } else {
    previewError.value = store.error
  }
}

async function confirmDelete() {
  const op = operation.value
  if (!op || working.value || previewBusy.value || !preview.value) return
  if (deleteRiskRequired.value && !acceptRisk.value) return
  working.value = true
  dialogError.value = ''
  const ok = preview.value.planId
    ? await store.deleteNode(op.node, permanent.value, {
      planId: preview.value.planId, acceptRisk: deleteRiskRequired.value ? acceptRisk.value : undefined,
    })
    : await store.deleteNode(op.node, permanent.value)
  working.value = false
  if (ok) {
    closeDialog()
  } else {
    dialogError.value = store.error
  }
}

function copyRow(node: vault.Node) {
  closeMenu(false)
  store.copyToClipboard(node)
}

async function duplicateRow(node: vault.Node) {
  closeMenu(false)
  await store.duplicateNode(node)
}

async function pasteRow(node: vault.Node) {
  closeMenu(false)
  await store.pasteInto(node)
}

async function undoFromEntry(entry: vault.JournalEntry) {
  await store.undoEntry(entry.id)
}

function declineUndoPrompt() {
  store.cancelUndoPrompt()
}

async function confirmUndoPrompt() {
  if (undoWorking.value) return
  if (undoPrompt.value?.conflict.kind === 'delete_risk' && !undoAcceptRisk.value) return
  undoWorking.value = true
  await store.acceptUndoPrompt()
  undoWorking.value = false
}

function focusPath(path: string) {
  const rows = Array.from(document.querySelectorAll<HTMLButtonElement>('.tree-row'))
  const target = rows.find(row => row.title === path)
  target?.focus()
}

defineExpose({ focusPath })
</script>

<template>
  <nav v-if="active" class="tree" aria-label="Файлы базы" @keydown="treeKey">
    <button class="tree-root" :class="{ 'folder-selected': selectedFolder === active.rootId }" @click="chooseRoot">
      {{ active.name }}
    </button>
    <ul class="tree-list">
      <li v-for="row in rows" :key="'node' in row ? row.node.id : row.id + row.marker" :style="{ '--depth': row.depth }">
        <button
          v-if="'node' in row"
          class="tree-row"
          :data-node-id="row.node.id"
          :data-drop-state="drop.state.targetId === row.node.id ? drop.state.status : undefined"
          :draggable="!working"
          :class="{
            'folder-selected': row.node.id === selectedFolder,
            'file-selected': row.node.path === current?.path,
            'tree-dragging': drop.state.sourceId === row.node.id,
            'drop-valid': drop.state.targetId === row.node.id && drop.state.status === 'valid',
            'drop-invalid': drop.state.targetId === row.node.id && drop.state.status === 'invalid',
          }"
          :title="row.node.path"
          :aria-expanded="row.node.kind === 'directory' ? !!folders[row.node.id]?.expanded : undefined"
          :aria-current="row.node.path === current?.path ? 'page' : undefined"
          @click="choose(row)"
          @focus="rememberRow(row)"
          @contextmenu.prevent="openMenu(row, $event)"
          @keydown="rowKey(row, $event)"
          @dragstart="startDrag(row, $event)"
          @dragover.prevent="dragOver(row, $event)"
          @dragleave="dragLeave(row, $event)"
          @drop.prevent="dropOn(row, $event)"
          @dragend="dragEnd"
        >
          <span v-if="row.node.kind === 'directory'" class="tree-icon" aria-hidden="true">{{ folders[row.node.id]?.expanded ? '⌄' : '›' }}</span>
          <span v-else class="file-icon" aria-hidden="true" />
          <span class="tree-name">{{ row.node.name }}</span>
        </button>
        <button v-else-if="row.marker === 'more'" class="tree-row secondary" @click="store.loadFolder(row.id, true)">Показать ещё</button>
        <div v-else-if="row.marker === 'failure'" class="tree-message">
          {{ folders[row.id]?.error }}
          <button class="link-button" @click="store.loadFolder(row.id)">Повторить</button>
        </div>
        <span v-else class="tree-message">{{ row.marker === 'loading' ? 'Загрузка…' : 'Папка пуста' }}</span>
      </li>
    </ul>

    <div v-if="drop.state.sourceId && drop.state.status === 'valid'" class="tree-drop-status" role="status">
      Переместить в «{{ dropTargetLabel(drop.state.targetPath) }}» · ссылок к обновлению: {{ drop.state.linkCount }}
    </div>
    <div v-else-if="drop.state.sourceId && drop.state.status === 'invalid'" class="tree-drop-status error" role="alert">
      {{ dropReasonLabel(drop.state) }}
    </div>
    <p v-if="drop.state.sourceId" class="hint tree-drag-hint">Esc — отменить перетаскивание.</p>

    <section class="tree-journal" aria-label="Журнал операций">
      <h2>Журнал операций</h2>
      <p v-if="!journal.length" class="tree-message">Обратимых операций пока нет.</p>
      <ul v-else class="journal-list">
        <li v-for="entry in journal" :key="entry.id" class="journal-entry">
          <div class="journal-summary">
            <span class="journal-kind">{{ kindLabel(entry.kind) }}</span>
            <span v-if="entry.kind === 'refactor'" class="tree-name">{{ operationLabel(entry.operation) }} · {{ entry.fileCount }} файлов</span>
            <span v-else class="tree-name" :title="entry.newPath || entry.oldPath">{{ entry.object }}</span>
          </div>
          <div v-if="entry.kind !== 'refactor'" class="journal-paths">
            {{ entry.oldPath }}<template v-if="entry.newPath && entry.newPath !== entry.oldPath"> → {{ entry.newPath }}</template>
          </div>
          <button class="link-button" :aria-label="'Отменить: ' + entry.object" @click="undoFromEntry(entry)">Отменить</button>
        </li>
      </ul>
    </section>

    <ul
      v-if="menu" ref="menuList" class="tree-menu" role="menu" aria-label="Действия с объектом"
      :style="{ left: menu.x + 'px', top: menu.y + 'px' }"
      @keydown.escape="closeMenu()" @keydown="menuKey" @focusout="menuBlur"
    >
      <li role="none"><button role="menuitem" @click="startRename({ node: menu.node, depth: 0, parent: menu.parent })">Переименовать <span class="menu-key">F2</span></button></li>
      <li role="none"><button role="menuitem" @click="startMove({ node: menu.node, depth: 0, parent: menu.parent })">Переместить…</button></li>
      <li role="none"><button role="menuitem" @click="copyRow(menu.node)">Копировать <span class="menu-key">Ctrl+C</span></button></li>
      <li v-if="clipboard" role="none"><button role="menuitem" @click="pasteRow(menu.node)">Вставить <span class="menu-key">Ctrl+V</span></button></li>
      <li role="none"><button role="menuitem" @click="duplicateRow(menu.node)">Дублировать <span class="menu-key">Ctrl+D</span></button></li>
      <li role="none"><button role="menuitem" class="danger" @click="startDelete({ node: menu.node, depth: 0, parent: menu.parent })">Удалить <span class="menu-key">Del</span></button></li>
    </ul>

    <dialog ref="renameDialog" class="dialog" aria-labelledby="rename-title" @cancel.prevent="closeDialog">
      <h2 id="rename-title">Переименование</h2>
      <p>{{ operation?.node.path }}</p>
      <label class="dialog-field">
        Новое имя
        <input v-model="nameInput" :disabled="working" @keydown.enter.prevent="confirmRename">
      </label>
      <p v-if="dialogError" role="alert">{{ dialogError }}</p>
      <div class="dialog-actions">
        <button class="button" :disabled="working" @click="closeDialog">Отмена</button>
        <button class="button primary" :disabled="working || !nameInput.trim()" @click="confirmRename">Переименовать</button>
      </div>
    </dialog>

    <dialog ref="moveDialog" class="dialog" aria-labelledby="move-title" @cancel.prevent="closeDialog">
      <h2 id="move-title">Перемещение</h2>
      <p>{{ operation?.node.path }}</p>
      <fieldset class="folder-picker" :disabled="working">
        <legend>Целевая папка</legend>
        <label v-for="choice in folderChoices" :key="choice.id" class="folder-choice" :style="{ '--depth': choice.depth }">
          <input v-model="targetId" type="radio" name="move-target" :value="choice.id" :disabled="choice.disabled">
          {{ choice.label }}
        </label>
      </fieldset>
      <p class="hint">Показаны папки, раскрытые в дереве. Разверните нужную папку заранее.</p>
      <p v-if="dialogError" role="alert">{{ dialogError }}</p>
      <div class="dialog-actions">
        <button class="button" :disabled="working" @click="closeDialog">Отмена</button>
        <button class="button primary" :disabled="working || !targetId" @click="confirmMove">Переместить</button>
      </div>
    </dialog>

    <dialog ref="deleteDialog" class="dialog" aria-labelledby="delete-title" @cancel.prevent="closeDialog">
      <h2 id="delete-title">Удаление</h2>
      <p>{{ operation?.node.path }}</p>
      <template v-if="busyPaths.length">
        <p role="alert">Несохранённые правки мешают удалению. Сохраните или отмените их в файлах:</p>
        <ul class="delete-list"><li v-for="path in busyPaths" :key="path">{{ path }}</li></ul>
      </template>
      <template v-else-if="preview">
        <p v-if="permanent && preview.kind === 'directory'">Папка будет удалена безвозвратно со всем содержимым:</p>
        <p v-else-if="permanent">Файл будет удалён безвозвратно.</p>
        <p v-else-if="preview.kind === 'directory'">Папка будет перемещена в системную корзину со всем содержимым:</p>
        <p v-else>Файл будет перемещён в системную корзину.</p>
        <ul v-if="preview.kind === 'directory'" class="delete-list">
          <li v-for="row in previewRows" :key="row.label">{{ row.label }}: {{ row.count }}</li>
          <li>Всего объектов: {{ preview.total }}</li>
        </ul>
        <template v-if="deleteRiskRequired">
          <p class="message error delete-risk-warning" role="alert">
            <span>
              На удаляемые объекты есть ссылки или проверка неполная. Ссылок: {{ preview.linkCount ?? 0 }}.
              Ссылки в оставшихся заметках не будут изменены.
            </span>
          </p>
          <ul v-if="deleteLinks.length" class="delete-link-list">
            <li v-for="(link, index) in deleteLinks" :key="index">
              <span>{{ link.sourcePath }} · строка {{ link.line }}</span>
              <span v-if="link.unsaved"> · несохранённая версия</span>
              <span v-if="link.state === 'ambiguous'"> · неоднозначная цель</span>
              <span class="hint"> → {{ link.target }}</span>
            </li>
          </ul>
          <template v-if="preview.partial">
            <p>Проверка неполная: часть заметок недоступна.</p>
            <ul v-if="preview.skipped?.length" class="delete-link-list">
              <li v-for="item in preview.skipped" :key="item.path + item.reason">{{ item.path }} — {{ item.reason }}</li>
            </ul>
          </template>
        </template>
      </template>
      <p v-else-if="!dialogError">Проверка состава и ссылок…</p>
      <label class="dialog-check">
        <input v-model="permanent" type="checkbox" :disabled="working || previewBusy" @change="refreshDeletePreview">
        Удалить безвозвратно <span class="menu-key">Shift+Delete</span>
      </label>
      <label v-if="preview && deleteRiskRequired" class="dialog-check delete-risk-check">
        <input v-model="acceptRisk" type="checkbox" :disabled="working || previewBusy">
        Согласен с риском: удалить несмотря на ссылки и неполную проверку
      </label>
      <p v-if="dialogError" role="alert">{{ dialogError }}</p>
      <div class="dialog-actions">
        <button class="button" :disabled="working || previewBusy" @click="refreshDeletePreview">Проверить снова</button>
        <button class="button" :disabled="working" @click="closeDialog">Отмена</button>
        <button
          class="button danger"
          :disabled="working || previewBusy || busyPaths.length > 0 || !preview || (deleteRiskRequired && !acceptRisk)"
          @click="confirmDelete"
        >
          {{ permanent ? 'Удалить безвозвратно' : 'Удалить в корзину' }}
        </button>
      </div>
    </dialog>

    <dialog ref="undoDialog" class="dialog" aria-labelledby="undo-title" @cancel.prevent="declineUndoPrompt">
      <h2 id="undo-title">{{ undoPrompt?.conflict.kind === 'name' ? 'Исходный путь занят' : undoPrompt?.conflict.kind === 'delete_risk' ? 'Удаление копии со ссылками' : undoPrompt?.conflict.kind === 'changed_file' ? 'Файл изменился' : 'Копия изменилась' }}</h2>
      <template v-if="undoPrompt?.conflict.kind === 'name'">
        <p>Исходный путь {{ undoPrompt.conflict.path }} уже занят. Восстановить объект под свободным именем?</p>
        <p><strong>{{ undoPrompt.conflict.proposedName }}</strong></p>
      </template>
      <template v-else-if="undoPrompt?.conflict.kind === 'delete_risk'">
        <p>{{ undoPrompt.conflict.message }}</p>
        <p class="message error" role="alert">
          <span>На копию есть ссылки или проверка неполная. Ссылок: {{ undoPrompt.preview?.linkCount ?? 0 }}.</span>
        </p>
        <ul v-if="undoPrompt.preview?.links?.length" class="delete-link-list">
          <li v-for="(link, index) in undoPrompt.preview.links" :key="index">
            <span>{{ link.sourcePath }} · строка {{ link.line }}</span>
            <span v-if="link.unsaved"> · несохранённая версия</span>
            <span v-if="link.state === 'ambiguous'"> · неоднозначная цель</span>
            <span class="hint"> → {{ link.target }}</span>
          </li>
        </ul>
        <template v-if="undoPrompt.preview?.partial">
          <p>Проверка неполная: часть заметок недоступна.</p>
          <ul v-if="undoPrompt.preview.skipped?.length" class="delete-link-list">
            <li v-for="item in undoPrompt.preview.skipped" :key="item.path + item.reason">{{ item.path }} — {{ item.reason }}</li>
          </ul>
        </template>
        <label class="dialog-check delete-risk-check">
          <input v-model="undoAcceptRisk" type="checkbox" :disabled="undoWorking">
          Согласен с риском: удалить копию несмотря на ссылки и неполную проверку
        </label>
      </template>
      <p v-else>{{ undoPrompt?.conflict.message }}</p>
      <p v-if="undoPrompt?.conflict.path" class="hint">{{ undoPrompt.conflict.path }}</p>
      <p v-if="store.error" role="alert">{{ store.error }}</p>
      <div class="dialog-actions">
        <button class="button" :disabled="undoWorking" @click="declineUndoPrompt">{{ undoPrompt?.conflict.kind === 'changed_file' ? 'Закрыть' : 'Отмена' }}</button>
        <button
          v-if="undoPrompt?.conflict.kind !== 'changed_file'" class="button primary"
          :disabled="undoWorking || (undoPrompt?.conflict.kind === 'delete_risk' && !undoAcceptRisk)"
          @click="confirmUndoPrompt"
        >
          {{ undoPrompt?.conflict.kind === 'name' ? 'Восстановить под свободным именем' : 'Удалить копию' }}
        </button>
      </div>
    </dialog>

    <RefactorDialog
      v-if="previewOpen && active" :open="previewOpen" :session-id="active.sessionId" delegate
      :title="previewTitle" :confirm-label="previewConfirmLabel" :working="previewWorking" :error="previewError"
      @close="closeRefactorPreview" @confirm="confirmRefactorPreview"
    />
  </nav>
</template>
