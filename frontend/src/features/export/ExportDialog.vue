<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { storeToRefs } from 'pinia'
import { useExport, type NoteExportStart, type SiteExportStart } from './store'
import { useWorkspace } from '../workspace/store'
import PrivacyEditor from './PrivacyEditor.vue'
import type { ExportPlan } from './api'

interface NoteInfo {
  fileId: string
  path: string
  name: string
  dirty: boolean
}

const props = defineProps<{
  sessionId: string
  initialMode: 'note' | 'site'
  note?: NoteInfo
  folderId?: string
  folderPath?: string
  rootId: string
}>()
const emit = defineEmits<{ close: []; save: [] }>()

const store = useExport()
const workspace = useWorkspace()
const { privacy, privacyError, plan, task, result, flowError, planStale, running } = storeToRefs(store)
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const resultPanel = useTemplateRef<HTMLElement>('resultPanel')

let alive = true
let previous: HTMLElement | null = null

const mode = ref<'note' | 'site'>(props.initialMode === 'note' && props.note ? 'note' : 'site')
const format = ref<'html' | 'pdf' | 'print'>('html')
const pendingFormat = ref<'html' | 'pdf' | 'print'>()
const savedForPlan = ref(false)
const exportDiskVersion = ref(false)
const savePending = ref(false)
const choosingDestination = ref(false)
const formError = ref('')
const formMessage = ref('')
const reviewNotice = ref('')
const issueSelection = ref<Record<string, boolean>>({})
let previousPlanId = ''

const lastNote = ref<NoteExportStart>()
const lastSite = ref<SiteExportStart>()

const unsavedPrompt = computed(() => !!pendingFormat.value && !!props.note?.dirty && !savedForPlan.value && !exportDiskVersion.value)
const pendingIssues = computed(() => plan.value?.issues.filter(issue => issue.status === 'pending') ?? [])
const selectedIssueIds = computed(() => pendingIssues.value.filter(issue => issueSelection.value[issue.id]).map(issue => issue.id))

interface ItemOption {
  id: string
  name: string
  path: string
  kind: 'directory' | 'note'
}

function uniqueLoadedItems(kind?: 'directory' | 'note') {
  const map = new Map<string, ItemOption>()
  for (const folder of Object.values(workspace.folders)) {
    for (const item of folder.items) {
      if (item.kind !== 'directory' && item.kind !== 'note') continue
      if (kind && item.kind !== kind) continue
      if (!map.has(item.id)) map.set(item.id, { id: item.id, name: item.name, path: item.path, kind: item.kind })
    }
  }
  return [...map.values()].sort((left, right) => left.path.localeCompare(right.path, 'ru'))
}

const siteFolderOptions = computed<ItemOption[]>(() => {
  const map = new Map(uniqueLoadedItems('directory').map(item => [item.id, item] as const))
  if (props.folderId && props.folderId !== props.rootId && !map.has(props.folderId)) {
    map.set(props.folderId, {
      id: props.folderId, name: props.folderPath ?? 'Текущая папка', path: props.folderPath ?? 'Текущая папка', kind: 'directory',
    })
  }
  return [...map.values()].sort((left, right) => left.path.localeCompare(right.path, 'ru'))
})

const siteScope = ref<'folder' | 'root'>(props.folderId && props.folderId !== props.rootId ? 'folder' : 'root')
const siteFolderId = ref(props.folderId && props.folderId !== props.rootId ? props.folderId : '')
const excludedDirs = ref<string[]>([])
const excludedNotes = ref<string[]>([])
const siteScopeFolderId = computed(() => siteScope.value === 'root' ? props.rootId : siteFolderId.value)

const siteChildItems = computed<ItemOption[]>(() => {
  const folder = workspace.folders[siteScopeFolderId.value]
  const items = folder?.items ?? []
  return items
    .filter(item => item.kind === 'directory' || item.kind === 'note')
    .map(item => ({ id: item.id, name: item.name, path: item.path, kind: item.kind as 'directory' | 'note' }))
    .sort((left, right) => {
      if (left.kind !== right.kind) return left.kind === 'directory' ? -1 : 1
      return left.path.localeCompare(right.path, 'ru')
    })
})

watch(siteFolderOptions, options => {
  if (siteFolderId.value && options.some(option => option.id === siteFolderId.value)) return
  siteFolderId.value = options.find(option => option.id === props.folderId)?.id ?? options[0]?.id ?? ''
}, { immediate: true })

