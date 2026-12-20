<script setup lang="ts">
import { ref, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'
import { fields, invalidOverview, record, snapshot, useOverviewRead, whole } from './overviewRead'

const props = defineProps<{
  sessionId: string
  generation: number
  indexKey: string
  updating: boolean
}>()
const emit = defineEmits<{ close: []; open: [fileId: string, revision: string, line: number] }>()
const state = ref('')
const items = ref<app.ProblemItemView[]>([])
const nextCursor = ref('')
const loading = ref(false)
const paging = ref(false)
const failure = ref('')
const partial = ref(false)
const request = useOverviewRead()
const candidatesFor = ref('')
const candidates = ref<app.LinkedTarget[]>([])
const candidatesLoading = ref(false)
const candidatesFailure = ref('')
let stamp = 0
let candidateStamp = 0

const stateLabels: Record<string, string> = {
  missing: 'Цель отсутствует',
  missing_anchor: 'Раздел отсутствует',
  ambiguous: 'Несколько целей',
  blocked: 'Путь недоступен',
}

function isProblem(value: unknown): value is app.ProblemItemView {
  return fields(value, 'linkId', 'fileId', 'path', 'revision', 'target', 'label', 'relation', 'state', 'snippet') &&
    whole(value.line) && typeof value.wiki === 'boolean'
}

async function load(reset = true) {
  if (reset) {
    items.value = []
    nextCursor.value = ''
    candidatesFor.value = ''
    candidates.value = []
  }
  const current = ++stamp
  const cursor = reset ? '' : nextCursor.value
  if (!reset && !cursor) return
  if (reset) loading.value = true
  else paging.value = true
  failure.value = ''
  await request.run(props.sessionId, async req => {
    const payload = await call(() => bindings.LinkProblems({ ...req, state: state.value, cursor }))
    const value: unknown = payload
    if (!snapshot(value) || !fields(value, 'nextCursor') || !Array.isArray(value.items) || !value.items.every(isProblem)) invalidOverview()
    return payload
  }, result => {
    loading.value = false
    paging.value = false
    if (current !== stamp || result.generation < props.generation) return
    items.value = reset ? result.items : [...items.value, ...result.items]
    nextCursor.value = result.nextCursor
    partial.value = result.partial
  }, reason => {
    loading.value = false
    paging.value = false
    if (current !== stamp) return
    if (!reset && reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      void load(true)
      return
    }
    failure.value = explanation(reason)
  })
}

async function showCandidates(item: app.ProblemItemView) {
  if (candidatesFor.value === item.linkId) {
    candidatesFor.value = ''
    candidates.value = []
    return
  }
  const current = ++candidateStamp
  candidatesFor.value = item.linkId
  candidates.value = []
  candidatesFailure.value = ''
  candidatesLoading.value = true
  try {
    const response: unknown = await call(() => bindings.ResolveDocumentLink({
      sessionId: props.sessionId, fromId: item.fileId, target: item.target, wiki: item.wiki,
    }))
    if (current !== candidateStamp || candidatesFor.value !== item.linkId) return
    if (!record(response) || typeof response.state !== 'string' || !Array.isArray(response.candidates) ||
      !response.candidates.every(candidate => record(candidate) && record(candidate.node) &&
        fields(candidate.node, 'id', 'path') && fields(candidate, 'revision') && whole(candidate.line))) invalidOverview()
    candidates.value = response.candidates as app.LinkedTarget[]
  } catch (reason) {
    if (current === candidateStamp && candidatesFor.value === item.linkId) candidatesFailure.value = explanation(reason)
  } finally {
    if (current === candidateStamp) candidatesLoading.value = false
  }
}

watch([() => props.sessionId, state], () => { void load(true) })
watch([() => props.generation, () => props.indexKey], () => { void load(true) })
watch(() => props.sessionId, () => { candidateStamp++ })
void load(true)
</script>

<template>
  <section class="knowledge-view problems-view" aria-label="Центр проблем ссылок">
    <header class="knowledge-header">
      <h1>Проблемы ссылок</h1>
      <button type="button" class="ghost" aria-label="Закрыть проблемы" @click="emit('close')">×</button>
    </header>
    <div class="knowledge-toolbar">
      <label>Вид проблемы
        <select v-model="state" aria-label="Вид проблемы">
          <option value="">Все проблемы</option>
          <option value="missing">Цель отсутствует</option>
          <option value="missing_anchor">Раздел отсутствует</option>
          <option value="ambiguous">Несколько целей</option>
        </select>
      </label>
      <span v-if="items.length" class="knowledge-count">{{ items.length }} проблем</span>
    </div>
    <p v-if="loading" class="knowledge-state" role="status">Загрузка проблем…</p>
    <p v-else-if="failure" class="knowledge-state" role="alert">
      {{ failure }} <button type="button" class="link-button" @click="load(true)">Повторить</button>
    </p>
    <template v-else>
      <p v-if="partial" class="knowledge-state" role="status">Список неполный: часть исходников недоступна.</p>
      <p v-if="updating" class="knowledge-state" role="status">Проблемы обновляются…</p>
      <p v-if="!items.length" class="knowledge-state" role="status">Проблем ссылок нет.</p>
      <ul v-else class="problem-list" aria-label="Проблемы ссылок">
        <li v-for="item in items" :key="item.linkId">
          <strong>{{ item.path }} · строка {{ item.line }}</strong>
          <span>{{ stateLabels[item.state] || item.state }}</span>
          <span class="result-path">Цель: {{ item.target }}</span>
          <small v-if="item.snippet">{{ item.snippet }}</small>
          <div class="row-actions">
            <button type="button" class="link-button" @click="emit('open', item.fileId, item.revision, item.line)">Открыть строку</button>
            <button
              v-if="item.state === 'ambiguous'" type="button" class="ghost"
              :aria-expanded="candidatesFor === item.linkId" @click="showCandidates(item)"
            >Кандидаты</button>
          </div>
          <div v-if="candidatesFor === item.linkId" class="problem-candidates" role="region" aria-label="Кандидаты цели">
            <p v-if="candidatesLoading" role="status">Проверка кандидатов…</p>
            <p v-else-if="candidatesFailure" role="alert">{{ candidatesFailure }}</p>
            <p v-else-if="!candidates.length" role="status">Подходящих кандидатов нет.</p>
            <ul v-else>
              <li v-for="candidate in candidates" :key="candidate.node.id + ':' + candidate.line">
                <button
                  type="button" class="link-button"
                  @click="emit('open', candidate.node.id, candidate.revision, candidate.line)"
                >{{ candidate.node.path }}<span v-if="candidate.line"> · строка {{ candidate.line }}</span></button>
              </li>
            </ul>
          </div>
        </li>
      </ul>
      <button v-if="nextCursor" type="button" class="ghost" :disabled="paging" @click="load(false)">Показать ещё</button>
    </template>
  </section>
</template>
