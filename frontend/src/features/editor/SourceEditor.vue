<script setup lang="ts">
import { computed, nextTick, onMounted, onBeforeUnmount, ref, shallowRef, useTemplateRef, watch } from 'vue'
import type { ChangeDesc, EditorState } from '@codemirror/state'
import { EditorView } from '@codemirror/view'
import { ensureSyntaxTree } from '@codemirror/language'
import { isolateHistory, redo, undo } from '@codemirror/commands'
import { slug } from '../preview/markdown'
import { livePreviewMode, sourcePresentation } from './editorState'
import { livePreview } from './livePreview'
import { liveLinkAt } from './liveFormatting'
import { useLinkPreview } from '../navigation/linkPreview'
import { liveBlocks, liveProperties, diagramTargets, tableTargets, queryTargets, type LiveDiagram, type LiveQuery } from './liveBlocks'
import { changeTable, editTableCell, insertTable, type MarkdownTable, type PendingTableCell, type TableCommand, type TableEdit, type TablePosition } from './markdownTable'
import VisualPreview from '../preview/VisualPreview.vue'
import { DiagramPreviewCache } from '../preview/diagramCache'
import TableGrid from './TableGrid.vue'
import AtlasQueryBlock from '../bases/AtlasQueryBlock.vue'
import { bindings, call, explanation, type app, type vault } from '../../bridge'
import { filterInsertCommands, type InsertKind } from './insertMenu'
import type { BaseRow } from '../bases/format'

const props = defineProps<{
  state: EditorState; scroll: number; tabKey: string; live?: boolean
  sessionId: string; fileId: string; revision: string; dirty: boolean; editSeq: number; epoch: number
  pendingCell?: PendingTableCell
  attachments?: boolean
  readOnly?: boolean
  allowCellEdit?: boolean
}>()
const emit = defineEmits<{
  update: [key: string, state: EditorState, changed: boolean, changes?: readonly ChangeDesc[]]
  pending: [key: string, cell: PendingTableCell | undefined]
  message: [message: string]
  position: [key: string, scroll: number]
  pasteFiles: [files: File[], range: { from: number; to: number }]
  dropFiles: [files: File[], position: number]
  link: [target: string, wiki: boolean]
  settings: []
  openResource: [node: vault.Node, line: number]
}>()
const root = useTemplateRef('root')
let view: EditorView | undefined
let observer: MutationObserver | undefined
type DiagramTarget = { element: HTMLElement; block: LiveDiagram; key: number }
type QueryTarget = { element: HTMLElement; block: LiveQuery; key: number }
type TableTarget = { element: HTMLElement; table: MarkdownTable; key: number }
const diagrams = shallowRef<DiagramTarget[]>([])
const queries = shallowRef<QueryTarget[]>([])
const diagramCache = new DiagramPreviewCache()
const tables = shallowRef<TableTarget[]>([])
const pending = shallowRef<PendingTableCell | undefined>(props.pendingCell)
const detachedInput = computed(() => pending.value && !tables.value.some(entry => sameTable(entry.table, pending.value!.table)))
let nextTarget = 0
const linkPreview = useLinkPreview()
const slashMenu = ref<{ from: number; to: number; query: string; index: number; x: number; y: number }>()
const tocDialog = useTemplateRef<HTMLDialogElement>('tocDialog')
const tocPrompt = ref<{ start: number; end: number; oldText: string; newText: string; block: string; expected: string }>()