watch(siteScopeFolderId, id => {
  if (!id) return
  if (workspace.folders[id]?.loaded) return
  void workspace.loadFolder(id).catch(() => {})
}, { immediate: true })

watch([siteScope, siteFolderId], () => {
  excludedDirs.value = []
  excludedNotes.value = []
})

watch(() => plan.value?.id, id => {
  issueSelection.value = {}
  if (!id) {
    previousPlanId = ''
    reviewNotice.value = ''
    return
  }
  if (previousPlanId && previousPlanId !== id) {
    reviewNotice.value = 'Состав обновлён — проверьте его перед подтверждением.'
  }
  previousPlanId = id
})

watch(result, async value => {
  if (!value) return
  await nextTick()
  if (alive) resultPanel.value?.focus()
})

function isExcluded(item: ItemOption) {
  return item.kind === 'directory' ? excludedDirs.value.includes(item.id) : excludedNotes.value.includes(item.id)
}

function onIncludeChange(item: ItemOption, event: Event) {
  const included = event.target instanceof HTMLInputElement ? event.target.checked : true
  if (item.kind === 'directory') {
    excludedDirs.value = included ? excludedDirs.value.filter(id => id !== item.id) : [...new Set([...excludedDirs.value, item.id])]
  } else {
    excludedNotes.value = included ? excludedNotes.value.filter(id => id !== item.id) : [...new Set([...excludedNotes.value, item.id])]
  }
}

function formatName(value: string) {
  if (value === 'html') return 'Автономный HTML'
  if (value === 'pdf') return 'PDF'
  if (value === 'print') return 'Печать'
  if (value === 'site') return 'Автономный сайт'
  return value
}

function assetKindName(value: string) {
  if (value === 'image') return 'Изображение'
  if (value === 'svg') return 'SVG'
  if (value === 'mermaid') return 'Mermaid'
  if (value === 'plantuml') return 'PlantUML'
  return value
}

function exclusionLabel(code: string) {
  const labels: Record<string, string> = {
    private: 'Приватная папка', not_selected: 'Вне выбора', external: 'Внешняя ссылка', missing: 'Не найдено',
    ambiguous: 'Неоднозначно', missing_anchor: 'Нет раздела', blocked: 'Заблокировано', unsupported: 'Не поддерживается',
    unsafe: 'Небезопасно',
  }
  return labels[code] ?? code
}

function confirmLabel(value: ExportPlan) {
  if (value.format === 'html') return 'Сохранить HTML'
  if (value.format === 'pdf') return 'Сохранить PDF'
  if (value.format === 'print') return 'Открыть диалог печати'
  return 'Собрать сайт'
}

function phaseText(value?: string) {
  const labels: Record<string, string> = {
    queued: 'Ожидание', scan: 'Проверка состава', build: 'Подготовка материалов', validate: 'Сверка плана',
    write: 'Запись результата', pdf: 'Создание PDF', print: 'Передача в диалог печати', done: 'Готово',
  }
  return value ? labels[value] ?? value : 'Подготовка…'
}

const resultTitle = computed(() => {
  const value = result.value
  if (!value) return ''
  if (value.status === 'cancelled') return 'Операция отменена'
  if (value.status === 'uncertain') return 'Результат не подтверждён'
  if (value.kind === 'print') return 'Диалог печати открыт'
  if (value.kind === 'folder') return 'Сайт собран'
  return 'Файл сохранён'
})

function clearLocal() {
  formError.value = ''
  formMessage.value = ''
  reviewNotice.value = ''
  choosingDestination.value = false
}

function selectMode(next: 'note' | 'site') {
  if (running.value || next === mode.value) return
  if (next === 'note' && !props.note) return
  store.discardFlow()
  mode.value = next
  pendingFormat.value = undefined
  savedForPlan.value = false
  exportDiskVersion.value = false
  savePending.value = false
  clearLocal()
}

async function startFormat(next: 'html' | 'pdf' | 'print') {
  if (!props.note || running.value || choosingDestination.value || savePending.value) return
  format.value = next
  formError.value = ''
  formMessage.value = ''
  if (props.note.dirty && !savedForPlan.value && !exportDiskVersion.value) {
    pendingFormat.value = next
    return
  }
  const reuse = lastNote.value?.format === next && lastNote.value.fileId === props.note.fileId
    ? lastNote.value.destinationId : undefined
  await prepareNoteWithFormat(next, reuse)
}

