<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { useRefactor, type RefactorFileView } from './store'
import { useWorkspace } from '../workspace/store'
import CommitDiff from '../git/CommitDiff.vue'

const props = withDefaults(defineProps<{
  open?: boolean
  sessionId: string
  title?: string
  confirmLabel?: string
  delegate?: boolean
  working?: boolean
  error?: string
}>(), { open: true, title: 'Предпросмотр изменений', confirmLabel: 'Применить', delegate: false, working: false, error: '' })

const emit = defineEmits<{
  (event: 'close'): void
  (event: 'confirm', exclude: string[]): void
}>()

const refactor = useRefactor()
const workspace = useWorkspace()
const dialog = useTemplateRef<HTMLDialogElement>('dialog')
const fileList = useTemplateRef<HTMLUListElement>('fileList')
const selectedPath = ref('')
const excluded = ref(new Set<string>())
const returnFocus = ref<HTMLElement>()
let mounted = false

const planIssues = computed(() => refactor.plan?.issues ?? [])
const createdFile = computed<RefactorFileView | undefined>(() => {
  const create = refactor.plan?.create
  if (!create) return undefined
  return {
    path: create.path, revision: create.revision ?? '', state: create.state,
    reason: create.reason, editCount: 1,
  }
})
const files = computed<RefactorFileView[]>(() => {
  const list = [...(refactor.plan?.files ?? [])]
  if (createdFile.value) list.unshift(createdFile.value)
  return list
})
const operation = computed(() => refactor.plan?.operation ?? '')
const indivisible = computed(() => operation.value === 'extract' || operation.value === 'merge')
const selectedFile = computed(() => files.value.find(file => file.path === selectedPath.value))
const unavailableBlocking = computed(() => files.value.filter(file => file.state !== 'ready' && !isExcluded(file.path)))
const canConfirm = computed(() => {
  if (props.working || refactor.status === 'applying' || unavailableBlocking.value.length > 0) return false
  if (planIssues.value.length > 0) return false
  if (createdFile.value && createdFile.value.state !== 'ready') return false
  if (props.delegate && files.value.length === 0) return true
  if (indivisible.value) {
    if (createdFile.value) return createdFile.value.state === 'ready'
    return files.value.some(file => file.state === 'ready')
  }
  return files.value.some(file => file.state === 'ready' && !isExcluded(file.path) && !isCreate(file.path))
})

function isCreate(path: string): boolean {
  return !!refactor.plan?.create && refactor.plan.create.path === path
}

function isExcluded(path: string): boolean {
  if (isCreate(path) || indivisible.value) return false
  return excluded.value.has(path)
}

function canExclude(path: string): boolean {
  return !isCreate(path) && !indivisible.value
}
const busy = computed(() => props.working || refactor.status === 'applying')
const conflictReport = computed(() => refactor.status === 'conflict' ? refactor.report : undefined)
const resultReport = computed(() => refactor.status === 'result' ? refactor.report : undefined)
const failedMessage = computed(() => {
  const failed = refactor.report?.failed
  if (!failed) return ''
  return `${failed.path} (${reasonLabel(failed.reason)})`
})
const resumePath = computed(() => {
  const failed = refactor.report?.failed
  if (failed?.path) return failed.path
  return files.value.find(file => file.state === 'ready' && !(refactor.report?.applied ?? []).includes(file.path))?.path ?? ''
})
const errorText = computed(() => props.error || refactor.error || refactor.diffError)

const stateLabels: Record<string, string> = {
  ready: 'Готов', unavailable: 'Недоступен',
}
const reasonLabels: Record<string, string> = {
  busy: 'несохранённый буфер', read_only: 'только для чтения', missing: 'файл отсутствует',
  conflict: 'файл изменился', ambiguous: 'неоднозначная ссылка', unsupported: 'формат не поддерживается',
  oversized: 'файл слишком велик', normalize: 'смешаны окончания строк', excluded: 'исключён',
  unchanged: 'без изменений', before_resume: 'пропущен до продолжения',
  invalid_selection: 'некорректное выделение', yaml_selection: 'выделение затрагивает YAML',
  incomplete_link: 'выделение разрывает ссылку', unresolved_link: 'цель ссылки не найдена',
  target_conflict: 'назначение уже занято', write_error: 'ошибка записи', cancelled: 'отменено',
}

function reasonLabel(reason?: string) {
  return reason ? (reasonLabels[reason] ?? reason) : ''
}

function reportStateLabel(report: { state?: string }) {
  if (report.state === 'rolled_back') return 'Изменения откачены.'
  if (report.state === 'applied') return 'Операция применена.'
  return ''
}

function excludedPaths(): string[] {
  if (indivisible.value) return []
  return files.value.filter(file => canExclude(file.path) && excluded.value.has(file.path)).map(file => file.path)
}

