<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'
import { useWorkspace } from '../workspace/store'
import { historyWarningMessage } from '../history/warning'
import { useGit } from '../git/store'
import {
  addMonth, canEditCell, editableKind, errorDescription, formatGroupLabel, formatTotalLabel, isErrorValue,
  monthDays, monthLabel, scalarText, validateCellValue, valueText, validMonth, type BaseCalendarDay,
  type BaseColumn, type BaseDefinition, type BaseGroup, type BasePageResponse, type BaseRow, type BaseValue,
} from './format'

const props = defineProps<{
  sessionId: string
  query?: string
  definition?: BaseDefinition
  epoch?: number
  firstLine?: number
  allowEdit?: boolean
}>()
const emit = defineEmits<{
  open: [row: BaseRow]
  saved: [detail: { path: string; key: string }]
}>()

interface LoadError { message: string; code: string; retryable: boolean }
interface EditingCell {
  path: string
  fileId: string
  revision: string
  key: string
  kind: 'string' | 'number' | 'boolean' | 'date'
  value: string
  operationId: string
  saving: boolean
  checking: boolean
  uncertain: boolean
  error: string
}

const store = useWorkspace()
const git = useGit()
const root = useTemplateRef<HTMLElement>('root')
const cellInput = useTemplateRef<HTMLInputElement>('cellInput')
const page = shallowRef<BasePageResponse>()
const loading = ref(false)
const loadingMore = ref(false)
const refreshing = ref(false)
const error = ref<LoadError>()
const moreError = ref('')
const notice = ref('')
const selectedMonth = ref('')
const editing = ref<EditingCell>()
let lockHeld = false
let observer: IntersectionObserver | undefined
const visible = ref(false)
let generation = 0
let pending: { requestId: string; sessionId: string } | undefined
let lastSaved: { path: string; key: string } | undefined

function cloneDefinition(value: BaseDefinition) {
  return JSON.parse(JSON.stringify(value)) as BaseDefinition
}

const sourceKey = computed(() => props.sessionId + '\u0000' + (props.query ?? '') + '\u0000' + JSON.stringify(props.definition ?? null))

function formatErrorMessage(message: string) {
  if (!props.firstLine) return message
  const match = message.match(/^(.*) \((\d+):(\d+)\)$/s)
  if (!match) return message
  const absoluteLine = props.firstLine + Number(match[2]) - 1
  return `${match[1]} (строка ${absoluteLine}, столбец ${match[3]})`
}

function loadError(reason: unknown): LoadError {
  const code = reason instanceof BridgeError ? reason.code : ''
  const retryable = reason instanceof BridgeError ? reason.retryable : true
  return { message: formatErrorMessage(explanation(reason)), code, retryable }
}

function cancelPendingRequest() {
  if (!pending) return
  const active = pending
  pending = undefined
  void call(() => bindings.CancelOverview({ sessionId: active.sessionId, requestId: active.requestId } as unknown as app.OverviewRequest)).catch(() => {})
}

function requestPayload(requestId: string, extra: { cursor?: string; month?: string } = {}) {
  const payload: Record<string, unknown> = {
    sessionId: props.sessionId, requestId, query: props.query ?? '',
    ...extra,
  }
  if (props.definition) payload.definition = cloneDefinition(props.definition)
  return payload as unknown as app.BasesPageRequest
}

function cancelLoad() {
  cancelPendingRequest()
  generation++
  loading.value = false
  loadingMore.value = false
  refreshing.value = false
  page.value = undefined
  error.value = { message: 'Загрузка отменена.', code: 'CANCELLED', retryable: true }
}

async function loadInitial(keepPage = false) {
  if (!props.sessionId) {
    page.value = undefined
    error.value = { message: 'Сеанс работы с базой закрыт.', code: 'SESSION_CLOSED', retryable: false }
    return
  }
  if (!props.query && !props.definition) {
    page.value = undefined
    error.value = { message: 'В блоке нет запроса Atlas Bases.', code: 'BASES_SYNTAX', retryable: false }
    return
  }
  cancelPendingRequest()
  const ticket = ++generation
  const requestId = crypto.randomUUID()
  const sessionId = props.sessionId
  const source = sourceKey.value
  pending = { requestId, sessionId }
  error.value = undefined
  moreError.value = ''
  loadingMore.value = false
  if (!keepPage) {
    page.value = undefined
    notice.value = ''
  }
  loading.value = true
  refreshing.value = keepPage
  try {
    const response = await call(() => bindings.BasesPage(requestPayload(requestId)))
    if (ticket !== generation || props.sessionId !== sessionId || sourceKey.value !== source) return
    pending = undefined
    page.value = response
    selectedMonth.value = response.calendar?.month ?? ''
    if (lastSaved) {
      const stillVisible = response.rows?.some(row => row.path === lastSaved!.path) ||
        response.groups?.some(group => group.rows.some(row => row.path === lastSaved!.path)) ||
        response.kanban?.some(column => column.rows.some(row => row.path === lastSaved!.path)) ||
        response.calendar?.days.some(day => day.rows.some(row => row.path === lastSaved!.path)) ||
        response.calendar?.noDate.some(item => item.row.path === lastSaved!.path)
      if (!stillVisible) {
        notice.value = `Строка «${lastSaved.path}» больше не соответствует условиям запроса.`
        await nextTick()
        focusFallback()
      }
      lastSaved = undefined
    }
  } catch (reason) {
    if (ticket !== generation || props.sessionId !== sessionId || sourceKey.value !== source) return
    pending = undefined
    page.value = undefined
    error.value = loadError(reason)
  } finally {
    if (ticket === generation) {
      loading.value = false
      refreshing.value = false
    }
  }
}

