<script setup lang="ts">
import { computed, ref } from 'vue'
import { bindings, call, explanation, type app, type assistant } from '../../bridge'
import { useAssistant } from './store'
import { useWorkspace } from '../workspace/store'
import { diffLines } from './editDiff'

const props = defineProps<{ sessionId: string; requestId: string; edits: assistant.FileEdit[] }>()
const store = useAssistant()
const workspace = useWorkspace()
const emit = defineEmits<{
  applied: [results: app.EditApplyResult[]]
  rejected: []
}>()

const busy = ref(false)
const error = ref('')
const results = ref<app.EditApplyResult[]>([])
const rejected = ref(false)

const pending = computed(() => {
  if (rejected.value) return []
  if (!results.value.length) return props.edits
  const done = new Set(results.value.filter(item => item.status === 'applied').map(item => item.path.toLowerCase()))
  return props.edits.filter(edit => !done.has(edit.path.toLowerCase()))
})
const failed = computed(() => results.value.filter(item => item.status !== 'applied'))
const settled = computed(() => rejected.value || (results.value.length > 0 && pending.value.length === 0))

async function apply(paths?: string[]) {
  if (busy.value || settled.value) return
  busy.value = true
  error.value = ''
  store.setAnswerWriting(props.requestId, true)
  const ref = {
    sessionId: props.sessionId, requestId: props.requestId, paths: paths ?? [],
    confirmationId: crypto.randomUUID(), buffers: workspace.buffers(),
  }
  try {
    const outcome = await call(() => bindings.ApplyEdit(ref as unknown as app.ApplyEditRequest))
    if (ref.sessionId !== props.sessionId) return
    const merged = results.value.filter(item => !outcome.some(next => next.path === item.path))
    results.value = [...merged, ...outcome]
    emit('applied', outcome)
  } catch (reason) {
    if (ref.sessionId === props.sessionId) error.value = explanation(reason)
  } finally {
    store.setAnswerWriting(props.requestId, false)
    busy.value = false
  }
}

async function reject() {
  if (busy.value || settled.value) return
  busy.value = true
  error.value = ''
  const ref = { sessionId: props.sessionId, requestId: props.requestId }
  try {
    await call(() => bindings.RejectEdit(ref))
    if (ref.sessionId !== props.sessionId) return
    rejected.value = true
    emit('rejected')
  } catch (reason) {
    if (ref.sessionId === props.sessionId) error.value = explanation(reason)
  } finally {
    busy.value = false
  }
}

function statusText(item: app.EditApplyResult) {
  if (item.status === 'applied') return 'Записан'
  if (item.status === 'source_changed') return 'Источник изменился — файл не записан'
  return item.error?.message ?? 'Запись не завершена'
}
</script>

<template>
  <section class="assistant-draft" aria-label="Предпросмотр правки">
    <h3>Было — станет</h3>
    <p v-if="rejected" role="status">Правка отклонена. Файлы не изменены.</p>
    <template v-else>
      <div v-for="edit in edits" :key="edit.path" class="assistant-draft-file">
        <h4>{{ edit.path }}</h4>
        <pre class="assistant-diff"><span
          v-for="(line, index) in diffLines(edit.diff)" :key="index" class="assistant-diff-line" :class="'assistant-diff-' + line.kind"
        >{{ line.text }}
</span></pre>
        <details>
          <summary>Полный текст</summary>
          <div class="assistant-draft-sides">
            <div><p class="assistant-muted">Было</p><pre>{{ edit.before }}</pre></div>
            <div><p class="assistant-muted">Станет</p><pre>{{ edit.after }}</pre></div>
          </div>
        </details>
      </div>
      <ul v-if="results.length" class="assistant-draft-results" aria-label="Итог применения">
        <li v-for="item in results" :key="item.path" :class="{ 'message error': item.status !== 'applied' }">
          {{ item.path }} — {{ statusText(item) }}
        </li>
      </ul>
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <div v-if="!settled" class="row-actions">
        <button type="button" class="button primary" :disabled="busy || !pending.length" @click="apply()">
          {{ busy ? 'Применение…' : 'Подтвердить правку' }}
        </button>
        <button v-if="failed.length" type="button" class="button" :disabled="busy" @click="apply(failed.map(item => item.path))">
          Повторить сбойные файлы
        </button>
        <button type="button" class="button" :disabled="busy" @click="reject()">Отклонить</button>
      </div>
      <p v-else-if="results.length" role="status">Применение завершено.</p>
    </template>
  </section>
</template>
