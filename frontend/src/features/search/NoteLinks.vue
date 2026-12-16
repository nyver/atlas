<script setup lang="ts">
import { ref, watch } from 'vue'
import { bindings, call, explanation, type app } from '../../bridge'

const props = defineProps<{ sessionId: string; fileId: string; generation: number; revision: string }>()
const emit = defineEmits<{
  close: []
  heading: [line: number]
  backlink: [link: app.Backlink]
}>()
const data = ref<app.NoteInfo>()
const failure = ref('')
const loading = ref(false)
const labels: Record<string, string> = {
  missing: 'Цель отсутствует',
  ambiguous: 'Несколько целей',
  blocked: 'Путь недоступен',
  missing_anchor: 'Раздел отсутствует',
}

watch([() => props.sessionId, () => props.fileId, () => props.generation], async (_, __, onCleanup) => {
  let live = true
  onCleanup(() => { live = false })
  const { sessionId, fileId } = props
  data.value = undefined
  failure.value = ''
  loading.value = true
  try {
    const result = await call(() => bindings.Backlinks({ sessionId, fileId }))
    if (live) data.value = result
  } catch (reason) {
    if (live) failure.value = explanation(reason)
  } finally {
    if (live) loading.value = false
  }
}, { immediate: true })
</script>

<template>
  <aside class="note-links" aria-label="Сведения о документе">
    <div class="section-title"><h2>Сведения</h2><button class="ghost" aria-label="Закрыть сведения" @click="emit('close')">×</button></div>
    <p v-if="loading" role="status">Загрузка…</p>
    <p v-else-if="failure" role="alert">{{ failure }}</p>
    <p v-else-if="!data?.revision || data.revision !== revision" role="status">Сведения обновляются.</p>
    <template v-else>
      <details open>
        <summary>Свойства</summary>
        <p v-if="data.properties.invalid" role="status">Ошибка в заголовке YAML.</p>
        <dl v-else>
          <template v-if="data.properties.title"><dt>Название</dt><dd>{{ data.properties.title }}</dd></template>
          <template v-if="data.properties.kind"><dt>Тип</dt><dd>{{ data.properties.kind }}</dd></template>
          <template v-if="data.properties.status"><dt>Статус</dt><dd>{{ data.properties.status }}</dd></template>
          <template v-if="data.properties.owner"><dt>Ответственный</dt><dd>{{ data.properties.owner }}</dd></template>
          <template v-if="data.properties.systems?.length"><dt>Системы</dt><dd>{{ data.properties.systems.join(', ') }}</dd></template>
          <template v-if="data.properties.reviewOn"><dt>Дата пересмотра</dt><dd>{{ data.properties.reviewOn }}</dd></template>
          <template v-if="data.properties.aliases?.length"><dt>Псевдонимы</dt><dd>{{ data.properties.aliases.join(', ') }}</dd></template>
          <template v-if="data.properties.tags?.length"><dt>Теги</dt><dd>{{ data.properties.tags.join(', ') }}</dd></template>
        </dl>
      </details>
      <details v-if="data.headings.length" open>
        <summary>Оглавление</summary>
        <ul class="link-items">
          <li v-for="item in data.headings" :key="item.line">
            <button type="button" class="link-button" @click="emit('heading', item.line)">{{ item.title }}</button>
          </li>
        </ul>
      </details>
      <details open>
        <summary>Входящие связи</summary>
        <p v-if="!data.backlinks.length">Входящих ссылок нет.</p>
        <ul v-else class="link-items">
          <li v-for="(item, position) in data.backlinks" :key="position">
            <button type="button" class="link-button" @click="emit('backlink', item)">{{ item.path }} · {{ item.line }}</button>
            <small>{{ item.label || item.snippet }}</small>
          </li>
        </ul>
      </details>
      <details open>
        <summary>Проблемы связей</summary>
        <p v-if="!data.problems.length">Проблем нет.</p>
        <ul v-else class="link-items">
          <li v-for="(item, position) in data.problems" :key="position">
            <button type="button" class="link-button" @click="emit('heading', item.line)">{{ item.target }} · {{ item.line }}</button>
            <small>{{ labels[item.state] || item.state }}</small>
          </li>
        </ul>
      </details>
    </template>
  </aside>
</template>