function tabConflict(path: string): string {
  const target = path.toLowerCase()
  const blockers = store.tabs.filter(tab => tab.path.toLowerCase() === target &&
    (tab.dirty || tab.pendingCell || tab.saving || tab.uncertain || tab.disk || tab.missing))
  if (!blockers.length) return ''
  if (blockers.some(tab => tab.saving)) return 'Целевая заметка сейчас сохраняется. Дождитесь завершения и повторите.'
  return 'В целевой заметке есть несохранённые правки. Сохраните или отмените их, затем повторите изменение свойства.'
}

function findRow(target: BasePageResponse | undefined, path: string): BaseRow | undefined {
  if (!target) return undefined
  const direct = target.rows?.find(row => row.path === path)
  if (direct) return direct
  for (const group of target.groups ?? []) {
    const found = group.rows.find(row => row.path === path)
    if (found) return found
  }
  for (const column of target.kanban ?? []) {
    const found = column.rows.find(row => row.path === path)
    if (found) return found
  }
  for (const day of target.calendar?.days ?? []) {
    const found = day.rows.find(row => row.path === path)
    if (found) return found
  }
  return target.calendar?.noDate.find(item => item.row.path === path)?.row
}

function focusFallback() {
  const container = root.value
  if (!container) return
  const rowButton = container.querySelector<HTMLElement>('.bases-row-open')
  if (rowButton) {
    rowButton.focus()
    return
  }
  container.focus()
}

function restoreCellFocus(path: string, key: string) {
  const container = root.value
  const cell = container
    ? Array.from(container.querySelectorAll<HTMLElement>('.bases-cell.editable'))
      .find(element => element.dataset.rowPath === path && element.dataset.col === key)
    : undefined
  if (cell && !(cell as HTMLButtonElement).disabled) {
    cell.focus()
    return
  }
  focusFallback()
}

function beginCell(row: BaseRow, column: BaseColumn, value: BaseValue) {
  if (!props.allowEdit || props.query === undefined || !canEditCell(column, value, row)) return
  editing.value = {
    path: row.path,
    fileId: row.fileId ?? '',
    revision: row.revision,
    key: column.key,
    kind: editableKind(value),
    value: scalarText(value),
    operationId: crypto.randomUUID(),
    saving: false,
    checking: false,
    uncertain: false,
    error: '',
  }
  void nextTick(() => {
    cellInput.value?.focus()
    cellInput.value?.select()
  })
}

function releaseCellLock() {
  if (!lockHeld || !editing.value) return
  store.unlockCell(editing.value.path)
  lockHeld = false
}

async function closeEditor(focus = true) {
  const current = editing.value
  if (!current || current.saving || current.checking) return
  releaseCellLock()
  editing.value = undefined
  if (focus && current) {
    await nextTick()
    restoreCellFocus(current.path, current.key)
  }
}

function confirmedSaved(receipt: app.SaveReceipt) {
  const current = editing.value
  if (!current) return
  const saved = { path: receipt.path || current.path, key: current.key }
  lastSaved = saved
  releaseCellLock()
  editing.value = undefined
  notice.value = 'Сохранено: ' + saved.path + ' · ' + saved.key
  const warning = historyWarningMessage(receipt.historyWarning)
  if (warning) notice.value += ' · ' + warning
  if (receipt.autoCommit) {
    git.observeAutoCommit(props.sessionId, current.operationId, saved.path, receipt.autoCommit, false)
  }
  emit('saved', saved)
  void store.refreshAfterCellSave(receipt.fileId || current.fileId, saved.path, receipt.revision)
  void nextTick(() => restoreCellFocus(saved.path, saved.key))
}