function cancelUnsavedPrompt() {
  pendingFormat.value = undefined
}

function requestSave() {
  if (savePending.value || !props.note) return
  savePending.value = true
  formError.value = ''
  emit('save')
}

function chooseDiskVersion() {
  if (!pendingFormat.value) return
  exportDiskVersion.value = true
  savedForPlan.value = false
  const next = pendingFormat.value
  pendingFormat.value = undefined
  void prepareNoteWithFormat(next)
}

function noteSaved() {
  savePending.value = false
  savedForPlan.value = true
  exportDiskVersion.value = false
  const next = pendingFormat.value ?? format.value
  pendingFormat.value = undefined
  void prepareNoteWithFormat(next)
}

function noteSaveFailed(message: string) {
  savePending.value = false
  formError.value = message || 'Не удалось сохранить заметку. Текст остался в редакторе.'
}

async function prepareNoteWithFormat(next: 'html' | 'pdf' | 'print', reuseDestinationId?: string) {
  if (!props.note || running.value) return
  format.value = next
  formError.value = ''
  formMessage.value = ''
  let destinationId = reuseDestinationId ?? ''
  if (next === 'html' || next === 'pdf') {
    if (!destinationId) {
      choosingDestination.value = true
      store.flowError = ''
      store.flowErrorCode = ''
      const choice = await store.chooseNoteDestination(props.note.fileId, next)
      choosingDestination.value = false
      if (!alive) return
      if (choice === undefined) return
      if (choice.cancelled) return
      destinationId = choice.destinationId ?? ''
    }
  }
  const dirty = props.note.dirty && (exportDiskVersion.value || !savedForPlan.value)
  const input: NoteExportStart = { fileId: props.note.fileId, format: next, destinationId, dirty }
  lastNote.value = input
  await store.prepareNote(input)
}

function scopeSelectedFolder() {
  if (siteScope.value === 'root') return props.rootId
  return siteFolderId.value
}

async function prepareSite() {
  if (running.value || choosingDestination.value) return
  formError.value = ''
  formMessage.value = ''
  const folderId = scopeSelectedFolder()
  if (!folderId) {
    formError.value = 'Выберите папку для сайта или переключитесь на всю базу.'
    return
  }
  choosingDestination.value = true
  store.flowError = ''
  store.flowErrorCode = ''
  const choice = await store.chooseSiteDestination()
  choosingDestination.value = false
  if (!alive) return
  if (choice === undefined) return
  if (choice.cancelled) return
  const destinationId = choice.destinationId ?? ''
  if (!destinationId) {
    formError.value = 'Не удалось сохранить выбор папки назначения. Выберите место заново.'
    return
  }
  const input: SiteExportStart = {
    root: siteScope.value === 'root',
    includeDirIds: siteScope.value === 'folder' ? [folderId] : [],
    excludeDirIds: [...excludedDirs.value],
    includeNoteIds: [],
    excludeNoteIds: [...excludedNotes.value],
    destinationId,
  }
  lastSite.value = input
  await store.prepareSite(input)
}

async function confirmPlan() {
  if (running.value || !plan.value) return
  reviewNotice.value = ''
  await store.confirm()
}

async function retryPending() {
  if (running.value || !plan.value) return
  await store.retry()
}

async function skipSelected() {
  if (running.value || !selectedIssueIds.value.length) return
  reviewNotice.value = ''
  await store.skip(selectedIssueIds.value)
}

async function restart() {
  if (running.value) return
  formError.value = ''
  formMessage.value = ''
  reviewNotice.value = ''
  if (mode.value === 'note' && lastNote.value) {
    const previous = lastNote.value
    store.resetFlow()
    if (previous.format === 'html' || previous.format === 'pdf') {
      await prepareNoteWithFormat(previous.format as 'html' | 'pdf', previous.destinationId)
    } else {
      await prepareNoteWithFormat('print')
    }
    return
  }
  if (mode.value === 'site' && lastSite.value) {
    await store.prepareSite(lastSite.value)
  }
}

