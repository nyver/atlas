<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'

const props = defineProps<{
  sessionId: string
  scopeId: string
  generation: number
  mode: 'search' | 'names' | 'filters' | 'tag'
  exactTag?: string
}>()
const emit = defineEmits<{
  close: []
  open: [hit: app.SearchHit, query: string, namesOnly: boolean, exactTag: string]
}>()
const dialog = useTemplateRef('dialog')
const input = useTemplateRef('input')
const options = useTemplateRef('options')
const query = ref('')
const onlyFolder = ref(false)
const results = ref<app.SearchHit[]>([])
const nextCursor = ref('')
const selected = ref(0)
const pending = ref(true)
const partial = ref(false)
const failure = ref('')
const heading = computed(() => props.mode === 'names' ? 'Переход по имени' : 'Поиск по базе')
let stamp = 0
let timer: ReturnType<typeof setTimeout> | undefined
let returnFocus: HTMLElement | null = null
let shownQuery = ''
let shownTag = ''

function refresh() {
  clearTimeout(timer)
  stamp++
  pending.value = true
  timer = setTimeout(() => { void search() }, 150)
}

async function search(cursor = '') {
  const current = ++stamp
  const text = query.value
  const exactTag = props.mode === 'tag' ? (props.exactTag ?? '') : ''
  const requestId = crypto.randomUUID()
  pending.value = true
  failure.value = ''
  try {
    const page = await call(() => bindings.Search({
      sessionId: props.sessionId, requestId, query: text,
      scopeId: onlyFolder.value && !exactTag ? props.scopeId : '', limit: 30, cursor,
      namesOnly: props.mode === 'names', exactTag,
    }))
    if (current !== stamp || page.requestId !== requestId) return
    if (cursor) results.value.push(...page.items)
    else {
      results.value = page.items
      selected.value = 0
    }
    nextCursor.value = page.nextCursor
    partial.value = page.partial
    shownQuery = text
    shownTag = exactTag
  } catch (reason) {
    if (current !== stamp) return
    if (cursor && reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      await search()
      return
    }
    results.value = []
    nextCursor.value = ''
    failure.value = explanation(reason)
  } finally {
    if (current === stamp) pending.value = false
  }
}

watch([query, onlyFolder, () => props.scopeId, () => props.generation, () => props.mode, () => props.exactTag], refresh)
watch(() => props.sessionId, () => emit('close'))

onMounted(() => {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  dialog.value?.showModal()
  input.value?.focus()
  void search()
})
onBeforeUnmount(() => {
  clearTimeout(timer)
  stamp++
  dialog.value?.close()
  returnFocus?.focus()
})

function move(by: number) {
  if (!results.value.length) return
  selected.value = Math.max(0, Math.min(results.value.length - 1, selected.value + by))
  options.value?.children[selected.value]?.scrollIntoView({ block: 'nearest' })
}

function open(hit = results.value[selected.value]) {
  if (hit && shownQuery === query.value && shownTag === (props.mode === 'tag' ? (props.exactTag ?? '') : '') && !failure.value) {
    emit('open', hit, shownQuery, props.mode === 'names', shownTag)
  }
}

function pieces(hit: app.SearchHit) {
  const parts: { text: string; highlighted: boolean }[] = []
  let at = 0
  for (const { start, end } of hit.highlights) {
    if (!Number.isInteger(start) || !Number.isInteger(end) || start < at || end < start || end > hit.snippet.length) continue
    parts.push({ text: hit.snippet.slice(at, start), highlighted: false })
    parts.push({ text: hit.snippet.slice(start, end), highlighted: true })
    at = end
  }
  parts.push({ text: hit.snippet.slice(at), highlighted: false })
  return parts
}
</script>

<template>
  <dialog ref="dialog" class="dialog search-dialog" aria-labelledby="search-title" @cancel.prevent="emit('close')">
    <div class="section-title">
      <h2 id="search-title">{{ heading }}</h2>
      <button type="button" class="ghost" aria-label="Закрыть поиск" @click="emit('close')">×</button>
    </div>
    <input
      ref="input" v-model="query" class="search-input" aria-label="Запрос поиска"
      :placeholder="mode === 'names' ? 'Имя файла' : 'Текст, имя или фильтры'"
      autocomplete="off" maxlength="512"
      @keydown.down.prevent="move(1)" @keydown.up.prevent="move(-1)"
      @keydown.enter.prevent="event => { if (!event.isComposing) open() }"
    >
    <div class="search-controls">
      <label v-if="scopeId && mode !== 'tag'"><input v-model="onlyFolder" type="checkbox"> В выбранной папке</label>
      <span v-if="mode === 'tag'" class="search-exact-tag">Тег <strong>#{{ exactTag }}</strong></span>
      <span v-if="mode === 'filters'">Фильтры <code>path:</code> <code>tag:</code> <code>status:</code> <code>type:</code></span>
    </div>
    <p v-if="pending" class="search-message" role="status">Поиск…</p>
    <p v-else-if="failure" class="search-message" role="alert">{{ failure }}</p>
    <p v-else-if="!results.length" class="search-message" role="status">Совпадений нет.</p>
    <p v-else-if="partial" class="search-message" role="status">Частичная выдача. Индекс сверяется с диском.</p>
    <p v-else-if="!query && mode !== 'tag'" class="search-message">Недавние документы</p>
    <ul ref="options" class="search-results" aria-label="Результаты поиска">
      <li v-for="(hit, position) in results" :key="hit.fileId">
        <button type="button" class="search-result" :class="{ 'search-selected': position === selected }" @click="open(hit)">
          <strong>{{ hit.title }}</strong>
          <span class="result-path">{{ hit.path }} · строка {{ hit.line }}<span v-if="hit.totalMatchingSections > 1"> · {{ hit.totalMatchingSections }} секц.</span></span>
          <span v-if="hit.heading && hit.heading !== hit.title" class="result-heading">{{ hit.heading }}</span>
          <span v-if="hit.snippet" class="result-snippet">
            <template v-for="(part, partIndex) in pieces(hit)" :key="partIndex">
              <mark v-if="part.highlighted">{{ part.text }}</mark><template v-else>{{ part.text }}</template>
            </template>
          </span>
        </button>
      </li>
    </ul>
    <button v-if="nextCursor" type="button" class="ghost" :disabled="pending" @click="search(nextCursor)">Показать ещё</button>
    <button v-if="failure" type="button" class="ghost" :disabled="pending" @click="search()">Повторить поиск</button>
  </dialog>
</template>