const validationMessage = computed(() => editing.value ? validateCellValue(editing.value.kind, editing.value.value) : '')

function openEditingSource() {
  const current = editing.value
  if (!current) return
  const row = findRow(page.value, current.path)
  if (row && canOpen(row)) emit('open', row)
}

async function checkOperation() {
  const current = editing.value
  if (!current || current.checking || current.saving) return
  current.checking = true
  current.error = ''
  try {
    const outcome = await call(() => bindings.GetOperation({ sessionId: props.sessionId, operationId: current.operationId } as unknown as app.OperationRequest))
    if (editing.value !== current) return
    if (outcome.status === 'saved' && outcome.receipt) {
      confirmedSaved(outcome.receipt)
      return
    }
    if (outcome.status === 'uncertain') {
      current.uncertain = true
      current.error = 'Результат записи пока не подтверждён. Повторите проверку после сверки, не записывая значение заново.'
      return
    }
    current.uncertain = false
    current.operationId = crypto.randomUUID()
    releaseCellLock()
    current.error = outcome.status === 'failed'
      ? 'Запись не выполнена. Исправьте значение или повторите сохранение.'
      : 'Запись не найдена. Значение не изменено; можно повторить сохранение.'
  } catch (reason) {
    if (editing.value !== current) return
    current.uncertain = true
    current.error = 'Не удалось проверить результат: ' + explanation(reason)
  } finally {
    if (editing.value === current) current.checking = false
  }
}

async function attemptSave() {
  const current = editing.value
  if (!current || current.saving || current.checking) return
  if (current.uncertain) {
    await checkOperation()
    return
  }
  const invalid = validateCellValue(current.kind, current.value)
  if (invalid) {
    current.error = invalid
    return
  }
  if (tabConflict(current.path)) {
    current.error = tabConflict(current.path)
    return
  }
  if (!lockHeld) {
    if (!store.lockCell(current.path)) {
      current.error = 'Свойство этой заметки уже сохраняется. Дождитесь завершения операции.'
      return
    }
    lockHeld = true
  }
  current.saving = true
  current.error = ''
  const operationID = current.operationId
  try {
    const receipt = await call(() => bindings.SaveBasesCell({
      sessionId: props.sessionId,
      operationId: operationID,
      query: props.query ?? '',
      fileId: current.fileId,
      expectedRevision: current.revision,
      key: current.key,
      kind: current.kind,
      value: current.value,
      auto: false,
    } as unknown as app.BasesCellRequest))
    if (editing.value !== current) return
    current.saving = false
    confirmedSaved(receipt)
  } catch (reason) {
    if (editing.value !== current) return
    current.saving = false
    const code = reason instanceof BridgeError ? reason.code : ''
    if (code === 'SAVE_UNCERTAIN' || code === 'BRIDGE_UNAVAILABLE') {
      current.uncertain = true
      current.error = code === 'SAVE_UNCERTAIN'
        ? 'Ответ о сохранении потерян. Проверьте результат перед повтором.'
        : 'Связь с приложением прервалась. Проверьте, сохранилось ли значение.'
      await checkOperation()
      return
    }
    // A definite failure did not publish a write. Release the path and use a
    // fresh operation ID for the next explicit confirmation.
    current.operationId = crypto.randomUUID()
    releaseCellLock()
    current.error = explanation(reason)
    if (['REVISION_CONFLICT', 'NODE_BUSY', 'FILE_MISSING'].includes(code)) {
      await loadInitial(true)
      const fresh = findRow(page.value, current.path)
      if (fresh) {
        current.revision = fresh.revision
        current.fileId = fresh.fileId ?? ''
        current.error = explanation(reason) + ' Данные строки обновлены — подтвердите сохранение ещё раз.'
      } else {
        current.error = explanation(reason) + ' Строка больше не найдена в текущей выборке.'
      }
    }
  }
}

function cancelEditor() {
  const current = editing.value
  if (!current || current.saving || current.checking) return
  void closeEditor(true)
}

async function loadMore(cursor: string | undefined) {
  if (!cursor || !page.value || loading.value || loadingMore.value) return
  cancelPendingRequest()
  const ticket = generation
  const requestId = crypto.randomUUID()
  const sessionId = props.sessionId
  const source = sourceKey.value
  pending = { requestId, sessionId }
  loadingMore.value = true
  moreError.value = ''
  try {
    const response = await call(() => bindings.BasesPage(requestPayload(requestId, { cursor })))
    if (pending?.requestId === requestId) pending = undefined
    if (ticket !== generation || !page.value || props.sessionId !== sessionId || sourceKey.value !== source) return
    applyMore(response)
  } catch (reason) {
    if (pending?.requestId === requestId) pending = undefined
    if (ticket !== generation || !page.value) return
    if (reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      notice.value = 'Индекс изменился. Представление обновлено с первой страницы.'
      await loadInitial(true)
      return
    }
    moreError.value = formatErrorMessage(explanation(reason))
  } finally {
    if (ticket === generation) loadingMore.value = false
  }
}

