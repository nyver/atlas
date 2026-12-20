<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'
import { useNavigation } from '../navigation/store'

const props = defineProps<{
  sessionId: string
  scopeId: string
  generation: number
  mode: 'search' | 'names' | 'filters' | 'tag'
  exactTag?: string
  rootId?: string
  folders?: { id: string; path: string }[]
}>()
const emit = defineEmits<{
  close: []
  open: [hit: app.SearchHit, query: string, namesOnly: boolean, exactTag: string]
}>()
const dialog = useTemplateRef('dialog')
const input = useTemplateRef('input')
const options = useTemplateRef('options')
const nameInput = useTemplateRef('nameInput')
const saveToggle = useTemplateRef('saveToggle')
const nav = useNavigation()
const query = ref('')
const onlyFolder = ref(false)
const results = ref<app.SearchHit[]>([])
const nextCursor = ref('')
const selected = ref(0)
const pending = ref(true)
const partial = ref(false)
const failure = ref('')
const savedFailure = ref('')
const activeSaved = ref<app.SavedSearchView>()
const formOpen = ref(false)
const editingId = ref('')
const formName = ref('')
const formError = ref('')
const savingForm = ref(false)
const deletingId = ref('')
const editingScopeValue = ref('root')
const editingScopePath = ref('')
const namesOnly = computed(() => activeSaved.value ? activeSaved.value.namesOnly : props.mode === 'names')
const exactTag = computed(() => activeSaved.value ? (activeSaved.value.exactTag ?? '') :
  props.mode === 'tag' ? (props.exactTag ?? '') : '')
const scopeId = computed(() => {
  if (activeSaved.value) return activeSaved.value.scopeAvailable ? (activeSaved.value.scopeId ?? '') : ''
  return onlyFolder.value && !exactTag.value ? props.scopeId : ''
})
const heading = computed(() => namesOnly.value ? 'Переход по имени' : 'Поиск по базе')
const scopeOptions = computed(() => {
  const list = (props.folders ?? []).map(folder => ({ id: folder.id, path: folder.path }))
  if (editingScopeValue.value !== 'root' && editingScopeValue.value !== 'unavailable' &&
    !list.some(folder => folder.id === editingScopeValue.value)) {
    list.push({ id: editingScopeValue.value, path: editingScopePath.value || activeSaved.value?.scopePath || 'Выбранная папка' })
  }
  return list
})
let stamp = 0
let timer: ReturnType<typeof setTimeout> | undefined
let returnFocus: HTMLElement | null = null
let shownQuery = ''
let shownTag = ''
let shownNamesOnly = false
let shownScope = ''

function refresh() {
  clearTimeout(timer)
  stamp++
  pending.value = true
  timer = setTimeout(() => { void search() }, 150)
}