function toggleExcluded(path: string) {
  if (!canExclude(path)) return
  const next = new Set(excluded.value)
  if (next.has(path)) next.delete(path)
  else next.add(path)
  excluded.value = next
}

async function syncWorkspace() {
  const report = refactor.report
  if (!report) return
  const paths = [...(report.applied ?? []), ...(report.rolledBack ?? []), report.created ?? ''].filter(Boolean)
  if (paths.length) await workspace.refreshAfterRefactor(paths)
}

async function selectFile(path: string) {
  selectedPath.value = path
  const file = files.value.find(item => item.path === path)
  if (!file || file.state !== 'ready') {
    refactor.clearDiff()
    refactor.diffPath = path
    return
  }
  await refactor.loadDiff(props.sessionId, path)
}

function optionButtons(): HTMLButtonElement[] {
  return Array.from(fileList.value?.querySelectorAll<HTMLButtonElement>('button[role="option"]') ?? [])
}

function selectAndFocus(path: string) {
  void selectFile(path)
  const button = optionButtons().find(item => item.dataset.path === path)
  button?.focus()
}

function fileKeydown(event: KeyboardEvent, index: number) {
  const list = files.value
  if (!list.length) return
  let next: number
  if (event.key === 'ArrowDown') next = (index + 1) % list.length
  else if (event.key === 'ArrowUp') next = (index - 1 + list.length) % list.length
  else if (event.key === 'Home') next = 0
  else if (event.key === 'End') next = list.length - 1
  else return
  event.preventDefault()
  const file = list[next]
  if (file) selectAndFocus(file.path)
}

function requestClose() {
  if (refactor.status === 'conflict') return
  emit('close')
}

async function confirm() {
  if (!canConfirm.value) return
  if (props.delegate) {
    emit('confirm', excludedPaths())
    return
  }
  const ok = await refactor.apply(props.sessionId, excludedPaths())
  if (ok) await syncWorkspace()
}

async function rollback() {
  if (busy.value) return
  const ok = await refactor.rollback(props.sessionId)
  if (ok) await syncWorkspace()
}

async function resume() {
  if (busy.value) return
  const ok = await refactor.resume(props.sessionId, resumePath.value, excludedPaths())
  if (ok) await syncWorkspace()
}

function focusFirst() {
  const buttons = optionButtons()
  if (buttons.length) buttons[0]?.focus()
  else dialog.value?.querySelector<HTMLButtonElement>('.dialog-actions button')?.focus()
}

function initialize() {
  if (!mounted) return
  excluded.value = new Set()
  const first = files.value[0]
  if (first) {
    void selectFile(first.path)
  } else {
    selectedPath.value = ''
    refactor.clearDiff()
  }
}

watch(() => refactor.planId, () => initialize())
watch(() => refactor.status, status => {
  if (status === 'ready' && files.value.length && !files.value.some(file => file.path === selectedPath.value)) initialize()
})

onMounted(async () => {
  returnFocus.value = document.activeElement instanceof HTMLElement ? document.activeElement : undefined
  mounted = true
  initialize()
  await nextTick()
  const element = dialog.value
  if (element && props.open && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
  }
  focusFirst()
})