function mergeGroups(oldGroups: BaseGroup[], incoming: BaseGroup[]) {
  const merged = oldGroups.map(group => ({ ...group, rows: [...group.rows], totals: [...(group.totals ?? [])] }))
  for (const next of incoming) {
    const existing = merged.find(group => group.key === next.key)
    if (existing) {
      existing.rows.push(...next.rows)
      existing.count = next.count
      existing.totals = [...(next.totals ?? [])]
      existing.hasMore = next.hasMore ?? false
      existing.nextOffset = next.nextOffset ?? 0
    } else {
      merged.push({ ...next, rows: [...next.rows], totals: [...(next.totals ?? [])] })
    }
  }
  return merged
}

function mergeCalendarDays(oldDays: BaseCalendarDay[], incoming: BaseCalendarDay[]) {
  const merged = oldDays.map(day => ({ ...day, rows: [...day.rows] }))
  for (const next of incoming) {
    const existing = merged.find(day => day.date === next.date)
    if (existing) existing.rows.push(...next.rows)
    else merged.push({ ...next, rows: [...next.rows] })
  }
  return merged
}

function applyMore(response: BasePageResponse) {
  const current = page.value
  if (!current) return
  const kind = response.cursorKind ?? ''
  if (kind === 'kanban' && response.kanban?.length === 1) {
    const nextColumn = response.kanban[0]
    const columns = (current.kanban ?? []).map(column => {
      if (column.key !== nextColumn.key) return column
      return {
        ...column,
        rows: [...column.rows, ...nextColumn.rows],
        count: nextColumn.count,
        hasMore: nextColumn.hasMore ?? false,
        nextOffset: nextColumn.nextOffset ?? 0,
        nextCursor: nextColumn.nextCursor,
      }
    })
    page.value = { ...current, kanban: columns, partial: current.partial || response.partial, generation: response.generation }
    return
  }
  if (kind === 'month' && response.calendar && current.calendar) {
    const nextCalendar = response.calendar
    page.value = {
      ...current,
      calendar: {
        ...current.calendar,
        month: nextCalendar.month || current.calendar.month,
        days: mergeCalendarDays(current.calendar.days, nextCalendar.days),
        monthCount: nextCalendar.monthCount,
        hasMore: nextCalendar.hasMore ?? false,
        nextOffset: nextCalendar.nextOffset ?? 0,
        nextCursor: nextCalendar.nextCursor,
      },
      partial: current.partial || response.partial,
      generation: response.generation,
    }
    return
  }
  if (kind === 'nodate' && response.calendar && current.calendar) {
    const nextCalendar = response.calendar
    page.value = {
      ...current,
      calendar: {
        ...current.calendar,
        noDate: [...current.calendar.noDate, ...nextCalendar.noDate],
        noDateCount: nextCalendar.noDateCount,
        noDateHasMore: nextCalendar.noDateHasMore ?? false,
        noDateNextOffset: nextCalendar.noDateNextOffset ?? 0,
        noDateNextCursor: nextCalendar.noDateNextCursor,
      },
      partial: current.partial || response.partial,
      generation: response.generation,
    }
    return
  }
  if (current.view.type === 'TABLE' && (current.groups?.length ?? 0) > 0) {
    page.value = {
      ...current,
      groups: mergeGroups(current.groups ?? [], response.groups ?? []),
      totals: response.totals?.length ? response.totals : current.totals,
      totalRows: response.totalRows,
      hasMore: response.hasMore ?? false,
      nextOffset: response.nextOffset ?? 0,
      nextCursor: response.nextCursor,
      diagnostics: response.diagnostics,
      issueCount: response.issueCount,
      columns: response.columns,
      partial: current.partial || response.partial,
      generation: response.generation,
    }
    return
  }
  page.value = {
    ...current,
    rows: [...(current.rows ?? []), ...(response.rows ?? [])],
    totals: response.totals?.length ? response.totals : current.totals,
    totalRows: response.totalRows,
    hasMore: response.hasMore ?? false,
    nextOffset: response.nextOffset ?? 0,
    nextCursor: response.nextCursor,
    diagnostics: response.diagnostics,
    issueCount: response.issueCount,
    columns: response.columns,
    partial: current.partial || response.partial,
    generation: response.generation,
  }
}

