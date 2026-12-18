<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, useTemplateRef } from 'vue'
import { bindings, call, diagnosticReport, diagnosticSnapshot, explanation, type app } from '../../bridge'

const props = defineProps<{ sessionId: string }>()
const emit = defineEmits<{ close: [] }>()
const dialog = useTemplateRef('dialog')
const snapshot = ref<app.DiagnosticSnapshot>()
const report = ref<app.DiagnosticReport>()
const includePaths = ref(false)
const pending = ref(false)
const problem = ref('')
const saved = ref(false)
const states: Record<string, string> = { available: 'Доступен', unavailable: 'Недоступен', unverified: 'Версия не проверена' }
const reasons: Record<string, string> = {
  UNSUPPORTED: 'Формат не индексируется', UNREADABLE: 'Не удалось прочитать', UNAVAILABLE: 'Данные недоступны',
}
const size = (bytes: number) => new Intl.NumberFormat('ru-RU', { maximumFractionDigits: 2 }).format(bytes / 1048576) + ' МиБ'
let live = true
let previous: HTMLElement | null = null

async function run(action: () => Promise<void>) {
  if (pending.value) return
  pending.value = true
  problem.value = ''
  saved.value = false
  try {
    await action()
  } catch (reason) {
    if (live) problem.value = explanation(reason)
  } finally {
    if (live) pending.value = false
  }
}

function refresh() {
  void run(async () => {
    const value = await diagnosticSnapshot(props.sessionId)
    if (live) snapshot.value = value
  })
}

function preview() {
  void run(async () => {
    const value = await diagnosticReport(props.sessionId, includePaths.value)
    if (live) report.value = value
  })
}

function save() {
  const id = report.value?.id
  if (!id) return
  void run(async () => {
    const result = await call(() => bindings.SaveDiagnosticReport({ sessionId: props.sessionId, id }))
    if (live && !result.cancelled) {
      report.value = undefined
      saved.value = true
    }
  })
}

onMounted(() => {
  previous = document.activeElement instanceof HTMLElement ? document.activeElement : null
  dialog.value?.showModal()
  refresh()
})
onBeforeUnmount(() => {
  live = false
  dialog.value?.close()
  previous?.focus()
})
</script>

<template>
  <dialog ref="dialog" class="dialog diagnostics-dialog" aria-labelledby="diagnostics-title" @cancel.prevent="emit('close')">
    <h2 id="diagnostics-title">Диагностика</h2>
    <p v-if="pending" role="status">Обработка…</p>
    <p v-if="problem" role="alert">{{ problem }}</p>
    <p v-if="saved" role="status">Отчёт сохранён.</p>
    <template v-if="snapshot">
      <dl class="diagnostic-stats">
        <dt>Атлас</dt><dd>{{ snapshot.application || 'Версия недоступна' }}</dd>
        <dt>В индексе</dt><dd>{{ snapshot.index.indexed }}</dd>
        <dt>Устарели</dt><dd>{{ snapshot.index.stale }}</dd>
        <dt>Пропущены</dt><dd>{{ snapshot.index.skipped }}</dd>
        <dt>Ошибки</dt><dd>{{ snapshot.index.failed }}</dd>
        <dt>Последнее успешное обновление</dt><dd>{{ snapshot.index.lastSuccess || 'Пока нет' }}</dd>
        <dt>Индекс</dt><dd>{{ size(snapshot.index.bytes) }}</dd>
        <dt>Кэш предпросмотра</dt><dd>{{ size(snapshot.cacheBytes) }}</dd>
        <dt>Ожидающие и текущие задачи</dt><dd>{{ snapshot.index.pending + snapshot.renderPending }}</dd>
        <template v-for="engine in snapshot.engines" :key="engine.name">
          <dt>{{ engine.name }}</dt><dd>{{ engine.version || states[engine.state] }}<span v-if="engine.source"> · {{ engine.source === 'bundled' ? 'встроенный' : 'внешний' }}</span></dd>
        </template>
      </dl>
      <p v-if="snapshot.index.code">{{ snapshot.index.code }}</p>
      <p v-for="warning in snapshot.warnings" :key="warning">{{ warning }}</p>
      <ul v-if="snapshot.index.issues.length" class="diagnostic-issues" aria-label="Пропуски и ошибки">
        <li v-for="(issue, i) in snapshot.index.issues" :key="i">
          <strong v-if="issue.path">{{ issue.path }}</strong> {{ reasons[issue.reason] || issue.reason }}
        </li>
      </ul>
      <label>
        <input v-model="includePaths" type="checkbox" :disabled="pending" @change="report = undefined">
        Включить относительные пути в отчёт
      </label>
    </template>
    <pre v-if="report" class="diagnostic-report" tabindex="0" aria-label="Предварительный просмотр отчёта">{{ report.text }}</pre>
    <div class="dialog-actions">
      <button type="button" class="ghost" @click="emit('close')">Закрыть</button>
      <button type="button" class="button" :disabled="pending" @click="refresh">Обновить</button>
      <button v-if="snapshot && !report" type="button" class="button" :disabled="pending" @click="preview">Просмотреть отчёт</button>
      <template v-if="report">
        <button type="button" class="button" :disabled="pending" @click="report = undefined">Отменить экспорт</button>
        <button type="button" class="button primary" :disabled="pending" @click="save">Сохранить отчёт</button>
      </template>
    </div>
  </dialog>
</template>
