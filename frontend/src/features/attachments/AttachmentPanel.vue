<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { BridgeError, explanation } from '../../bridge'
import { isMarkdown } from '../preview/formats'
import { useWorkspace } from '../workspace/store'
import {
  attachmentPage, attachmentScanStatus, cancelAttachmentScan, onAttachmentScan, startAttachmentScan,
  type AttachmentPageItem, type AttachmentScanBuffer, type AttachmentScanStatus, type AttachmentUsageView,
} from './api'

type FilterKind = 'files' | 'unused' | 'missing'
type ScanItem = AttachmentPageItem

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{
  close: []
  openFile: [path: string]
  openUsage: [usage: AttachmentUsageView]
  settings: []
}>()

const store = useWorkspace()
const { tabs } = storeToRefs(store)
const alive = ref(true)
const scanning = ref(false)
const snapshotReady = ref(false)
const snapshotPartial = ref(false)
const skipped = ref<{ path: string; reason: string }[]>([])
const folders = ref<string[]>([])
const errorText = ref('')
const loadError = ref('')
const staleText = ref('')
const pageLoading = ref(false)
const filter = ref<FilterKind>('files')
const status = ref<AttachmentScanStatus>()
const jobId = ref('')
const itemsByKind = reactive<Record<FilterKind, ScanItem[]>>({ files: [], unused: [], missing: [] })
const cursorByKind = reactive<Record<FilterKind, string>>({ files: '', unused: '', missing: '' })
let generation = 0
let pollTimer: ReturnType<typeof setInterval> | undefined
let unsubscribe: (() => void) | undefined
let terminalHandled = ''
let initialised = false

const filters: { id: FilterKind; label: string }[] = [
  { id: 'files', label: 'Файлы' },
  { id: 'unused', label: 'Не используются' },
  { id: 'missing', label: 'Отсутствуют' },
]

const openBuffers = computed<AttachmentScanBuffer[]>(() => tabs.value
  .filter(tab => tab.dirty && !tab.base.readOnly && !tab.missing && isMarkdown(tab.path))
  .map(tab => ({
    tabId: tab.key, fileId: tab.fileId, baseRevision: tab.base.revision, editSeq: tab.editSeq, text: store.text(tab),
  })))
const bufferFingerprint = computed(() => JSON.stringify(openBuffers.value.map(buffer => ({
  tabId: buffer.tabId, fileId: buffer.fileId, baseRevision: buffer.baseRevision, editSeq: buffer.editSeq,
  length: buffer.text.length, head: buffer.text.slice(0, 64), tail: buffer.text.slice(-64),
}))))

const visibleItems = computed(() => itemsByKind[filter.value])
const hasMore = computed(() => cursorByKind[filter.value] !== '')
const canNavigate = computed(() => snapshotReady.value && !scanning.value && !staleText.value && !pageLoading.value)
const partialHint = computed(() => snapshotPartial.value || skipped.value.length > 0)

function kindLabel(item: ScanItem) {
  if (item.type === 'missing') return 'отсутствует'
  if (item.kind === 'image') return 'изображение'
  return 'файл'
}

function reasonLabel(reason: string) {
  switch (reason) {
    case 'access': return 'нет доступа'
    case 'boundary': return 'вне границ базы'
    case 'limit': return 'превышен лимит'
    case 'conflict': return 'файл изменился во время проверки'
    case 'unsupported': return 'формат не поддерживается'
    case 'missing': return 'файл недоступен'
    default: return 'источник недоступен'
  }
}

function shortRevision(revision: string) {
  return revision.replace(/^sha256:/, '').slice(0, 12) || '—'
}

function clearSnapshot() {
  snapshotReady.value = false
  snapshotPartial.value = false
  skipped.value = []
  folders.value = []
  for (const kind of ['files', 'unused', 'missing'] as FilterKind[]) {
    itemsByKind[kind] = []
    cursorByKind[kind] = ''
  }
  loadError.value = ''
  terminalHandled = ''
}