async function navigateMonth(delta: number) {
  if (!page.value?.calendar || loading.value || loadingMore.value) return
  const target = addMonth(selectedMonth.value, delta)
  if (!validMonth(target)) return
  cancelPendingRequest()
  const ticket = ++generation
  const requestId = crypto.randomUUID()
  const sessionId = props.sessionId
  const source = sourceKey.value
  pending = { requestId, sessionId }
  loading.value = true
  loadingMore.value = false
  error.value = undefined
  moreError.value = ''
  page.value = undefined
  try {
    const response = await call(() => bindings.BasesPage(requestPayload(requestId, { month: target })))
    if (ticket !== generation || props.sessionId !== sessionId || sourceKey.value !== source) return
    pending = undefined
    page.value = response
    selectedMonth.value = response.calendar?.month || target
  } catch (reason) {
    if (ticket !== generation || props.sessionId !== sessionId || sourceKey.value !== source) return
    pending = undefined
    error.value = loadError(reason)
  } finally {
    if (ticket === generation) loading.value = false
  }
}

function retry() {
  void loadInitial(false)
}

function rowKey(row: BaseRow) {
  return row.path
}

function cellClass(value: BaseValue | undefined) {
  return ['bases-cell-value', value?.kind ? `kind-${value.kind}` : 'kind-null', isErrorValue(value) ? 'is-error' : ''].join(' ').trim()
}

function canOpen(row: BaseRow) {
  return !!row.fileId
}

function openRow(row: BaseRow) {
  if (canOpen(row)) emit('open', row)
}

function daysWithRows(date: string) {
  return page.value?.calendar?.days.find(day => day.date === date)?.rows ?? []
}

const diagnosticsOpen = ref(false)
const calendarMonthDays = computed(() => monthDays(selectedMonth.value))
const weekdays = ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс']

function resetForSource() {
  cancelPendingRequest()
  generation++
  if (editing.value) {
    releaseCellLock()
    editing.value = undefined
  }
  page.value = undefined
  error.value = undefined
  moreError.value = ''
  notice.value = ''
  loading.value = false
  loadingMore.value = false
  refreshing.value = false
  selectedMonth.value = ''
  lastSaved = undefined
}

watch([sourceKey, () => props.epoch ?? 0], ([key, epoch], [oldKey, oldEpoch]) => {
  const sourceChanged = key !== oldKey
  if (sourceChanged) {
    resetForSource()
    if (visible.value) void loadInitial(false)
    return
  }
  if (epoch !== oldEpoch && visible.value) void loadInitial(true)
}, { immediate: true, flush: 'post' })

watch(visible, value => {
  if (value && !page.value && !loading.value && !error.value && !editing.value) void loadInitial(false)
})

onMounted(() => {
  if (!root.value || typeof IntersectionObserver === 'undefined') {
    visible.value = true
    return
  }
  observer = new IntersectionObserver(([entry]) => { visible.value = entry.isIntersecting },
    { root: root.value.closest('.preview-scroll, .cm-scroller'), rootMargin: '360px' })
  observer.observe(root.value)
})

onBeforeUnmount(() => {
  observer?.disconnect()
  cancelPendingRequest()
  generation++
  if (editing.value) releaseCellLock()
})

defineExpose({ reload: () => loadInitial(true), cancelLoad })
</script>

