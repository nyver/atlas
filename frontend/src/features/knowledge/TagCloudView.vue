<script setup lang="ts">
import { onMounted, ref, useTemplateRef, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type index } from '../../bridge'
import { fields, invalidOverview, snapshot, useOverviewRead, whole } from './overviewRead'

const props = defineProps<{ sessionId: string; generation: number; indexKey: string; updating: boolean }>()
const emit = defineEmits<{ close: []; tag: [key: string] }>()
const title = useTemplateRef('title')
const data = ref<Pick<index.TagPage, 'items' | 'generation' | 'partial' | 'nextCursor'>>()
const loading = ref(false)
const failure = ref('')
const request = useOverviewRead()

function load(cursor = '') {
  loading.value = true
  failure.value = ''
  void request.run(props.sessionId, async req => {
    const payload = await call(() => bindings.TagCloud({ ...req, cursor }))
    const value: unknown = payload
    if (!snapshot(value) || typeof value.nextCursor !== 'string' || !Array.isArray(value.items) ||
      !value.items.every(item => fields(item, 'key') && item.key !== '' && whole(item.documents))) invalidOverview()
    return payload
  }, result => {
    loading.value = false
    if (result.generation < props.generation) return
    if (cursor && result.generation !== data.value?.generation) {
      load()
      return
    }
    data.value = cursor && data.value ? { ...result, items: [...data.value.items, ...result.items] } : result
  }, reason => {
    if (cursor && reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      load()
      return
    }
    loading.value = false
    if (!cursor) data.value = undefined
    failure.value = explanation(reason)
  })
}

function weight(count: number) {
  const max = data.value?.items[0]?.documents ?? count
  return 0.9 + 1.15 * Math.log1p(count) / Math.log1p(Math.max(2, max))
}

watch([() => props.generation, () => props.indexKey], () => load())
watch(() => props.sessionId, () => { data.value = undefined; load() }, { immediate: true })
onMounted(() => title.value?.focus())
</script>

<template>
  <section class="knowledge-view tag-view" aria-labelledby="knowledge-tags-title">
    <header class="knowledge-header">
      <h1 id="knowledge-tags-title" ref="title" tabindex="-1">Облако тегов</h1>
      <button type="button" class="ghost" aria-label="Закрыть облако" @click="emit('close')">×</button>
    </header>
    <p v-if="failure" class="knowledge-state" role="alert">
      {{ failure }} <button type="button" class="link-button" @click="load(data?.nextCursor)">Повторить</button>
    </p>
    <p v-else-if="loading && !data" class="knowledge-state" role="status">Загрузка тегов…</p>
    <p v-else-if="updating || loading" class="knowledge-state" role="status">Теги обновляются…</p>
    <p v-else-if="data?.partial" class="knowledge-state" role="status">В индексе доступны частичные данные.</p>
    <p v-else-if="data && !data.items.length" class="knowledge-state" role="status">В базе нет тегов.</p>
    <ul v-if="data?.items.length" class="tag-cloud" aria-label="Теги базы">
      <li v-for="item in data.items" :key="item.key">
        <button type="button" class="tag-chip" :style="{ fontSize: weight(item.documents) + 'rem' }" @click="emit('tag', item.key)">
          #{{ item.key }} <span>{{ item.documents }}</span>
        </button>
      </li>
    </ul>
    <button v-if="data?.nextCursor" type="button" class="button tag-more" :disabled="loading" @click="load(data.nextCursor)">Показать ещё теги</button>
  </section>
</template>