function stopPolling() {
  if (pollTimer !== undefined) clearInterval(pollTimer)
  pollTimer = undefined
}

function startPolling() {
  stopPolling()
  pollTimer = setInterval(() => { void pollStatus() }, 250)
}

async function pollStatus() {
  const sessionId = props.sessionId
  const currentJob = jobId.value
  if (!alive.value || !currentJob) return
  try {
    const next = await attachmentScanStatus(sessionId, currentJob)
    if (!alive.value || sessionId !== props.sessionId || currentJob !== jobId.value) return
    handleStatus(next)
  } catch (reason) {
    if (!alive.value || sessionId !== props.sessionId) return
    if (reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      invalidateSnapshot('Снимок устарел. Запустите проверку снова.')
    }
  }
}

function handleStatus(next: AttachmentScanStatus) {
  if (!alive.value || next.jobId !== jobId.value) return
  if (status.value && next.seq < status.value.seq) return
  status.value = next
  scanning.value = next.running
  if (next.running) {
    startPolling()
    return
  }
  stopPolling()
  const key = `${next.jobId}:${next.state}:${next.available}:${next.stale}`
  if (terminalHandled === key) return
  terminalHandled = key
  if (next.stale) {
    invalidateSnapshot('Файлы или настройки изменились во время проверки. Запустите проверку снова.')
    return
  }
  if (!next.available) {
    snapshotReady.value = false
    if (next.state === 'cancelled') staleText.value = 'Проверка отменена. Запустите её снова.'
    else errorText.value = 'Не удалось выполнить проверку вложений. Повторите попытку.'
    return
  }
  snapshotReady.value = true
  snapshotPartial.value = next.partial
  skipped.value = []
  void loadFilter(filter.value)
}

function invalidateSnapshot(message: string) {
  generation++
  snapshotReady.value = false
  snapshotPartial.value = false
  staleText.value = message
  errorText.value = ''
  loadError.value = ''
  jobId.value = ''
  scanning.value = false
  stopPolling()
  clearSnapshot()
}

async function beginScan() {
  const sessionId = props.sessionId
  if (!sessionId || !alive.value) return
  const gen = ++generation
  stopPolling()
  clearSnapshot()
  errorText.value = ''
  staleText.value = ''
  scanning.value = true
  status.value = undefined
  jobId.value = ''
  const buffers = openBuffers.value
  try {
    const started = await startAttachmentScan(sessionId, buffers)
    if (!alive.value || gen !== generation || sessionId !== props.sessionId) return
    jobId.value = started.jobId
    status.value = started
    scanning.value = started.running
    if (!started.running) handleStatus(started)
    else startPolling()
  } catch (reason) {
    if (!alive.value || gen !== generation || sessionId !== props.sessionId) return
    scanning.value = false
    errorText.value = explanation(reason)
  }
}

async function cancelScan() {
  const sessionId = props.sessionId
  const currentJob = jobId.value
  if (!sessionId || !currentJob || !scanning.value) return
  try {
    await cancelAttachmentScan(sessionId, currentJob)
  } catch (reason) {
    if (alive.value && sessionId === props.sessionId) {
      errorText.value = explanation(reason)
    }
  }
}

async function loadFilter(kind: FilterKind, append = false) {
  const sessionId = props.sessionId
  const currentJob = jobId.value
  if (!sessionId || !currentJob || !snapshotReady.value) return
  const gen = generation
  pageLoading.value = true
  loadError.value = ''
  try {
    const page = await attachmentPage({
      sessionId, jobId: currentJob, kind, cursor: append ? cursorByKind[kind] : '', limit: 50,
    })
    if (!alive.value || gen !== generation || sessionId !== props.sessionId || currentJob !== jobId.value) return
    if (page.stale) {
      invalidateSnapshot('Снимок устарел. Запустите проверку снова.')
      return
    }
    itemsByKind[kind] = append ? [...itemsByKind[kind], ...page.items] : page.items
    cursorByKind[kind] = page.nextCursor
    snapshotPartial.value = page.partial
    skipped.value = page.skipped
    folders.value = page.folders
    if (page.partial) snapshotPartial.value = true
  } catch (reason) {
    if (!alive.value || gen !== generation || sessionId !== props.sessionId) return
    if (reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      invalidateSnapshot('Снимок устарел. Запустите проверку снова.')
      return
    }
    loadError.value = explanation(reason)
  } finally {
    if (alive.value && gen === generation) pageLoading.value = false
  }
}