async function cancelPreparation() {
  if (!running.value) return
  const kind = task.value?.kind
  await store.cancelCurrent()
  if (!alive) return
  if (store.task?.state === 'cancelled' && (kind === 'prepare_note' || kind === 'prepare_site' || kind === 'retry')) {
    store.discardFlow()
    pendingFormat.value = undefined
    exportDiskVersion.value = false
    savedForPlan.value = false
    formMessage.value = 'Подготовка отменена. Выбранные параметры сохранены.'
  }
}

async function requestClose() {
  if (running.value) {
    const kind = task.value?.kind
    await store.cancelCurrent()
    if (!alive) return
    const state = store.task?.state
    if (state === 'cancelled') {
      emit('close')
      return
    }
    if (kind === 'prepare_note' || kind === 'prepare_site' || kind === 'retry') {
      if (state === 'failed') emit('close')
      return
    }
    // For a completed/uncertain write or print hand-off keep the result visible.
    return
  }
  emit('close')
}

onMounted(async () => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  if (store.sessionId !== props.sessionId) store.bind(props.sessionId)
  else if (!store.privacy && !store.privacyLoading && !store.privacyError) void store.loadPrivacy()
  store.resetFlow()
  await nextTick()
  const element = dialog.value
  if (element && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  await nextTick()
  dialog.value?.querySelector<HTMLElement>('[data-autofocus]')?.focus()
})