function toggleFence(line: string, fence: { char: string; length: number } | undefined) {
  const trimmed = line.trimStart()
  const match = /^(`{3,}|~{3,})/.exec(trimmed)
  if (!fence) return match ? { char: match[1]![0]!, length: match[1]!.length } : undefined
  if (match && match[1]![0] === fence.char && match[1]!.length >= fence.length &&
    trimmed.slice(match[0].length).trim() === '') return undefined
  return fence
}

function insideCodeOrYaml(state: EditorState, lineNumber: number) {
  let fence: { char: string; length: number } | undefined
  for (let number = 1; number < lineNumber; number++) {
    fence = toggleFence(state.doc.line(number).text, fence)
  }
  if (fence) return true
  if (state.doc.lines > 1 && state.doc.line(1).text.trim() === '---') {
    let closed = false
    for (let number = 2; number <= state.doc.lines; number++) {
      if (state.doc.line(number).text.trim() === '---') {
        closed = true
        if (lineNumber > number) return false
        if (lineNumber === number) return false
        break
      }
    }
    if (!closed) return lineNumber > 1
  }
  return false
}

function updateSlashMenu(state: EditorState) {
  if (!view || state.readOnly || !props.attachments || pending.value || state.selection.ranges.length !== 1 ||
    !state.selection.main.empty) {
    slashMenu.value = undefined
    return
  }
  const cursor = state.selection.main.head
  const line = state.doc.lineAt(cursor)
  const prefix = state.sliceDoc(line.from, cursor)
  const match = /^[ \t]*\/([^\s]*)$/u.exec(prefix)
  if (!match || cursor !== line.to || insideCodeOrYaml(state, line.number)) {
    slashMenu.value = undefined
    return
  }
  const query = match[1] ?? ''
  const items = filterInsertCommands(query)
  if (!items.length) {
    slashMenu.value = undefined
    return
  }
  const from = cursor - query.length - 1
  const coords = view.coordsAtPos(from)
  const previous = slashMenu.value
  const index = previous && previous.query === query
    ? Math.min(previous.index, items.length - 1)
    : 0
  slashMenu.value = {
    from, to: cursor, query, index,
    x: coords?.left ?? 12, y: (coords?.bottom ?? 60) + 4,
  }
}

function closeSlashMenu() {
  slashMenu.value = undefined
}

function slashKeydown(event: KeyboardEvent) {
  const menu = slashMenu.value
  if (!menu || !view) return
  const items = filterInsertCommands(menu.query)
  if (!items.length) return
  if (event.key === 'ArrowDown' || event.key === 'ArrowUp') {
    event.preventDefault()
    event.stopPropagation()
    const delta = event.key === 'ArrowDown' ? 1 : -1
    const index = (menu.index + delta + items.length) % items.length
    slashMenu.value = { ...menu, index }
    return
  }
  if (event.key === 'Enter' && !event.isComposing) {
    event.preventDefault()
    event.stopPropagation()
    void chooseInsert(items[menu.index]?.id ?? 'heading')
    return
  }
  if (event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    closeSlashMenu()
  }
}

function insertCommandText(kind: InsertKind): { text: string; anchor: number; head: number } {
  switch (kind) {
    case 'heading':
      return { text: '# ', anchor: 2, head: 2 }
    case 'task':
      return { text: '- [ ] ', anchor: 6, head: 6 }
    case 'quote':
      return { text: '> ', anchor: 2, head: 2 }
    case 'code':
      return { text: '```\n\n```', anchor: 4, head: 4 }
    case 'table': {
      const text = '| Заголовок 1 | Заголовок 2 |\n| --- | --- |\n|  |  |\n'
      return { text, anchor: 2, head: 2 + 'Заголовок 1'.length }
    }
    default:
      return { text: '', anchor: 0, head: 0 }
  }
}

function replaceRangeTransaction(from: number, to: number, insert: string, anchor: number, head = anchor) {
  if (!view) return false
  const length = view.state.doc.length
  const start = Math.max(0, Math.min(length, from))
  const end = Math.max(start, Math.min(length, to))
  const transaction = view.state.update({
    changes: { from: start, to: end, insert },
    selection: { anchor: start + anchor, head: start + head },
    scrollIntoView: true,
    annotations: isolateHistory.of('full'),
  })
  view.dispatch(transaction)
  view.focus()
  slashMenu.value = undefined
  return true
}

async function chooseInsert(kind: InsertKind) {
  const menu = slashMenu.value
  if (!menu || !view) return
  const from = menu.from
  const to = menu.to
  if (kind === 'toc') {
    const expected = view.state.doc.toString()
    const simulated = expected.slice(0, from) + expected.slice(to)
    try {
      const result = await call(() => bindings.DocumentTOC({
        sessionId: props.sessionId, text: simulated,
      } as unknown as app.TOCRequest))
      if (!view || view.state.doc.toString() !== expected) {
        emit('message', 'Текст изменился во время построения оглавления. Повторите команду.')
        return
      }
      if (!result.block || result.state === 'no_headings') {
        emit('message', 'В заметке нет заголовков для оглавления.')
        return
      }
      if (result.state === 'damaged' || result.state === 'manual') {
        emit('message', result.message || 'Границы блока оглавления нарушены.')
        return
      }
      const suffix = expected.slice(to).startsWith('\n') ? '' : '\n'
      replaceRangeTransaction(from, to, result.block + suffix, result.block.length + suffix.length)
    } catch (reason) {
      emit('message', explanation(reason))
    }
    return
  }
  const command = insertCommandText(kind)
  replaceRangeTransaction(from, to, command.text, command.anchor, command.head)
}

function insertBlock(block: string) {
  if (!view) return false
  const selection = view.state.selection.main
  const before = view.state.sliceDoc(0, selection.from)
  const after = view.state.sliceDoc(selection.to)
  const prefix = selection.from > 0 && !before.endsWith('\n\n') ? (before.endsWith('\n') ? '\n' : '\n\n') : ''
  const suffix = after.length > 0 && !after.startsWith('\n') ? '\n\n' : (after.startsWith('\n') ? '' : '\n')
  return replaceRangeTransaction(selection.from, selection.to, prefix + block + suffix,
    (prefix + block).length, (prefix + block).length)
}

async function replaceTableOfContents(manualConfirmed = false): Promise<boolean> {
  if (!view || view.state.readOnly) return false
  const expected = view.state.doc.toString()
  try {
    const result = await call(() => bindings.DocumentTOC({
      sessionId: props.sessionId, text: expected,
    } as unknown as app.TOCRequest))
    if (!view || view.state.doc.toString() !== expected) {
      emit('message', 'Текст изменился во время обновления оглавления. Повторите команду.')
      return false
    }
    if (result.state === 'no_headings' || result.state === 'damaged') {
      emit('message', result.message || 'Оглавление недоступно.')
      return false
    }
    const block = result.block ?? ''
    if (!block) {
      emit('message', 'В заметке нет заголовков для оглавления.')
      return false
    }
    if (result.state === 'missing') {
      return insertBlock(block)
    }
    if (result.state === 'manual') {
      if (!manualConfirmed) {
        tocPrompt.value = {
          start: result.start, end: result.end, oldText: expected.slice(result.start, result.end),
          newText: block, block, expected,
        }
        await nextTick()
        const dialog = tocDialog.value
        if (dialog && !dialog.open) {
          if (typeof dialog.showModal === 'function') dialog.showModal()
          else dialog.setAttribute('open', '')
        }
        dialog?.querySelector<HTMLButtonElement>('button[type="submit"]')?.focus()
        return false
      }
      return replaceRangeTransaction(result.start, result.end, block, block.length)
    }
    return replaceRangeTransaction(result.start, result.end, block, block.length)
  } catch (reason) {
    emit('message', explanation(reason))
    return false
  }
}

function closeTocPrompt() {
  tocDialog.value?.close()
  tocPrompt.value = undefined
  void nextTick(() => view?.focus())
}

async function confirmTocPrompt() {
  const prompt = tocPrompt.value
  if (!prompt) return
  if (!view || view.state.doc.toString() !== prompt.expected) {
    closeTocPrompt()
    emit('message', 'Текст изменился. Обновите оглавление повторно.')
    return
  }
  closeTocPrompt()
  await replaceTableOfContents(true)
}

function hoverLink(event: MouseEvent) {
  if (!view || !props.live) return
  const target = event.target instanceof Element ? event.target.closest('.live-document-link') : null
  if (!target || !view.contentDOM.contains(target)) return
  let position: number
  try { position = view.posAtDOM(target, 0) } catch { return }
  const link = liveLinkAt(view.state, position)
  if (!link) return
  void linkPreview.requestAt({
    sessionId: props.sessionId, fromId: props.fileId, target: link.target, wiki: link.wiki,
    x: event.clientX, y: event.clientY,
  })
}

function leaveLink(event: MouseEvent) {
  if (!view || !props.live) return
  const from = event.target instanceof Element ? event.target.closest('.live-document-link') : null
  if (!from) return
  const related = event.relatedTarget instanceof Node ? event.relatedTarget : null
  if (related && from.contains(related)) return
  linkPreview.hide()
}

function replaceTextRange(from: number, to: number, insert: string, expectedText: string): boolean {
  if (!view || view.state.doc.toString() !== expectedText) return false
  const length = view.state.doc.length
  const start = Math.max(0, Math.min(length, from))
  const end = Math.max(start, Math.min(length, to))
  if (view.state.sliceDoc(start, end).length !== end - start && end > length) return false
  const transaction = view.state.update({
    changes: { from: start, to: end, insert },
    scrollIntoView: true,
    annotations: isolateHistory.of('full'),
  })
  view.dispatch(transaction)
  view.focus()
  return true
}

function applyTextEdits(edits: readonly { start: number; end: number; newText: string }[], expectedText: string): boolean {
  if (!view || view.state.doc.toString() !== expectedText || !edits.length) return false
  const length = view.state.doc.length
  let previousEnd = -1
  for (const edit of edits) {
    if (edit.start < 0 || edit.end < edit.start || edit.end > length || edit.start < previousEnd) return false
    previousEnd = edit.end
  }
  const transaction = view.state.update({
    changes: edits.map(edit => ({ from: edit.start, to: edit.end, insert: edit.newText })),
    scrollIntoView: true,
    annotations: isolateHistory.of('full'),
  })
  view.dispatch(transaction)
  view.focus()
  return true
}

function previewLinkAtCursor(): boolean {
  if (!view) return false
  const selection = view.state.selection.main
  const link = liveLinkAt(view.state, selection.head) ?? liveLinkAt(view.state, selection.from)
  if (!link) return false
  const coords = view.coordsAtPos(selection.head)
  void linkPreview.requestAt({
    sessionId: props.sessionId, fromId: props.fileId, target: link.target, wiki: link.wiki,
    x: coords?.left ?? 80, y: (coords?.bottom ?? 80) + 4,
  })
  return true
}

function syncDiagrams() {
  if (!view) return
  const previous = new Map(diagrams.value.map(entry => [entry.element, entry]))
  const next = Array.from(view.contentDOM.querySelectorAll<HTMLElement>('.live-diagram')).flatMap(element => {
    const block = diagramTargets.get(element)
    if (!block) return []
    return [previous.get(element) ?? { element, block, key: ++nextTarget }]
  })
  if (next.length !== diagrams.value.length || next.some((entry, index) => entry !== diagrams.value[index])) {
    diagrams.value = next
  }
}

function syncTables() {
  if (!view) return
  const previous = new Map(tables.value.map(entry => [entry.element, entry]))
  const next = Array.from(view.contentDOM.querySelectorAll<HTMLElement>('.live-table')).flatMap(element => {
    const table = tableTargets.get(element)
    if (!table) return []
    return [previous.get(element) ?? { element, table, key: ++nextTarget }]
  })
  if (next.length !== tables.value.length || next.some((entry, index) => entry !== tables.value[index])) tables.value = next
}

function syncQueries() {
  if (!view) return
  const previous = new Map(queries.value.map(entry => [entry.element, entry]))
  const next = Array.from(view.contentDOM.querySelectorAll<HTMLElement>('.live-query')).flatMap(element => {
    const block = queryTargets.get(element)
    if (!block) return []
    return [previous.get(element) ?? { element, block, key: ++nextTarget }]
  })
  if (next.length !== queries.value.length || next.some((entry, index) => entry !== queries.value[index])) {
    queries.value = next
  }
}

function syncWidgets() { syncDiagrams(); syncTables(); syncQueries() }

function sameTable(left: MarkdownTable, right: MarkdownTable) {
  return left.from === right.from && left.to === right.to && left.source === right.source
}

function currentTable(table: MarkdownTable) {
  if (!view || !props.live || view.state.readOnly || table.to > view.state.doc.length || view.state.sliceDoc(table.from, table.to) !== table.source) return
  return view.state.field(liveBlocks, false)?.tables.find(candidate => sameTable(table, candidate))
}

function tableAt(from: number) { return view?.state.field(liveBlocks, false)?.tables.find(table => table.from === from) }

function setPending(cell: PendingTableCell | undefined) {
  pending.value = cell
  const original = cell?.table.rows[cell.row]?.[cell.column]?.raw
  emit('pending', props.tabKey, cell && (cell.value !== original || cell.error) ? cell : undefined)
}

function editPending(value: string) {
  if (pending.value) setPending({ ...pending.value, value, error: undefined })
}

function composePending(composing: boolean) {
  if (pending.value) setPending({ ...pending.value, composing })
}

async function focusCell(from: number, position: TablePosition) {
  const owner = view
  if (!owner) return
  syncTables()
  await nextTick()
  if (view !== owner) return
  const target = tables.value.find(entry => entry.table.from === from)
  const cell = target?.element.querySelector<HTMLElement>(`[data-row="${position.row}"][data-column="${position.column}"]`)
  if (cell?.isConnected) {
    cell.focus()
    owner.requestMeasure()
  } else owner.focus()
}

function applyTableEdit(table: MarkdownTable, edit: TableEdit) {
  if (!view || !currentTable(table)) return false
  if (view.state.sliceDoc(edit.from, edit.to) !== edit.insert) {
    view.dispatch({ changes: { from: edit.from, to: edit.to, insert: edit.insert }, annotations: isolateHistory.of('full') })
  }
  syncTables()
  return true
}

function beginCell(table: MarkdownTable, row: number, column: number) {
  const current = currentTable(table)
  const cell = current?.rows[row]?.[column]
  if (!current || !cell) return
  setPending({ table: current, row, column, value: cell.raw, composing: false })
  void focusCell(current.from, { row, column })
}

function commitTableCell(step = 0, focus = false): boolean {
  const cell = pending.value
  if (!cell) return true
  if (cell.composing) return false
  const table = currentTable(cell.table)
  const edit = table && editTableCell(table, cell.row, cell.column, cell.value)
  if (!table || !edit) {
    setPending({ ...cell, error: table ? 'Значение нельзя сохранить в одной ячейке Markdown. Исправьте текст или отмените правку.' :
      'Таблица изменилась. Скопируйте введённый текст или отмените правку.' })
    return false
  }
  setPending(undefined)
  if (!applyTableEdit(table, edit)) {
    setPending({ ...cell, error: 'Таблица изменилась. Правка сохранена в поле ввода.' })
    return false
  }
  if (step) {
    const width = table.alignment.length
    const index = cell.row * width + cell.column + step
    const next = tableAt(table.from)
    if (next && index >= 0 && index < table.rows.length * width) beginCell(next, Math.floor(index / width), index % width)
    else void focusCell(table.from, cell)
  } else if (focus) void focusCell(table.from, cell)
  return true
}

function cancelCell(focus = true) {
  const cell = pending.value
  setPending(undefined)
  if (cell && focus) void focusCell(cell.table.from, cell)
}

function prepareTableAction(entry: TableTarget) {
  if (!view || !view.contentDOM.contains(entry.element) || !currentTable(entry.table)) return
  const old = pending.value
  const length = view.state.doc.length
  if (!commitTableCell()) return
  const shift = old && old.table.from < entry.table.from ? view.state.doc.length - length : 0
  return tableAt(entry.table.from + shift)
}

function openCell(entry: TableTarget, row: number, column: number) {
  const target = prepareTableAction(entry)
  if (target) beginCell(target, row, column)
}

function finishCell(entry: TableTarget, step: number, focus: boolean) {
  if (pending.value && sameTable(pending.value.table, entry.table)) commitTableCell(step, focus)
}

function tableAction(entry: TableTarget, command: TableCommand, row: number, column: number) {
  const table = prepareTableAction(entry)
  if (!table) return
  const edit = changeTable(table, command, row, column)
  if (!edit || !applyTableEdit(table, edit)) {
    emit('message', 'Действие нельзя выполнить для текущей таблицы.')
    return
  }
  void focusCell(table.from, edit.position)
}

function editTableSource(entry: TableTarget, row: number, column: number) {
  const table = prepareTableAction(entry)
  const cell = table?.rows[row]?.[column]
  if (!view || !table || !cell) return
  const anchor = cell.from === table.from ? Math.min(table.to - 1, cell.from + 1) : cell.from
  view.dispatch({ selection: { anchor }, scrollIntoView: true })
  view.focus()
}

function tableHistory(entry: TableTarget, repeat: boolean, row: number, column: number) {
  const current = prepareTableAction(entry)
  if (!view || !current) return
  if (!(repeat ? redo(view) : undo(view))) return
  const table = tableAt(current.from)
  if (table) void focusCell(table.from, { row: Math.min(row, table.rows.length - 1), column: Math.min(column, table.alignment.length - 1) })
  else view.focus()
}

function createTable() {
  if (!view || view.state.readOnly || !props.live || !commitTableCell()) return
  if (view.state.selection.ranges.length !== 1) {
    emit('message', 'Вставка таблицы доступна только при одном диапазоне выделения.')
    return
  }
  const properties = view.state.field(liveProperties, false)
  const change = insertTable(view.state, properties?.closed ? properties.to : 0)
  if (!change) { emit('message', 'Не удалось определить место вставки таблицы.'); return }
  const transaction = view.state.update({ changes: { from: change.from, to: change.to, insert: change.insert },
    selection: { anchor: change.from + change.insert.length }, scrollIntoView: true, annotations: isolateHistory.of('full') })
  if (!transaction.state.field(liveBlocks, false)?.tables.some(table => table.from === change.tableFrom)) {
    emit('message', 'В этом месте таблица не распознаётся. Завершите текущий блок Markdown.')
    return
  }
  view.dispatch(transaction)
  void focusCell(change.tableFrom, { row: 0, column: 0 })
}

function editDiagram(entry: DiagramTarget, line: number) {
  if (!view || !props.live || !view.contentDOM.contains(entry.element)) return
  const block = diagramTargets.get(entry.element)
  if (!block || !view.state.field(liveBlocks, false)?.diagrams.some(candidate =>
    candidate.from === block.from && candidate.to === block.to && candidate.source === block.source && candidate.engine === block.engine)) return
  const first = view.state.doc.lineAt(block.from).number
  const last = view.state.doc.lineAt(block.to).number
  reveal(Math.min(last, Math.max(first, line)))
}

function editQuery(entry: QueryTarget, line: number) {
  if (!view || !props.live || !view.contentDOM.contains(entry.element)) return
  const block = queryTargets.get(entry.element)
  if (!block || !view.state.field(liveBlocks, false)?.queries.some(candidate =>
    candidate.from === block.from && candidate.to === block.to && candidate.source === block.source &&
    candidate.blockText === block.blockText)) return
  const first = view.state.doc.lineAt(block.from).number
  const last = view.state.doc.lineAt(block.to).number
  reveal(Math.min(last, Math.max(first, line)))
}

function openQueryRow(row: BaseRow) {
  if (!row.fileId) return
  const node: vault.Node = {
    id: row.fileId,
    name: row.title || row.path.split('/').at(-1) || row.path,
    path: row.path,
    kind: 'note',
    readOnly: false,
  }
  emit('openResource', node, 0)
}

function configurePreview(editor: EditorView, preservePosition: boolean) {
  const extension = props.live && !editor.state.readOnly ? livePreview : sourcePresentation
  if (livePreviewMode.get(editor.state) === extension) return
  const effects = [livePreviewMode.reconfigure(extension)]
  if (preservePosition) effects.push(editor.scrollSnapshot())
  editor.dispatch({ effects })
}

onMounted(() => {
  if (!root.value) return
  view = new EditorView({
    state: props.state,
    parent: root.value,
    dispatchTransactions(transactions, editor) {
      const cell = pending.value
      let from = cell?.table.from ?? 0
      let to = cell?.table.to ?? 0
      for (const transaction of transactions) {
        from = transaction.changes.mapPos(from, 1)
        to = transaction.changes.mapPos(to, -1)
      }
      editor.update(transactions)
      if (cell && transactions.some(transaction => transaction.docChanged)) {
        const table = tableAt(from)
        if (table && table.to === to && table.source === cell.table.source) setPending({ ...cell, table })
        else setPending({ ...cell, error: 'Таблица изменилась. Скопируйте введённый текст или отмените правку.' })
      }
      const changed = transactions.some(transaction => transaction.docChanged)
      emit('update', props.tabKey, editor.state, changed, changed
        ? transactions.filter(transaction => transaction.docChanged).map(transaction => transaction.changes)
        : undefined)
      updateSlashMenu(editor.state)
    },
  })
  const editor = view
  editor.dom.addEventListener('atlas-live-link', followLink)
  configurePreview(editor, false)
  observer = new MutationObserver(syncWidgets)
  observer.observe(editor.contentDOM, { childList: true, subtree: true })
  syncWidgets()
  // Focusing through CodeMirror commits the restored state's selection to the
  // DOM before input can arrive, including after a draft restore.
  editor.focus()
  editor.requestMeasure({
    read: () => props.scroll,
    write: position => { editor.scrollDOM.scrollTop = position },
  })
})

watch([() => props.state, () => props.live], ([next]) => {
  if (!view) return
  if (view.state !== next) {
    const scroll = view.scrollDOM.scrollTop
    view.setState(next)
    view.scrollDOM.scrollTop = scroll
  }
  configurePreview(view, true)
  syncWidgets()
  updateSlashMenu(view.state)
})

onBeforeUnmount(() => {
  observer?.disconnect()
  slashMenu.value = undefined
  tocPrompt.value = undefined
  if (!view) return
  if (pending.value) commitTableCell()
  emit('position', props.tabKey, view.scrollDOM.scrollTop)
  view.dom.removeEventListener('atlas-live-link', followLink)
  view.destroy()
  view = undefined
})

function followLink(event: Event) {
  if (!props.live || !(event instanceof CustomEvent)) return
  const detail: unknown = event.detail
  if (typeof detail !== 'object' || detail === null || !('target' in detail) || !('wiki' in detail)) return
  if (typeof detail.target === 'string' && typeof detail.wiki === 'boolean') emit('link', detail.target, detail.wiki)
}

function clipboardFiles(event: ClipboardEvent): File[] {
  const files = Array.from(event.clipboardData?.files ?? [])
  if (files.length) return files
  return Array.from(event.clipboardData?.items ?? []).flatMap(item => item.kind === 'file' ? [item.getAsFile()].filter((file): file is File => !!file) : [])
}

function paste(event: ClipboardEvent) {
  if (props.state.readOnly || pending.value || !props.attachments) return
  const files = clipboardFiles(event)
  if (!files.length) return
  // Stop CodeMirror's own paste handler from inserting the clipboard's text
  // representation before the image attachment replaces the selection.
  event.preventDefault()
  event.stopPropagation()
  const selection = view?.state.selection.main ?? props.state.selection.main
  emit('pasteFiles', files, { from: selection.from, to: selection.to })
}

function hasExternalFiles(event: DragEvent) {
  const transfer = event.dataTransfer
  if (!transfer) return false
  if (transfer.files?.length) return true
  return Array.from(transfer.types ?? []).some(type => type.toLowerCase() === 'files')
}

function canAcceptFiles() {
  return !!props.attachments && !props.state.readOnly && !view?.state.readOnly && !pending.value
}

function dragOver(event: DragEvent) {
  if (!hasExternalFiles(event)) return
  event.preventDefault()
  if (event.dataTransfer) event.dataTransfer.dropEffect = canAcceptFiles() ? 'copy' : 'none'
}

function dropFiles(event: DragEvent) {
  if (!hasExternalFiles(event)) return
  event.preventDefault()
  if (!view || !canAcceptFiles()) return
  const files = Array.from(event.dataTransfer?.files ?? [])
  if (!files.length) return
  const position = view.posAtCoords({ x: event.clientX, y: event.clientY }, false)
  if (position === null || position === undefined) return
  emit('dropFiles', files, position)
}

function insert(link: string) {
  return insertLinks([link])
}

function insertLinks(links: string[], placement?: number | { from: number; to: number }) {
  if (!view || view.state.readOnly || !commitTableCell() || !links.length) return false
  if (view.state.selection.ranges.length !== 1) {
    emit('message', 'Команда вставки вложения доступна только при одном диапазоне выделения.')
    return false
  }
  const length = view.state.doc.length
  const clamp = (value: number) => Math.max(0, Math.min(length, Math.trunc(Number.isFinite(value) ? value : 0)))
  let from = view.state.selection.main.from
  let to = view.state.selection.main.to
  if (typeof placement === 'number') {
    from = to = clamp(placement)
  } else if (placement) {
    from = clamp(placement.from)
    to = clamp(placement.to)
    if (from > to) [from, to] = [to, from]
  }
  const insert = links.join('\n')
  const transaction = view.state.update({
    changes: { from, to, insert },
    selection: { anchor: from + insert.length },
    scrollIntoView: true,
    annotations: isolateHistory.of('full'),
  })
  view.dispatch(transaction)
  view.focus()
  return true
}

function reveal(line: number) {
  if (!view || !commitTableCell()) return
  const target = view.state.doc.line(Math.min(view.state.doc.lines, Math.max(1, line)))
  view.dispatch({ selection: { anchor: target.from }, effects: EditorView.scrollIntoView(target.from, { y: 'center' }) })
  view.focus()
}

function revealRange(line: number, column: number, text: string) {
  if (!view || !commitTableCell() || line < 1 || line > view.state.doc.lines) return false
  const target = view.state.doc.line(line)
  const start = target.from + Array.from(target.text).slice(0, column - 1).join('').length
  if (view.state.doc.sliceString(start, start + text.length) !== text) return false
  view.dispatch({ selection: { anchor: start, head: start + text.length }, effects: EditorView.scrollIntoView(start, { y: 'center' }) })
  view.focus()
  return true
}

function heading(fragment: string) {
  const state = view?.state
  if (!state || !props.live) return
  const title = slug(fragment)
  const tree = ensureSyntaxTree(state, state.doc.length, 30)
  if (!title || !tree) return
  let found = 0
  tree.iterate({
    enter(ref) {
      if (found) return false
      if (!/^(?:ATX|Setext)Heading[1-6]$/u.test(ref.name)) return
      const line = state.doc.lineAt(ref.from)
      const label = state.sliceDoc(ref.from, line.to).replace(/^#{1,6}\s+|\s+#+$/g, '')
      if (slug(label) === title) found = line.number
      return false
    },
  })
  if (found) reveal(found)
}

defineExpose({
  insert, insertLinks, reveal, revealRange, heading, createTable, commitTableCell,
  focus: () => view?.focus(),
  scrollTo: (top: number) => { if (view) view.scrollDOM.scrollTop = Math.max(0, top) },
  previewLinkAtCursor,
  updateTableOfContents: () => replaceTableOfContents(false),
  replaceTextRange,
  applyTextEdits,
})
</script>

<template>
  <div
    class="source-editor" @paste.capture="paste" @dragover="dragOver" @drop="dropFiles"
    @mouseover="hoverLink" @mouseout="leaveLink" @keydown.capture="slashKeydown"
    @scroll.capture.passive="emit('position', tabKey, view?.scrollDOM.scrollTop ?? 0)"
  >
    <div v-if="detachedInput && pending" class="table-edit-error" role="alert">
      <p>{{ pending.error || 'Ячейка сейчас недоступна. Введённый текст сохранён.' }}</p>
      <textarea aria-label="Неподтверждённый текст ячейки" :value="pending.value" @input="editPending(($event.target as HTMLTextAreaElement).value)" />
      <button class="button" @click="cancelCell(false)">Отменить правку ячейки</button>
    </div>
    <div ref="root" class="source-editor-content" />
    <div
      v-if="slashMenu" class="slash-menu" role="listbox" aria-label="Вставка Markdown"
      :style="{ left: slashMenu.x + 'px', top: slashMenu.y + 'px' }"
    >
      <button
        v-for="(command, index) in filterInsertCommands(slashMenu.query)" :key="command.id"
        type="button" role="option" class="slash-menu-item"
        :aria-selected="index === slashMenu.index" :class="{ 'slash-menu-selected': index === slashMenu.index }"
        @mousedown.prevent="chooseInsert(command.id)"
      >{{ command.title }}</button>
    </div>
  </div>
  <dialog
    v-if="tocPrompt" ref="tocDialog" class="dialog toc-confirm" aria-labelledby="toc-confirm-title"
    @cancel.prevent="closeTocPrompt"
  >
    <form @submit.prevent="confirmTocPrompt">
      <h2 id="toc-confirm-title">Оглавление изменено вручную</h2>
      <p>Границы блока целы, но содержимое отличается от сгенерированного. Сравните варианты перед заменой.</p>
      <div class="toc-diff">
        <div><h3>Сейчас в заметке</h3><pre>{{ tocPrompt.oldText }}</pre></div>
        <div><h3>Новое оглавление</h3><pre>{{ tocPrompt.newText }}</pre></div>
      </div>
      <div class="dialog-actions">
        <button type="button" class="button" @click="closeTocPrompt">Отмена</button>
        <button type="submit" class="button primary">Заменить оглавление</button>
      </div>
    </form>
  </dialog>
  <Teleport v-for="entry in tables" :key="entry.key" :to="entry.element">
    <TableGrid
      :table="entry.table" :editing="pending && sameTable(pending.table, entry.table) ? pending : undefined"
      @start="(row, column) => openCell(entry, row, column)" @input="editPending" @compose="composePending"
      @finish="(step, focus) => finishCell(entry, step, focus)" @cancel="cancelCell()"
      @command="(command, row, column) => tableAction(entry, command, row, column)"
      @source="(row, column) => editTableSource(entry, row, column)"
      @history="(repeat, row, column) => tableHistory(entry, repeat, row, column)"
    />
  </Teleport>
  <Teleport v-for="entry in diagrams" :key="entry.key" :to="entry.element">
    <VisualPreview
      compact :engine="entry.block.engine" :label="entry.block.engine === 'mermaid' ? 'Mermaid' : 'PlantUML'" :source="entry.block.source"
      :first-line="entry.block.firstLine" :session-id="sessionId" :file-id="fileId"
      :revision="revision" :dirty="dirty" :edit-seq="editSeq" :epoch="epoch" :diagram-cache="diagramCache"
      @source="line => editDiagram(entry, line)" @resize="view?.requestMeasure()" @settings="emit('settings')"
    />
  </Teleport>
  <Teleport v-for="entry in queries" :key="'query-' + entry.key" :to="entry.element">
    <AtlasQueryBlock
      :session-id="sessionId" :query="entry.block.source" :first-line="entry.block.firstLine"
      :from="entry.block.from" :to="entry.block.to" :block-text="entry.block.blockText" :tab-key="tabKey"
      :read-only="readOnly || state.readOnly" :allow-cell-edit="allowCellEdit !== false" :epoch="epoch" :live="true"
      @open="openQueryRow" @source="line => editQuery(entry, line)"
    />
  </Teleport>
</template>