function selectFilter(kind: FilterKind) {
  if (scanning.value) return
  filter.value = kind
  if (snapshotReady.value) {
    itemsByKind[kind] = []
    cursorByKind[kind] = ''
    void loadFilter(kind)
  }
}

function loadMore() {
  if (pageLoading.value || !snapshotReady.value) return
  void loadFilter(filter.value, true)
}

function openFile(path: string) {
  if (canNavigate.value) emit('openFile', path)
}

function openUsage(usage: AttachmentUsageView) {
  if (canNavigate.value) emit('openUsage', usage)
}

watch(() => props.sessionId, (next, previous) => {
  if (next === previous) return
  generation++
  stopPolling()
  jobId.value = ''
  scanning.value = false
  snapshotReady.value = false
  staleText.value = ''
  errorText.value = ''
  void beginScan()
})

// A changed open buffer invalidates the displayed snapshot instead of
// navigating by stale line coordinates.
watch(bufferFingerprint, () => {
  if (!initialised) return
  if (!snapshotReady.value && !scanning.value && !jobId.value) return
  const oldJob = jobId.value
  const oldSession = props.sessionId
  invalidateSnapshot('Открытые заметки изменились. Запустите проверку снова.')
  if (oldJob) void cancelAttachmentScan(oldSession, oldJob).catch(() => {})
})

onMounted(() => {
  initialised = true
  unsubscribe = onAttachmentScan(event => {
    if (!alive.value || event.sessionId !== props.sessionId) return
    if (!jobId.value || event.jobId !== jobId.value) return
    handleStatus(event.status)
  })
  void beginScan()
})

onBeforeUnmount(() => {
  alive.value = false
  initialised = false
  generation++
  const currentJob = jobId.value
  const sessionId = props.sessionId
  stopPolling()
  unsubscribe?.()
  if (currentJob && scanning.value) {
    void cancelAttachmentScan(sessionId, currentJob).catch(() => {})
  }
})
</script>

