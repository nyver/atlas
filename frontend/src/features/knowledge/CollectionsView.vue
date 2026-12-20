<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'
import { fields, invalidOverview, snapshot, useOverviewRead } from './overviewRead'
import { useNavigation } from '../navigation/store'

const props = defineProps<{
  sessionId: string
  generation: number
  indexKey: string
  updating: boolean
}>()
const emit = defineEmits<{ close: []; open: [fileId: string] }>()
type Kind = 'favorites' | 'recent' | 'orphans'
const kind = ref<Kind>('favorites')
const items = ref<app.CollectionItem[]>([])
const nextCursor = ref('')
const loading = ref(false)
const paging = ref(false)
const failure = ref('')
const actionFailure = ref('')
const partial = ref(false)
const request = useOverviewRead()
const nav = useNavigation()
let stamp = 0

const labels: Record<Kind, string> = {
  favorites: 'Избранное', recent: 'Недавние', orphans: 'Без связей',
}
const emptyLabel = computed(() => {
  if (kind.value === 'favorites') return 'В избранном нет заметок.'
  if (kind.value === 'recent') return 'Недавно изменённых заметок нет.'
  return 'Заметок без связей нет.'
})

function isItem(value: unknown): value is app.CollectionItem {
  return fields(value, 'fileId', 'path', 'title', 'revision') && typeof value.available === 'boolean'
}

async function load(reset = true) {
  if (reset) {
    items.value = []
    nextCursor.value = ''
  }
  const current = ++stamp
  const active = kind.value
  const cursor = reset ? '' : nextCursor.value
  if (!reset && !cursor) return
  if (reset) loading.value = true
  else paging.value = true
  failure.value = ''
  actionFailure.value = ''
  await request.run(props.sessionId, async req => {
    let payload: app.CollectionPage
    if (active === 'favorites') payload = await call(() => bindings.FavoritesPage({ ...req, cursor }))
    else if (active === 'recent') payload = await call(() => bindings.RecentDocuments({ ...req, cursor }))
    else payload = await call(() => bindings.OrphanNotes({ ...req, cursor }))
    const value: unknown = payload
    if (!snapshot(value) || !fields(value, 'nextCursor') || !Array.isArray(value.items) || !value.items.every(isItem)) invalidOverview()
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

async function toggleFavorite(item: app.CollectionItem, favorite: boolean) {
  actionFailure.value = ''
  try {
    await nav.setFavorite(kind.value === 'favorites' ? { path: item.path } : { fileId: item.fileId }, favorite)
    if (kind.value === 'favorites' && !favorite) void load(true)
  } catch (reason) {
    actionFailure.value = explanation(reason)
  }
}

watch([() => props.sessionId, kind], () => { void load(true) })
watch([() => props.generation, () => props.indexKey], () => { void load(true) })
onMounted(() => {
  if (nav.sessionId !== props.sessionId) nav.bind(props.sessionId)
  else if (!nav.loaded) void nav.load()
  void load(true)
})
</script>

<template>
  <section class="knowledge-view collections-view" aria-label="Подборки заметок">
    <header class="knowledge-header">
      <h1>Подборки</h1>
      <button type="button" class="ghost" aria-label="Закрыть подборки" @click="emit('close')">×</button>
    </header>
    <div class="knowledge-toolbar" role="tablist" aria-label="Виды подборок">
      <button
        v-for="option in (['favorites', 'recent', 'orphans'] as Kind[])" :key="option"
        type="button" class="ghost" role="tab" :aria-selected="kind === option" @click="kind = option"
      >{{ labels[option] }}</button>
    </div>
    <p v-if="loading" class="knowledge-state" role="status">Загрузка подборки…</p>
    <p v-else-if="failure" class="knowledge-state" role="alert">
      {{ failure }} <button type="button" class="link-button" @click="load(true)">Повторить</button>
    </p>
    <template v-else>
      <p v-if="partial" class="knowledge-state" role="status">
        {{ kind === 'orphans' ? 'Список предварительный: данные индекса неполные.' : 'Данные неполные: часть файлов или индекс недоступны.' }}
      </p>
      <p v-if="updating" class="knowledge-state" role="status">Списки обновляются…</p>
      <p v-if="!items.length" class="knowledge-state" role="status">{{ emptyLabel }}</p>
      <ul v-else class="collection-list" :aria-label="labels[kind]">
        <li v-for="item in items" :key="kind + ':' + item.path">
          <button
            v-if="item.available && item.fileId" type="button" class="link-button"
            @click="emit('open', item.fileId)"
          >{{ item.title || item.path }}</button>
          <span v-else class="collection-unavailable">{{ item.title || item.path }}</span>
          <span class="result-path">{{ item.path }}<template v-if="!item.available"> · недоступна</template></span>
          <button
            v-if="kind === 'favorites'" type="button" class="ghost" :aria-label="'Убрать из избранного ' + item.path"
            @click="toggleFavorite(item, false)"
          >Убрать</button>
          <button
            v-else-if="item.available && item.fileId" type="button" class="ghost"
            :aria-label="(nav.isFavorite(item.path) ? 'Убрать из избранного ' : 'В избранное ') + item.path"
            @click="toggleFavorite(item, !nav.isFavorite(item.path))"
          >{{ nav.isFavorite(item.path) ? '★ В избранном' : '☆ В избранное' }}</button>
        </li>
      </ul>
      <p v-if="actionFailure" class="knowledge-state" role="alert">{{ actionFailure }}</p>
      <button v-if="nextCursor" type="button" class="ghost" :disabled="paging" @click="load(false)">Показать ещё</button>
    </template>
  </section>
</template>