<template>
  <div ref="root" class="atlas-bases" tabindex="-1" @keydown.esc="editing && cancelEditor()">
    <div v-if="notice" class="bases-notice" role="status">{{ notice }}</div>
    <div v-if="error" class="bases-error" role="alert">
      <span>{{ error.message }}</span>
      <button type="button" class="button" @click="retry">Повторить</button>
    </div>
    <div v-else-if="loading && !page" class="bases-status" role="status">
      <span>Загрузка представления…</span>
      <button type="button" class="ghost" @click="cancelLoad">Отменить</button>
    </div>
    <template v-else-if="page">
      <div v-if="loading || refreshing" class="bases-status" role="status">
        <span>Обновление представления…</span>
        <button type="button" class="ghost" @click="cancelLoad">Отменить</button>
      </div>
      <div v-if="page.partial" class="bases-partial" role="status">
        Часть данных индекса обновляется или недоступна — результат может быть неполным.
      </div>
      <div v-if="page.issueCount > 0" class="bases-diagnostics" role="status">
        <button type="button" class="link-button" :aria-expanded="diagnosticsOpen" @click="diagnosticsOpen = !diagnosticsOpen">
          Проблемных документов: {{ page.issueCount }}
        </button>
        <ul v-if="diagnosticsOpen" class="bases-diagnostic-list">
          <li v-for="(item, index) in page.diagnostics" :key="index">
            <code>{{ item.path }}</code><template v-if="item.key"> · <code>{{ item.key }}</code></template>
            — {{ item.message || errorDescription(item.code) }}
          </li>
        </ul>
      </div>

      <div v-if="editing" class="bases-cell-editor" role="dialog" aria-modal="false" aria-label="Изменение свойства заметки">
        <h3>Изменение свойства</h3>
        <dl class="bases-editor-target">
          <dt>Файл</dt><dd><code>{{ editing.path }}</code></dd>
          <dt>Свойство</dt><dd><code>{{ editing.key }}</code></dd>
        </dl>
        <label>
          <span>Тип значения</span>
          <select
            v-model="editing.kind" :disabled="editing.saving || editing.checking || editing.uncertain"
            @change="editing.error = ''"
          >
            <option value="string">Строка</option>
            <option value="number">Число</option>
            <option value="boolean">Логическое</option>
            <option value="date">Дата</option>
          </select>
        </label>
        <label>
          <span>Значение</span>
          <input
            ref="cellInput" v-model="editing.value" type="text" autocomplete="off" spellcheck="false"
            :disabled="editing.saving || editing.checking"
            :aria-invalid="(editing.error || validationMessage) ? 'true' : undefined"
            @input="editing.error = ''" @keydown.esc.stop.prevent="cancelEditor"
          >
        </label>
        <p v-if="editing.error || validationMessage" class="bases-cell-error" role="alert">{{ editing.error || validationMessage }}</p>
        <div class="row-actions">
          <button type="button" class="ghost" :disabled="editing.saving || editing.checking" @click="openEditingSource">К источнику</button>
          <button
            v-if="editing.uncertain" type="button" class="button primary"
            :disabled="editing.checking" @click="checkOperation"
          >{{ editing.checking ? 'Проверка…' : 'Проверить сохранение' }}</button>
          <button
            v-else type="button" class="button primary"
            :disabled="editing.saving" @click="attemptSave"
          >{{ editing.saving ? 'Сохранение…' : 'Сохранить' }}</button>
          <button type="button" class="ghost" :disabled="editing.saving || editing.checking" @click="cancelEditor">Отмена</button>
        </div>
      </div>

      <!-- Table and Gallery -->
      <template v-if="page.view.type === 'TABLE' || page.view.type === 'GALLERY'">
        <div v-if="page.view.type === 'TABLE'" class="bases-table-wrap">
          <table class="bases-table">
            <thead>
              <tr>
                <th scope="col">Документ</th>
                <th v-for="column in page.columns" :key="column.key" scope="col">
                  {{ column.label }}
                  <span v-if="column.computed" class="bases-readonly-mark" title="Вычисляемая колонка">ƒ</span>
                </th>
              </tr>
            </thead>
            <tbody v-if="(page.groups?.length ?? 0) > 0">
              <template v-for="group in page.groups" :key="group.key">
                <tr class="bases-group-row">
                  <th :colspan="page.columns.length + 1" scope="colgroup">
                    <span class="bases-group-title">{{ formatGroupLabel(group.value) }}</span>
                    <span class="bases-group-count">{{ group.count }}</span>
                    <span v-for="total in group.totals ?? []" :key="total.func + ':' + (total.key ?? '*')" class="bases-total-chip">
                      {{ formatTotalLabel(total) }} = {{ valueText(total.value) || '—' }}<template v-if="total.partial"> (пропуски: {{ total.skipped ?? 0 }})</template>
                    </span>
                  </th>
                </tr>
                <tr v-for="row in group.rows" :key="rowKey(row)">
                  <th scope="row" class="bases-document-cell">
                    <button type="button" class="bases-row-open link-button" :disabled="!canOpen(row)" @click="openRow(row)">
                      {{ row.title || row.path }}
                    </button>
                    <small>{{ row.path }}</small>
                    <span v-if="row.group" class="bases-card-group">{{ formatGroupLabel(row.group) }}</span>
                  </th>
                  <td v-for="(column, columnIndex) in page.columns" :key="column.key">
                    <button
                      v-if="allowEdit && query !== undefined && canEditCell(column, row.values[columnIndex], row)"
                      type="button" class="bases-cell-value bases-cell editable" :class="cellClass(row.values[columnIndex])"
                      :data-row-path="row.path" :data-col="column.key"
                      :aria-label="`Изменить ${column.label} в ${row.path}`"
                      @click="beginCell(row, column, row.values[columnIndex])"
                    >{{ valueText(row.values[columnIndex]) }}</button>
                    <span v-else class="bases-cell-value" :class="cellClass(row.values[columnIndex])">{{ valueText(row.values[columnIndex]) }}</span>
                  </td>
                </tr>
              </template>
            </tbody>
            <tbody v-else>
              <tr v-for="row in page.rows" :key="rowKey(row)">
                <th scope="row" class="bases-document-cell">
                  <button type="button" class="bases-row-open link-button" :disabled="!canOpen(row)" @click="openRow(row)">
                    {{ row.title || row.path }}
                  </button>
                  <small>{{ row.path }}</small>
                  <span v-if="row.group" class="bases-card-group">{{ formatGroupLabel(row.group) }}</span>
                </th>
                <td v-for="(column, columnIndex) in page.columns" :key="column.key">
                  <button
                    v-if="allowEdit && query !== undefined && canEditCell(column, row.values[columnIndex], row)"
                    type="button" class="bases-cell-value bases-cell editable" :class="cellClass(row.values[columnIndex])"
                    :data-row-path="row.path" :data-col="column.key"
                    :aria-label="`Изменить ${column.label} в ${row.path}`"
                    @click="beginCell(row, column, row.values[columnIndex])"
                  >{{ valueText(row.values[columnIndex]) }}</button>
                  <span v-else class="bases-cell-value" :class="cellClass(row.values[columnIndex])">{{ valueText(row.values[columnIndex]) }}</span>
                </td>
              </tr>
            </tbody>
            <tfoot v-if="(page.totals?.length ?? 0) > 0">
              <tr>
                <th scope="row">Итоги</th>
                <td :colspan="page.columns.length">
                  <span v-for="total in page.totals ?? []" :key="total.func + ':' + (total.key ?? '*')" class="bases-total-chip">
                    {{ formatTotalLabel(total) }} = {{ valueText(total.value) || '—' }}<template v-if="total.partial"> (пропуски: {{ total.skipped ?? 0 }})</template>
                  </span>
                </td>
              </tr>
            </tfoot>
          </table>
        </div>

        <div v-else class="bases-gallery">
          <article v-for="row in page.rows" :key="rowKey(row)" class="bases-card">
            <button type="button" class="bases-row-open link-button" :disabled="!canOpen(row)" @click="openRow(row)">
              {{ row.title || row.path }}
            </button>
            <small class="bases-card-path">{{ row.path }}</small>
            <span v-if="row.group" class="bases-card-group">{{ formatGroupLabel(row.group) }}</span>
            <dl class="bases-card-fields">
              <template v-for="(column, columnIndex) in page.columns" :key="column.key">
                <dt>{{ column.label }}</dt>
                <dd :class="cellClass(row.values[columnIndex])">{{ valueText(row.values[columnIndex]) || '—' }}</dd>
              </template>
            </dl>
          </article>
        </div>
        <div v-if="(page.totals?.length ?? 0) > 4" class="bases-totals-list">
          <span v-for="total in page.totals ?? []" :key="total.func + ':' + (total.key ?? '*')" class="bases-total-chip">
            {{ formatTotalLabel(total) }} = {{ valueText(total.value) || '—' }}
          </span>
        </div>
        <div v-if="(page.rows?.length === 0 && (page.groups?.length ?? 0) === 0) && page.totalRows === 0" class="bases-empty" role="status">
          Ни один документ не соответствует запросу.
        </div>
        <div v-if="moreError" class="bases-more-error" role="alert">
          <span>{{ moreError }}</span>
          <button type="button" class="ghost" @click="loadMore(page.nextCursor)">Повторить</button>
        </div>
        <div v-if="page.hasMore" class="bases-more">
          <button type="button" class="button" :disabled="loadingMore" @click="loadMore(page.nextCursor)">
            {{ loadingMore ? 'Загрузка…' : 'Показать ещё' }}
          </button>
        </div>
      </template>

      <!-- Kanban -->
      <template v-else-if="page.view.type === 'KANBAN'">
        <div class="bases-kanban" role="list" aria-label="Доска Kanban">
          <section v-for="column in page.kanban ?? []" :key="column.key" class="bases-kanban-column" role="listitem">
            <header>
              <h4>{{ column.title || formatGroupLabel(column.value) }}</h4>
              <span class="bases-column-count">{{ column.count }}</span>
            </header>
            <article v-for="row in column.rows" :key="rowKey(row)" class="bases-card">
              <button type="button" class="bases-row-open link-button" :disabled="!canOpen(row)" @click="openRow(row)">
                {{ row.title || row.path }}
              </button>
              <small class="bases-card-path">{{ row.path }}</small>
              <span v-if="row.group" class="bases-card-group">{{ formatGroupLabel(row.group) }}</span>
              <dl class="bases-card-fields">
                <template v-for="(col, columnIndex) in page.columns" :key="col.key">
                  <dt>{{ col.label }}</dt>
                  <dd :class="cellClass(row.values[columnIndex])">{{ valueText(row.values[columnIndex]) || '—' }}</dd>
                </template>
              </dl>
            </article>
            <p v-if="column.rows.length === 0" class="bases-empty-card">Нет карточек</p>
            <div v-if="column.hasMore" class="bases-more">
              <button type="button" class="button" :disabled="loadingMore" :data-column-key="column.key" @click="loadMore(column.nextCursor)">
                {{ loadingMore ? 'Загрузка…' : 'Показать ещё' }}
              </button>
            </div>
          </section>
        </div>
        <div v-if="page.totalRows === 0" class="bases-empty" role="status">Ни один документ не соответствует запросу.</div>
        <div v-if="moreError" class="bases-more-error" role="alert">{{ moreError }}</div>
      </template>

      <!-- Calendar -->
      <template v-else-if="page.view.type === 'CALENDAR' && page.calendar">
        <div class="bases-calendar-toolbar">
          <button type="button" class="ghost" :disabled="loading || loadingMore || !selectedMonth" aria-label="Предыдущий месяц" @click="navigateMonth(-1)">←</button>
          <h4>{{ monthLabel(selectedMonth) }}</h4>
          <button type="button" class="ghost" :disabled="loading || loadingMore || !selectedMonth" aria-label="Следующий месяц" @click="navigateMonth(1)">→</button>
          <span class="bases-column-count">{{ page.calendar.monthCount }}</span>
        </div>
        <div class="bases-calendar-grid" role="grid" :aria-label="monthLabel(selectedMonth)">
          <div v-for="weekday in weekdays" :key="weekday" class="bases-calendar-weekday" role="columnheader">{{ weekday }}</div>
          <template v-for="cell in calendarMonthDays" :key="cell.date">
            <template v-if="cell.leading > 0">
              <div v-for="blank in cell.leading" :key="cell.date + '-blank-' + blank" class="bases-calendar-blank" aria-hidden="true" />
            </template>
            <div class="bases-calendar-day" role="gridcell" :data-date="cell.date">
              <span class="bases-calendar-day-number">{{ cell.day }}</span>
              <article v-for="row in daysWithRows(cell.date)" :key="rowKey(row)" class="bases-card">
                <button type="button" class="bases-row-open link-button" :disabled="!canOpen(row)" @click="openRow(row)">
                  {{ row.title || row.path }}
                </button>
                <small class="bases-card-path">{{ row.path }}</small>
                <span v-if="row.group" class="bases-card-group">{{ formatGroupLabel(row.group) }}</span>
              </article>
            </div>
          </template>
        </div>
        <div v-if="page.calendar.hasMore" class="bases-more">
          <button type="button" class="button" :disabled="loadingMore" @click="loadMore(page.calendar.nextCursor)">
            {{ loadingMore ? 'Загрузка…' : 'Показать ещё в месяце' }}
          </button>
        </div>
        <section class="bases-no-date" aria-label="Без даты">
          <h4>Без даты <span class="bases-column-count">{{ page.calendar.noDateCount }}</span></h4>
          <p v-if="page.calendar.noDate.length === 0" class="bases-empty-card">Нет документов без даты</p>
          <div class="bases-no-date-list">
            <article v-for="item in page.calendar.noDate" :key="item.row.path" class="bases-card">
              <button type="button" class="bases-row-open link-button" :disabled="!canOpen(item.row)" @click="openRow(item.row)">
                {{ item.row.title || item.row.path }}
              </button>
              <small class="bases-card-path">{{ item.row.path }}</small>
              <span v-if="item.invalid" class="bases-invalid-date" role="status">
                Некорректное значение: {{ valueText(item.value) || item.value.code }} ({{ errorDescription(item.reason) }})
              </span>
              <span v-else class="bases-card-group">{{ formatGroupLabel(item.value) }}</span>
            </article>
          </div>
          <div v-if="page.calendar.noDateHasMore" class="bases-more">
            <button type="button" class="button" :disabled="loadingMore" @click="loadMore(page.calendar.noDateNextCursor)">
              {{ loadingMore ? 'Загрузка…' : 'Показать ещё без даты' }}
            </button>
          </div>
        </section>
        <div v-if="(page.totals?.length ?? 0) > 0" class="bases-totals-list" aria-label="Итоги выборки">
          <span v-for="total in page.totals ?? []" :key="total.func + ':' + (total.key ?? '*')" class="bases-total-chip">
            {{ formatTotalLabel(total) }} = {{ valueText(total.value) || '—' }}<template v-if="total.partial"> (пропуски: {{ total.skipped ?? 0 }})</template>
          </span>
        </div>
        <div v-if="moreError" class="bases-more-error" role="alert">{{ moreError }}</div>
      </template>
    </template>
    <div v-else-if="!error && !loading" class="bases-empty" role="status">Представление ещё не загружено.</div>
  </div>
</template>