<template>
  <section class="attachment-panel" role="region" aria-label="Вложения">
    <div class="section-title">
      <h2>Вложения</h2>
      <div class="row-actions">
        <button type="button" class="ghost" @click="emit('settings')">Настройки вложений</button>
        <button type="button" class="ghost" @click="emit('close')">Закрыть</button>
      </div>
    </div>
    <div class="attachment-panel-toolbar">
      <p v-if="scanning" role="status">
        Проверка вложений… файлов: {{ status?.scannedFiles ?? 0 }}, заметок: {{ status?.scannedNotes ?? 0 }}<template v-if="status?.buffers"> · открытых правок: {{ status.buffers }}</template>
      </p>
      <p v-else-if="!snapshotReady" class="hint">Проверка вложений не выполнена.</p>
      <p v-else class="hint">
        Проверено заметок: {{ status?.scannedNotes ?? 0 }} · файлов: {{ status?.scannedFiles ?? 0 }}<template v-if="status?.buffers"> · открытых правок: {{ status.buffers }}</template>
      </p>
      <button v-if="scanning" type="button" class="button" @click="cancelScan">Отменить проверку</button>
      <button v-else type="button" class="button" @click="beginScan">Проверить снова</button>
    </div>
    <p v-if="folders.length" class="hint attachment-folders">Папки вложений: {{ folders.join(', ') }}.</p>
    <p v-if="staleText" class="message" role="status">
      <span>{{ staleText }}</span>
      <button type="button" class="link-button" @click="beginScan">Повторить</button>
    </p>
    <p v-if="errorText" class="message error" role="alert">
      <span>{{ errorText }}</span>
      <button type="button" class="link-button" @click="beginScan">Повторить</button>
    </p>
    <div v-if="skipped.length" class="attachment-skipped" role="status">
      <p>Проверка неполная: часть источников недоступна, вывод о неиспользуемых вложениях скрыт.</p>
      <ul>
        <li v-for="item in skipped" :key="item.path + item.reason">{{ item.path }} — {{ reasonLabel(item.reason) }}</li>
      </ul>
    </div>
    <div class="attachment-filters" role="tablist" aria-label="Фильтр вложений">
      <button
        v-for="tab in filters" :key="tab.id" type="button" role="tab" class="ghost"
        :aria-selected="filter === tab.id" :disabled="scanning" @click="selectFilter(tab.id)"
      >{{ tab.label }}</button>
    </div>
    <p v-if="loadError" class="message error" role="alert">
      <span>{{ loadError }}</span>
      <button type="button" class="link-button" @click="loadFilter(filter)">Повторить</button>
    </p>
    <p v-if="pageLoading" role="status">Загрузка результатов…</p>
    <p
      v-else-if="snapshotReady && !loadError && !visibleItems.length && !(partialHint && filter === 'unused')"
      class="hint attachment-empty"
    >
      <template v-if="partialHint && filter === 'missing'">Подтверждённых отсутствующих вложений нет; проверка неполная.</template>
      <template v-else-if="filter === 'missing'">Отсутствующих вложений нет.</template>
      <template v-else-if="filter === 'unused'">Неиспользуемых вложений нет.</template>
      <template v-else>Вложений не найдено.</template>
    </p>
    <p v-if="partialHint && filter === 'unused' && !pageLoading" class="hint attachment-partial-unused">
      Проверка неполная — вывод о неиспользуемых вложениях скрыт.
    </p>
    <ul class="attachment-cards">
      <li
        v-for="item in visibleItems" :key="item.type + ':' + item.path"
        class="attachment-card" :data-type="item.type" :data-kind="item.kind"
      >
        <div class="attachment-card-head">
          <button
            v-if="item.type === 'file'" type="button" class="link-button attachment-path-button"
            :disabled="!canNavigate" @click="openFile(item.path)"
          >{{ item.path }}</button>
          <span v-else class="attachment-missing-path">{{ item.path }}</span>
          <span class="attachment-kind">{{ kindLabel(item) }}</span>
          <span v-if="item.ambiguous" class="attachment-ambiguous">неоднозначная цель</span>
        </div>
        <p v-if="item.type === 'missing'" class="hint">Ожидаемый путь отсутствует в базе.</p>
        <p v-if="item.type === 'file' && item.unused" class="hint">Не используется в сохранённых заметках и открытых правках.</p>
        <ul v-if="item.usages.length" class="attachment-usage-list">
          <li v-for="(usage, index) in item.usages" :key="item.path + ':' + index" class="attachment-usage-row">
            <button
              type="button" class="link-button attachment-usage"
              :disabled="!canNavigate" @click="openUsage(usage)"
            >{{ usage.sourcePath }} · строка {{ usage.line }}</button>
            <span class="attachment-usage-meta">
              <span v-if="usage.unsaved">несохранённая версия · изменение {{ usage.editSeq ?? 0 }}</span>
              <span v-else>сохранённая версия</span>
              <span> · версия {{ shortRevision(usage.sourceRevision) }}</span>
            </span>
          </li>
        </ul>
      </li>
    </ul>
    <button v-if="hasMore && !loadError && !pageLoading" type="button" class="button" @click="loadMore">Показать ещё</button>
  </section>
</template>