async function search(cursor = '') {
  const current = ++stamp
  const text = query.value
  const tag = exactTag.value
  const names = namesOnly.value
  const scope = scopeId.value
  if (activeSaved.value && !activeSaved.value.scopeAvailable) {
    results.value = []
    nextCursor.value = ''
    pending.value = false
    failure.value = `Область сохранённого поиска недоступна: ${activeSaved.value.scopePath || 'папка удалена'}. Исправьте сохранённый поиск.`
    return
  }
  const requestId = crypto.randomUUID()
  pending.value = true
  failure.value = ''
  try {
    const page = await call(() => bindings.Search({
      sessionId: props.sessionId, requestId, query: text,
      scopeId: scope, limit: 30, cursor,
      namesOnly: names, exactTag: tag,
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
    shownTag = tag
    shownNamesOnly = names
    shownScope = scope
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

watch([query, onlyFolder, () => props.scopeId, () => props.generation, () => props.mode, () => props.exactTag], () => {
  if (activeSaved.value && !activeSaved.value.scopeAvailable) {
    clearTimeout(timer)
    stamp++
    pending.value = false
    return
  }
  refresh()
})
watch([() => props.mode, () => props.exactTag], () => {
  activeSaved.value = undefined
})
watch(() => props.sessionId, () => emit('close'))

onMounted(() => {
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  dialog.value?.showModal()
  input.value?.focus()
  if (nav.sessionId !== props.sessionId) nav.bind(props.sessionId)
  else if (!nav.loaded) void nav.load()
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
  if (hit && shownQuery === query.value && shownTag === exactTag.value &&
    shownNamesOnly === namesOnly.value && shownScope === scopeId.value && !failure.value) {
    emit('open', hit, shownQuery, shownNamesOnly, shownTag)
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

function runSaved(item: app.SavedSearchView) {
  savedFailure.value = ''
  activeSaved.value = item
  query.value = item.query
  onlyFolder.value = false
  if (!item.scopeAvailable) {
    clearTimeout(timer)
    stamp++
    pending.value = false
    results.value = []
    nextCursor.value = ''
    failure.value = `Область сохранённого поиска недоступна: ${item.scopePath || 'папка удалена'}. Исправьте сохранённый поиск.`
    return
  }
  refresh()
}

function openCreateForm() {
  formError.value = ''
  savedFailure.value = ''
  editingId.value = ''
  formName.value = ''
  editingScopePath.value = activeSaved.value?.scopePath ?? ''
  if (activeSaved.value && !activeSaved.value.scopeAvailable) {
    editingScopeValue.value = 'root'
  } else if (activeSaved.value) {
    editingScopeValue.value = activeSaved.value.scopeId || 'root'
  } else {
    editingScopeValue.value = onlyFolder.value && props.scopeId ? props.scopeId : 'root'
  }
  formOpen.value = true
  void nextTick(() => nameInput.value?.focus())
}

function editSaved(item: app.SavedSearchView) {
  savedFailure.value = ''
  formError.value = ''
  editingId.value = item.id
  formName.value = item.name
  activeSaved.value = item
  query.value = item.query
  onlyFolder.value = false
  editingScopePath.value = item.scopePath ?? ''
  editingScopeValue.value = item.scopeAvailable ? (item.scopeId || 'root') : 'unavailable'
  formOpen.value = true
  if (item.scopeAvailable) refresh()
  void nextTick(() => nameInput.value?.focus())
}

function closeForm() {
  formOpen.value = false
  formError.value = ''
  void nextTick(() => saveToggle.value?.focus())
}

async function submitForm() {
  const name = formName.value.trim()
  if (!name) {
    formError.value = 'Укажите имя сохранённого поиска.'
    nameInput.value?.focus()
    return
  }
  let selectedScopeId = ''
  let selectedScopePath = ''
  if (editingScopeValue.value === 'unavailable') {
    selectedScopePath = editingScopePath.value
  } else if (editingScopeValue.value !== 'root') {
    selectedScopeId = editingScopeValue.value
  } else if (props.rootId) {
    selectedScopeId = props.rootId
  }
  savingForm.value = true
  formError.value = ''
  try {
    await nav.saveSearch({
      id: editingId.value, name, query: query.value, namesOnly: namesOnly.value,
      exactTag: exactTag.value, scopeId: selectedScopeId, scopePath: selectedScopePath,
    })
    const savedId = editingId.value
    formOpen.value = false
    editingId.value = ''
    if (savedId) {
      const updated = nav.searches.find(item => item.id === savedId)
      if (updated) activeSaved.value = updated
    }
  } catch (reason) {
    formError.value = explanation(reason)
  } finally {
    savingForm.value = false
  }
}

async function removeSaved(item: app.SavedSearchView) {
  savedFailure.value = ''
  deletingId.value = item.id
  try {
    await nav.deleteSearch(item.id)
    if (activeSaved.value?.id === item.id) {
      activeSaved.value = undefined
      results.value = []
      nextCursor.value = ''
      void search()
    }
    if (editingId.value === item.id) formOpen.value = false
  } catch (reason) {
    savedFailure.value = explanation(reason)
  } finally {
    deletingId.value = ''
  }
}
</script>

<template>
  <dialog ref="dialog" class="dialog search-dialog" aria-labelledby="search-title" @cancel.prevent="emit('close')">
    <div class="section-title">
      <h2 id="search-title">{{ heading }}</h2>
      <button type="button" class="ghost" aria-label="Закрыть поиск" @click="emit('close')">×</button>
    </div>
    <section class="saved-searches" aria-label="Сохранённые поиски">
      <div class="saved-searches-header">
        <h3>Сохранённые поиски</h3>
        <button ref="saveToggle" type="button" class="ghost" :disabled="!nav.sessionId" @click="openCreateForm">Сохранить поиск</button>
      </div>
      <p v-if="nav.loading" role="status">Загрузка сохранённых поисков…</p>
      <p v-else-if="nav.error" role="alert">
        {{ nav.error }} <button type="button" class="link-button" @click="nav.load()">Повторить список</button>
      </p>
      <p v-else-if="!nav.searches.length">Сохранённых поисков нет.</p>
      <ul v-else class="saved-search-list">
        <li v-for="item in nav.searches" :key="item.id">
          <button type="button" class="link-button saved-search-run" @click="runSaved(item)">{{ item.name }}</button>
          <span v-if="item.scopePath" class="result-path">
            {{ item.scopePath }}<span v-if="!item.scopeAvailable"> · область недоступна</span>
          </span>
          <button type="button" class="ghost" :aria-label="'Изменить ' + item.name" @click="editSaved(item)">Изменить</button>
          <button
            type="button" class="ghost" :aria-label="'Удалить ' + item.name" :disabled="deletingId === item.id"
            @click="removeSaved(item)"
          >Удалить</button>
        </li>
      </ul>
      <p v-if="savedFailure" role="alert">{{ savedFailure }}</p>
      <form v-if="formOpen" class="saved-search-form" @submit.prevent="submitForm">
        <label>Имя поиска
          <input ref="nameInput" v-model="formName" aria-label="Имя сохранённого поиска" maxlength="200" autocomplete="off">
        </label>
        <label>Область
          <select v-model="editingScopeValue" aria-label="Область сохранённого поиска">
            <option value="root">Вся база</option>
            <option v-for="folder in scopeOptions" :key="folder.id" :value="folder.id">{{ folder.path }}</option>
            <option v-if="editingScopeValue === 'unavailable' || editingScopePath && !scopeOptions.some(folder => folder.id === editingScopeValue)" value="unavailable">
              {{ editingScopePath }} (недоступна)
            </option>
          </select>
        </label>
        <p v-if="editingScopeValue === 'unavailable'" role="status">Прежняя область недоступна. Выберите другую папку или всю базу.</p>
        <p v-if="formError" role="alert">{{ formError }}</p>
        <div class="row-actions">
          <button type="submit" class="button primary" :disabled="savingForm">{{ savingForm ? 'Сохранение…' : 'Сохранить' }}</button>
          <button type="button" class="ghost" @click="closeForm">Отмена</button>
        </div>
      </form>
    </section>
    <input
      ref="input" v-model="query" class="search-input" aria-label="Запрос поиска"
      :placeholder="mode === 'names' ? 'Имя файла' : 'Текст, имя или фильтры'"
      autocomplete="off" maxlength="512"
      @keydown.down.prevent="move(1)" @keydown.up.prevent="move(-1)"
      @keydown.enter.prevent="event => { if (!event.isComposing) open() }"
    >
    <div class="search-controls">
      <label v-if="scopeId && !activeSaved && !exactTag && mode !== 'tag'"><input v-model="onlyFolder" type="checkbox"> В выбранной папке</label>
      <span v-if="activeSaved" class="search-exact-tag">Область <strong>{{ activeSaved.scopePath || 'Вся база' }}</strong><span v-if="!activeSaved.scopeAvailable"> · недоступна</span></span>
      <span v-if="exactTag" class="search-exact-tag">Тег <strong>#{{ exactTag }}</strong></span>
      <span v-if="mode === 'filters'">Фильтры <code>path:</code> <code>tag:</code> <code>status:</code> <code>type:</code></span>
    </div>
    <p v-if="pending" class="search-message" role="status">Поиск…</p>
    <p v-else-if="failure" class="search-message" role="alert">{{ failure }}</p>
    <p v-else-if="!results.length" class="search-message" role="status">Совпадений нет.</p>
    <p v-else-if="partial" class="search-message" role="status">Частичная выдача. Индекс сверяется с диском.</p>
    <p v-else-if="!query && !exactTag" class="search-message">Недавние документы</p>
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
    <button v-if="failure && !(activeSaved && !activeSaved.scopeAvailable)" type="button" class="ghost" :disabled="pending" @click="search()">Повторить поиск</button>
  </dialog>
</template>