onBeforeUnmount(() => {
  const element = dialog.value
  if (element?.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
  void refactor.discard(props.sessionId)
  const target = returnFocus.value
  if (target?.isConnected) target.focus()
})

watch(() => props.open, async open => {
  await nextTick()
  const element = dialog.value
  if (!element) return
  if (open && !element.open) {
    if (typeof element.showModal === 'function') element.showModal()
    else element.setAttribute('open', '')
    focusFirst()
  } else if (!open && element.open) {
    if (typeof element.close === 'function') element.close()
    else element.removeAttribute('open')
  }
})
</script>

<template>
  <dialog ref="dialog" class="dialog refactor-dialog" aria-labelledby="refactor-title" @cancel.prevent="requestClose">
    <form method="dialog" @submit.prevent="confirm">
      <h2 id="refactor-title">{{ title || 'Предпросмотр изменений' }}</h2>
      <p v-if="refactor.plan" class="refactor-summary" role="status">
        Файлов: {{ refactor.plan.fileCount }} · Правок: {{ refactor.plan.editCount }}
        <template v-if="refactor.plan.unavailableCount"> · Недоступно: {{ refactor.plan.unavailableCount }}</template>
      </p>
      <ul v-if="planIssues.length" class="refactor-issues message error" role="alert">
        <li v-for="(issue, index) in planIssues" :key="index">
          {{ issue.sourcePath }}:{{ issue.line }} · {{ issue.raw }} — {{ issue.message }}
        </li>
      </ul>

      <template v-if="conflictReport">
        <div class="refactor-conflict" role="alert">
          <p>Операция остановлена на файле {{ failedMessage || 'из плана' }}. Уже записанные файлы требуют решения.</p>
          <p v-if="conflictReport.applied?.length">Применено: {{ conflictReport.applied.join(', ') }}</p>
          <ul v-if="conflictReport.skipped?.length">
            <li v-for="item in conflictReport.skipped" :key="item.path + ':' + item.reason">{{ item.path }} — {{ reasonLabel(item.reason) }}</li>
          </ul>
        </div>
        <p v-if="errorText" role="alert" class="message error">{{ errorText }}</p>
        <div class="dialog-actions">
          <button type="button" class="button" :disabled="busy" @click="rollback">Откатить изменения</button>
          <button type="button" class="button primary" :disabled="busy || !resumePath" @click="resume">Продолжить с файла</button>
        </div>
      </template>

      <template v-else-if="resultReport">
        <div class="refactor-result" role="status">
          <p v-if="reportStateLabel(resultReport)">{{ reportStateLabel(resultReport) }}</p>
          <p v-if="resultReport.applied?.length">Применено файлов: {{ resultReport.applied.length }}</p>
          <ul v-if="resultReport.applied?.length" class="refactor-result-list">
            <li v-for="path in resultReport.applied" :key="path">{{ path }}</li>
          </ul>
          <p v-if="resultReport.rolledBack?.length">Возвращено к исходным ревизиям: {{ resultReport.rolledBack.length }}</p>
          <template v-if="resultReport.skipped?.length">
            <p>Пропущено: {{ resultReport.skipped.length }}</p>
            <ul class="refactor-skipped-list">
              <li v-for="item in resultReport.skipped" :key="item.path + ':' + item.reason">
                {{ item.path }} — <span>{{ reasonLabel(item.reason) }}</span>
              </li>
            </ul>
          </template>
        </div>
        <p v-if="errorText" role="alert" class="message error">{{ errorText }}</p>
        <div class="dialog-actions">
          <button type="button" class="button primary" @click="emit('close')">Закрыть</button>
        </div>
      </template>

      <template v-else>
        <p v-if="!files.length" class="refactor-empty">Изменений нет.</p>
        <div v-else class="refactor-layout">
          <ul ref="fileList" class="refactor-files" role="listbox" aria-label="Файлы плана">
            <li v-for="(file, index) in files" :key="file.path" class="refactor-file">
              <label v-if="canExclude(file.path)" class="refactor-exclude">
                <input
                  type="checkbox" :checked="excluded.has(file.path)" :disabled="busy"
                  :aria-label="'Исключить ' + file.path"
                  @change="toggleExcluded(file.path)"
                >
              </label>
              <button
                type="button" role="option" class="refactor-file-button" :data-path="file.path"
                :aria-selected="selectedPath === file.path" :class="{ 'file-selected': selectedPath === file.path }"
                @click="selectFile(file.path)" @keydown="fileKeydown($event, index)"
              >
                <span class="refactor-file-path">{{ file.path }}</span>
                <span class="refactor-file-meta" :class="'state-' + file.state">
                  {{ isCreate(file.path) ? 'Новый файл · ' : '' }}{{ stateLabels[file.state] ?? file.state }}<template v-if="file.reason"> · {{ reasonLabel(file.reason) }}</template>
                  · правок: {{ file.editCount }}
                </span>
              </button>
            </li>
          </ul>
          <section class="refactor-diff" aria-label="Изменения выбранного файла">
            <h3 v-if="selectedPath">{{ selectedPath }}</h3>
            <p v-if="selectedFile && selectedFile.state !== 'ready'" class="refactor-unavailable">
              Файл недоступен: {{ reasonLabel(selectedFile.reason) || 'причина не указана' }}.
            </p>
            <template v-else-if="selectedFile">
              <p v-if="refactor.diffLoading && !refactor.diffText">Загрузка diff…</p>
              <p v-else-if="refactor.diffError" role="alert" class="message error">
                {{ refactor.diffError }}
                <button type="button" class="link-button" @click="selectFile(selectedFile.path)">Повторить</button>
              </p>
              <CommitDiff v-else-if="refactor.diffText" :diff="refactor.diffText" :paths="[selectedFile.path]" />
              <p v-else class="refactor-empty">Изменения не обнаружены.</p>
              <button
                v-if="refactor.diffMore && !refactor.diffLoading" type="button" class="ghost refactor-more"
                @click="refactor.loadMoreDiff(sessionId)"
              >Загрузить ещё diff</button>
            </template>
          </section>
        </div>
        <p v-if="unavailableBlocking.length" class="hint refactor-hint" role="status">
          Исключите недоступные файлы, чтобы подтвердить операцию.
        </p>
        <p v-if="errorText" role="alert" class="message error">{{ errorText }}</p>
        <div class="dialog-actions">
          <button type="button" class="button" :disabled="busy" @click="requestClose">Отмена</button>
          <button type="submit" class="button primary" :disabled="!canConfirm">{{ busy ? 'Применение…' : confirmLabel }}</button>
        </div>
      </template>
    </form>
  </dialog>
</template>
