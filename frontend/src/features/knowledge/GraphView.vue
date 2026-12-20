<script setup lang="ts">
import { computed, onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, call, explanation, type app } from '../../bridge'
import { fields, invalidOverview, snapshot, useOverviewRead } from './overviewRead'
import GraphCanvas from './GraphCanvas.vue'

const props = defineProps<{
  sessionId: string
  generation: number
  indexKey: string
  updating: boolean
  folders: { id: string; path: string }[]
  centerId?: string
  centerPath?: string
}>()
const emit = defineEmits<{ close: []; open: [fileId: string] }>()
const title = useTemplateRef('title')
const scopeId = ref('')
const centerId = ref(props.centerId ?? '')
const depth = ref(1)
const exactTag = ref('')
const relation = ref('')
const data = ref<app.GraphResponse>()
const loading = ref(false)
const failure = ref('')
const spotlight = ref('')
const term = ref('')
const request = useOverviewRead()

const filtered = computed(() => {
  const search = term.value.trim().toLocaleLowerCase()
  return data.value?.nodes.filter(node => (node.title + '\n' + node.path).toLocaleLowerCase().includes(search)) ?? []
})
const degrees = computed(() => {
  const result = new Map<string, { incoming: number; outgoing: number }>()
  for (const node of data.value?.nodes ?? []) result.set(node.fileId, { incoming: 0, outgoing: 0 })
  for (const edge of data.value?.edges ?? []) {
    const from = result.get(edge.fromId)
    const to = result.get(edge.toId)
    if (from && to) {
      from.outgoing++
      to.incoming++
    }
  }
  return result
})
const centerLabel = computed(() => {
  if (!centerId.value) return ''
  const node = data.value?.nodes.find(item => item.fileId === centerId.value)
  return node?.path || props.centerPath || 'текущая заметка'
})

async function load(clear = false) {
  if (clear) {
    data.value = undefined
    spotlight.value = ''
  }
  const folder = scopeId.value
  const center = centerId.value
  const graphDepth = center ? depth.value : 0
  const tag = exactTag.value.trim()
  const linkType = relation.value
  loading.value = true
  failure.value = ''
  await request.run(props.sessionId, async req => {
    const payload = await call(() => bindings.KnowledgeGraph({
      ...req, scopeId: folder, centerId: center, depth: graphDepth, exactTag: tag, relation: linkType,
    }))
    const value: unknown = payload
    if (!snapshot(value) || typeof value.limited !== 'boolean' ||
      !Array.isArray(value.nodes) || !value.nodes.every(item => fields(item, 'fileId', 'path', 'title')) ||
      !Array.isArray(value.edges) || !value.edges.every(item => fields(item, 'fromId', 'toId'))) invalidOverview()
    return payload
  }, result => {
    loading.value = false
    if (result.generation >= props.generation) data.value = result
  }, reason => {
    loading.value = false
    data.value = undefined
    failure.value = explanation(reason)
  })
}

watch([() => props.sessionId, scopeId, centerId, depth, exactTag, relation], () => { void load(true) }, { immediate: true })
watch(() => props.centerId, next => {
  const value = next ?? ''
  if (value !== centerId.value) centerId.value = value
})
watch([() => props.generation, () => props.indexKey], () => { void load() })
watch(() => props.folders, folders => {
  if (scopeId.value && !folders.some(folder => folder.id === scopeId.value)) scopeId.value = ''
})
onMounted(() => title.value?.focus())

function resetFilters() {
  scopeId.value = ''
  exactTag.value = ''
  relation.value = ''
}

function clearCenter() {
  centerId.value = ''
}
</script>

<template>
  <section class="knowledge-view graph-view" aria-labelledby="knowledge-graph-title">
    <header class="knowledge-header">
      <h1 id="knowledge-graph-title" ref="title" tabindex="-1">Граф связей</h1>
      <button type="button" class="ghost" aria-label="Закрыть граф" @click="emit('close')">×</button>
    </header>
    <div class="knowledge-toolbar">
      <span v-if="centerId" class="knowledge-center">Окрестность: <strong>{{ centerLabel }}</strong></span>
      <label v-if="centerId">Глубина
        <select v-model.number="depth" aria-label="Глубина графа">
          <option :value="1">1</option>
          <option :value="2">2</option>
          <option :value="3">3</option>
        </select>
      </label>
      <button v-if="centerId" type="button" class="ghost" @click="clearCenter">Вся база</button>
      <label>Область
        <select v-model="scopeId" aria-label="Область">
          <option value="">Вся база</option>
          <option v-for="folder in folders" :key="folder.id" :value="folder.id">{{ folder.path }}</option>
        </select>
      </label>
      <label>Тег
        <input v-model="exactTag" aria-label="Точный тег" placeholder="точный тег" autocomplete="off" maxlength="256">
      </label>
      <label>Тип связи
        <select v-model="relation" aria-label="Тип связи">
          <option value="">Все типы</option>
          <option value="wiki">wiki</option>
          <option value="markdown">Markdown</option>
          <option value="embed">Вложение</option>
          <option value="property">Свойство</option>
        </select>
      </label>
      <button type="button" class="ghost" @click="resetFilters">Сбросить фильтры</button>
      <span v-if="data?.nodes.length" class="knowledge-count">{{ data.nodes.length }} документов · {{ data.edges.length }} связей</span>
    </div>
    <p v-if="failure" class="knowledge-state" role="alert">
      {{ failure }} <button type="button" class="link-button" @click="load()">Повторить</button>
    </p>
    <p v-else-if="loading && !data" class="knowledge-state" role="status">Загрузка графа…</p>
    <template v-else-if="data">
      <p v-if="data.limited" class="knowledge-state" role="status">
        Показана часть графа. Действует ограничение 500 узлов и 2 500 стрелок. Сузьте область или фильтры.
      </p>
      <p v-if="updating || loading" class="knowledge-state" role="status">Граф обновляется…</p>
      <p v-else-if="data.partial" class="knowledge-state" role="status">В индексе доступны частичные данные.</p>
      <p v-if="!data.nodes.length" class="knowledge-state" role="status">В этой области нет индексированных документов.</p>
      <div v-else class="graph-content">
        <GraphCanvas :nodes="data.nodes" :edges="data.edges" :spotlight="spotlight" :center-id="centerId" @open="emit('open', $event)" />
        <div class="graph-documents" aria-label="Узлы графа">
          <label class="sr-only" for="find-graph-document">Найти узел</label>
          <input id="find-graph-document" v-model="term" placeholder="Найти узел">
          <p v-if="!filtered.length">Совпадений нет.</p>
          <ul v-else>
            <li v-for="node in filtered" :key="node.fileId">
              <button type="button" @focus="spotlight = node.fileId" @blur="spotlight = ''" @click="emit('open', node.fileId)">
                <strong>{{ node.title || node.path }}</strong>
                <span>{{ node.path }}</span>
                <small>← {{ degrees.get(node.fileId)?.incoming ?? 0 }} вход. · → {{ degrees.get(node.fileId)?.outgoing ?? 0 }} исход.<template v-if="node.fileId === centerId"> · центр</template></small>
              </button>
            </li>
          </ul>
        </div>
      </div>
    </template>
  </section>
</template>