onBeforeUnmount(() => {
  alive = false
  store.discardFlow()
  const element = dialog.value
  if (element && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  previous?.focus()
})

defineExpose({ noteSaved, noteSaveFailed })
</script>

<template>
  <dialog ref="dialog" class="dialog export-dialog" aria-labelledby="export-title" @cancel.prevent="void requestClose()">
    <div class="export-content">
      <h2 id="export-title">Передача материалов</h2>
      <div v-if="running" class="export-preparing" aria-live="polite">
        <h3>{{ task?.kind === 'write' ? 'Запись результата' : task?.kind === 'print' ? 'Передача в диалог печати' : task?.kind === 'retry' ? 'Повторная подготовка' : 'Подготовка экспорта' }}</h3>
        <p role="status">{{ task?.message || phaseText(task?.phase) }}</p>
        <progress v-if="task && task.total > 0" :max="task.total" :value="task.done" />
        <p class="hint">Операцию можно отменить до выдачи результата. Исходные файлы не изменяются.</p>
        <div class="dialog-actions">
          <button type="button" class="button" data-autofocus @click="cancelPreparation">Отменить</button>
          <button type="button" class="ghost" @click="requestClose">Закрыть</button>
        </div>
      </div>

      <div v-else-if="result" ref="resultPanel" class="export-result" tabindex="-1" aria-live="polite">
        <h3>{{ resultTitle }}</h3>
        <p role="status">{{ result.message || resultTitle }}</p>
        <p v-if="result.path" class="destination">Путь: <code>{{ result.path }}</code></p>
        <p v-if="result.files" class="hint">Файлов: {{ result.files }} · Байт: {{ result.bytes }}</p>
        <p v-if="flowError" class="message error" role="alert"><span>{{ flowError }}</span></p>
        <div class="dialog-actions">
          <button type="button" class="button primary" data-autofocus @click="requestClose">Закрыть</button>
        </div>
      </div>

      <div v-else-if="plan" class="export-plan">
        <div class="plan-heading">
          <h3>Проверьте состав перед выдачей</h3>
          <p>Формат: <strong>{{ formatName(plan.format) }}</strong><span v-if="plan.kind === 'site'"> · страниц: {{ plan.summary.documents.length }}</span></p>
          <p v-if="plan.destination?.path" class="destination">Назначение: <code>{{ plan.destination.path }}</code></p>
        </div>
        <p v-if="flowError" class="message error" role="alert"><span>{{ flowError }}</span></p>
        <p v-if="planStale" class="message error" role="alert">Список приватных папок изменился. Прежний просмотр больше не действует — подготовьте состав заново.</p>
        <p v-if="plan.expired" class="message error" role="alert">Срок действия просмотра истёк. Подготовьте состав заново.</p>
        <p v-if="reviewNotice" class="message" role="status">{{ reviewNotice }}</p>

        <section class="plan-section">
          <h4>Сохранённые документы ({{ plan.summary.documents.length }})</h4>
          <ul class="plan-list">
            <li v-for="doc in plan.summary.documents" :key="doc.path">
              <span>{{ doc.title }}</span>
              <code>{{ doc.path }}</code>
              <span v-if="doc.unsaved" class="badge">Подготовлена сохранённая версия</span>
            </li>
          </ul>
        </section>

        <section class="plan-section">
          <h4>Включённые изображения и схемы ({{ plan.summary.assets.length }})</h4>
          <p v-if="!plan.summary.assets.length" class="hint">Иллюстраций нет.</p>
          <ul v-else class="plan-list">
            <li v-for="asset in plan.summary.assets" :key="asset.key">
              <span class="badge">{{ assetKindName(asset.kind) }}</span>
              <code v-if="asset.path">{{ asset.path }}</code>
              <span v-else>{{ asset.source }}</span>
              <span v-if="asset.width && asset.height" class="hint">{{ asset.width }}×{{ asset.height }}</span>
              <span v-if="asset.usedBy?.length" class="hint">Используется: {{ asset.usedBy.join(', ') }}</span>
            </li>
          </ul>
        </section>

        <section class="plan-section">
          <h4>Исключения и пропуски ({{ plan.summary.exclusions.length }})</h4>
          <p v-if="!plan.summary.exclusions.length" class="hint">Исключений нет.</p>
          <ul v-else class="plan-list">
            <li v-for="(exclusion, index) in plan.summary.exclusions" :key="index">
              <span class="badge warning">{{ exclusionLabel(exclusion.code) }}</span>
              <span>{{ exclusion.message }}</span>
              <code>{{ exclusion.path }}<template v-if="exclusion.line">:{{ exclusion.line }}</template></code>
              <span v-if="exclusion.target" class="hint">→ {{ exclusion.target }}</span>
            </li>
          </ul>
        </section>

        <section v-if="plan.summary.warnings.length" class="plan-section">
          <h4>Предупреждения</h4>
          <ul class="plan-list">
            <li v-for="(warning, index) in plan.summary.warnings" :key="index">
              <span>{{ warning.message }}</span>
              <code v-if="warning.path">{{ warning.path }}<template v-if="warning.line">:{{ warning.line }}</template></code>
            </li>
          </ul>
        </section>

        <section v-if="plan.issues.length" class="plan-section">
          <h4>Проблемные иллюстрации ({{ pendingIssues.length }} требуют решения)</h4>
          <ul class="plan-list">
            <li v-for="issue in plan.issues" :key="issue.id" class="issue-row">
              <label v-if="issue.status === 'pending'" class="issue-check">
                <input v-model="issueSelection[issue.id]" type="checkbox">
                <span>{{ issue.message }}</span>
              </label>
              <span v-else>{{ issue.message }}</span>
              <span class="badge" :class="{ warning: issue.status === 'pending' }">
                {{ issue.status === 'pending' ? 'Требует решения' : 'Пропуск подтверждён' }}
              </span>
              <code>{{ issue.path }}<template v-if="issue.line">:{{ issue.line }}</template></code>
              <span v-if="issue.target" class="hint">→ {{ issue.target }}</span>
            </li>
          </ul>
          <div v-if="pendingIssues.length" class="dialog-actions issue-actions">
            <button type="button" class="button" :disabled="running" @click="retryPending">Повторить подготовку</button>
            <button type="button" class="button" :disabled="running || !selectedIssueIds.length" @click="skipSelected">
              Подтвердить пропуск отмеченных ({{ selectedIssueIds.length }})
            </button>
          </div>
          <p class="hint">Изменение списка пропусков создаёт новый просмотр: подтвердить прежний состав уже нельзя.</p>
        </section>

        <section class="plan-section">
          <h4>Приватные папки профиля</h4>
          <p v-if="privacyError" class="message error" role="alert"><span>{{ privacyError }}</span></p>
          <p v-else-if="!privacy?.folders.length" class="hint">Список пуст — приватные папки не настроены.</p>
          <ul v-else class="plan-list">
            <li v-for="folder in privacy.folders" :key="folder.path">
              <code>{{ folder.path }}</code>
              <span v-if="!folder.available" class="badge warning">Требует пересмотра</span>
            </li>
          </ul>
          <details class="privacy-details">
            <summary>Изменить приватные папки</summary>
            <PrivacyEditor :selected-folder-id="folderId" />
          </details>
        </section>

        <div class="dialog-actions">
          <button type="button" class="ghost" @click="requestClose">Закрыть</button>
          <template v-if="!planStale && !plan.expired && !flowError && plan.canConfirm">
            <button type="button" class="button primary" data-autofocus @click="confirmPlan">{{ confirmLabel(plan) }}</button>
          </template>
          <template v-else>
            <button type="button" class="button primary" data-autofocus @click="restart">Подготовить заново</button>
          </template>
        </div>
      </div>

      <div v-else class="export-form">
        <div class="export-modes">
          <button
            v-if="note" type="button" class="ghost" :aria-pressed="mode === 'note'"
            :disabled="running || choosingDestination || savePending" @click="selectMode('note')"
          >Заметка</button>
          <button
            type="button" class="ghost" :aria-pressed="mode === 'site'"
            :disabled="running || choosingDestination || savePending" @click="selectMode('site')"
          >Сайт</button>
        </div>
        <p v-if="flowError" class="message error" role="alert"><span>{{ flowError }}</span></p>
        <p v-if="formError" class="message error" role="alert"><span>{{ formError }}</span></p>
        <p v-if="formMessage" class="message" role="status">{{ formMessage }}</p>

        <template v-if="mode === 'note' && note">
          <p class="hint">Заметка: <code>{{ note.path }}</code></p>
          <fieldset class="export-formats">
            <legend>Формат</legend>
            <div class="format-buttons">
              <button
                type="button" class="format-button" :aria-pressed="format === 'html'" data-autofocus
                :disabled="running || choosingDestination || savePending" @click="startFormat('html')"
              >
                <strong>Автономный HTML</strong>
                <span>Один файл со встроенными изображениями и схемами</span>
              </button>
              <button
                type="button" class="format-button" :aria-pressed="format === 'pdf'"
                :disabled="running || choosingDestination || savePending" @click="startFormat('pdf')"
              >
                <strong>PDF</strong>
                <span>Многостраничный документ для печати и передачи</span>
              </button>
              <button
                type="button" class="format-button" :aria-pressed="format === 'print'"
                :disabled="running || choosingDestination || savePending" @click="startFormat('print')"
              >
                <strong>Печать</strong>
                <span>Системный диалог печати без элементов интерфейса</span>
              </button>
            </div>
          </fieldset>
          <div v-if="unsavedPrompt" class="unsaved-panel" role="group" aria-label="Несохранённые правки">
            <h3>Несохранённые правки</h3>
            <p>В редакторе есть несохранённые изменения. Сохраните их и обновите просмотр либо явно экспортируйте сохранённую на диске версию.</p>
            <p v-if="savePending" role="status">Сохранение заметки…</p>
            <div class="dialog-actions">
              <button type="button" class="button primary" data-autofocus :disabled="savePending" @click="requestSave">Сохранить и обновить</button>
              <button type="button" class="button" :disabled="savePending" @click="chooseDiskVersion">Экспортировать сохранённую версию</button>
              <button type="button" class="ghost" :disabled="savePending" @click="cancelUnsavedPrompt">Отмена</button>
            </div>
          </div>
          <div v-if="!unsavedPrompt" class="dialog-actions">
            <button type="button" class="ghost" @click="requestClose">Закрыть</button>
          </div>
        </template>

        <template v-else>
          <fieldset class="export-scope">
            <legend>Состав сайта</legend>
            <label><input v-model="siteScope" type="radio" name="site-scope" value="folder" :disabled="running || choosingDestination"> Папка с подпапками</label>
            <label><input v-model="siteScope" type="radio" name="site-scope" value="root" :disabled="running || choosingDestination"> Вся база</label>
            <div v-if="siteScope === 'folder'" class="site-folder-select">
              <label>
                Папка
                <select v-model="siteFolderId" :disabled="running || choosingDestination || !siteFolderOptions.length">
                  <option value="">Выберите папку…</option>
                  <option v-for="option in siteFolderOptions" :key="option.id" :value="option.id">{{ option.path }}</option>
                </select>
              </label>
              <p v-if="!siteFolderOptions.length" class="hint">Загруженных вложенных папок нет. Раскройте нужную папку в дереве перед открытием диалога.</p>
            </div>
          </fieldset>
          <fieldset class="export-exclusions">
            <legend>Включение папок и целых заметок</legend>
            <p v-if="!siteChildItems.length" class="hint">В текущей области нет загруженных вложенных элементов для снятия выбора.</p>
            <ul v-else class="selection-list">
              <li v-for="item in siteChildItems" :key="item.id">
                <label>
                  <input type="checkbox" :checked="!isExcluded(item)" @change="onIncludeChange(item, $event)">
                  {{ item.kind === 'directory' ? 'Папка' : 'Заметка' }} <code>{{ item.path }}</code>
                </label>
              </li>
            </ul>
          </fieldset>
          <fieldset class="export-privacy-summary">
            <legend>Приватные папки профиля</legend>
            <p v-if="privacyError" class="message error" role="alert"><span>{{ privacyError }}</span></p>
            <p v-else-if="!privacy?.folders.length" class="hint">Список пуст — приватные папки не настроены.</p>
            <ul v-else class="plan-list">
              <li v-for="folder in privacy.folders" :key="folder.path">
                <code>{{ folder.path }}</code>
                <span v-if="!folder.available" class="badge warning">Требует пересмотра</span>
              </li>
            </ul>
            <details class="privacy-details">
              <summary>Изменить приватные папки</summary>
              <PrivacyEditor :selected-folder-id="folderId" />
            </details>
          </fieldset>
          <div class="dialog-actions">
            <button type="button" class="ghost" @click="requestClose">Отмена</button>
            <button
              type="button" class="button primary" data-autofocus
              :disabled="running || choosingDestination || savePending" @click="prepareSite"
            >Подготовить сайт</button>
          </div>
        </template>
      </div>
    </div>
  </dialog>
</template>

<style scoped>
.export-content { display: grid; gap: 12px; }
.export-content h2, .export-content h3, .export-content h4 { margin: 0; }
.export-dialog { width: min(760px, calc(100vw - 32px)); max-height: calc(100vh - 32px); overflow: auto; }
.export-modes { display: flex; gap: 8px; }
.export-modes .ghost[aria-pressed="true"], .format-button[aria-pressed="true"] { outline: 2px solid #3b5bdb; outline-offset: 1px; }
.export-formats, .export-scope, .export-exclusions, .export-privacy-summary { border: 1px solid var(--line, #d7dbe5); border-radius: 6px; padding: 10px 12px; display: grid; gap: 8px; }
.export-scope label { display: inline-flex; gap: 6px; align-items: center; margin-right: 16px; }
.format-buttons { display: grid; grid-template-columns: repeat(auto-fit, minmax(190px, 1fr)); gap: 8px; }
.format-button { display: grid; gap: 4px; text-align: left; padding: 10px 12px; border: 1px solid var(--line, #c9cfdd); border-radius: 6px; background: #fff; color: inherit; cursor: pointer; font: inherit; }
.format-button span { font-size: 0.86em; color: #4c566b; }
.format-button:disabled { opacity: 0.6; cursor: default; }
.unsaved-panel { border: 1px solid #e2b04a; background: #fff9e9; border-radius: 6px; padding: 10px 12px; display: grid; gap: 8px; }
.site-folder-select label { display: grid; gap: 4px; max-width: 340px; }
.selection-list { list-style: none; margin: 0; padding: 0; max-height: 180px; overflow: auto; display: grid; gap: 4px; }
.selection-list label { display: inline-flex; gap: 6px; align-items: center; }
.plan-section { display: grid; gap: 6px; border-top: 1px solid var(--line, #e1e5ee); padding-top: 10px; }
.plan-list { list-style: none; margin: 0; padding: 0; display: grid; gap: 6px; }
.plan-list li { display: flex; flex-wrap: wrap; gap: 6px; align-items: baseline; overflow-wrap: anywhere; }
.badge { display: inline-block; padding: 1px 6px; border-radius: 4px; background: #edf1fb; color: #2d447e; font-size: 0.82em; }
.badge.warning { background: #fff0d2; color: #7b4b00; }
.issue-row { padding: 6px 8px; border: 1px solid var(--line, #e1e5ee); border-radius: 5px; }
.issue-check { display: inline-flex; gap: 6px; align-items: center; }
.issue-actions { justify-content: flex-start; }
.destination { margin: 0; overflow-wrap: anywhere; }
.hint { margin: 0; color: #4c566b; font-size: 0.9em; }
.export-preparing, .export-plan, .export-form, .export-result { display: grid; gap: 10px; }
.export-result:focus { outline: 2px solid #3b5bdb; outline-offset: 4px; }
.privacy-details summary { cursor: pointer; color: #2d4f9e; }
.privacy-details[open] summary { margin-bottom: 8px; }
</style>
