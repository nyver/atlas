<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { bindings, BridgeError, call, explanation, type app, type index } from '../../bridge'
import { fields, invalidOverview, record, snapshot, useOverviewRead, whole } from '../knowledge/overviewRead'
import OutlineTree from './OutlineTree.vue'

const props = defineProps<{
  sessionId: string; fileId: string; generation: number; revision: string; indexKey: string; updating: boolean; dirty: boolean
}>()
const emit = defineEmits<{
  close: []
  heading: [line: number, revision: string]
  backlink: [link: app.Backlink]
  outgoing: [link: index.LinkItem]
  tag: [key: string]
}>()
const data = ref<app.NoteInfo>()
const failure = ref('')
const pageFailure = ref('')
const loading = ref(false)
const paging = ref(false)
const request = useOverviewRead()
const labels: Record<string, string> = {
  missing: 'Цель отсутствует',
  ambiguous: 'Несколько целей',
  blocked: 'Путь недоступен',
  missing_anchor: 'Раздел отсутствует',
}
type Outline = { title: string; line: number; level: number; children: Outline[] }
const outline = computed(() => {
  const tree: Outline[] = []
  const parents: Outline[] = []
  for (const heading of data.value?.headings ?? []) {
    while (parents.length && parents[parents.length - 1].level >= heading.level) parents.pop()
    const item = { ...heading, children: [] }
    const parent = parents[parents.length - 1]
    const branch = parent ? parent.children : tree
    branch.push(item)
    parents.push(item)
  }
  return tree
})
const canJump = computed(() => !props.dirty && data.value?.revision === props.revision)

function isLink(item: unknown) {
  return fields(item, 'path', 'label', 'target', 'state', 'revision', 'snippet', 'relation') && whole(item.line) && typeof item.wiki === 'boolean'
}

function isExternal(target: string) {
  return /^(?:[a-z][a-z\d+.-]*:|\/\/)/i.test(target.trim())
}

function load() {
  loading.value = true
  paging.value = false
  failure.value = ''
  pageFailure.value = ''
  data.value = undefined
  const fileId = props.fileId
  void request.run(props.sessionId, async req => {
    const payload = await call(() => bindings.Backlinks({ ...req, fileId }))
    const value: unknown = payload
    if (!snapshot(value) || !fields(value, 'revision', 'incomingCursor', 'outgoingCursor') || !record(value.properties) ||
      !Array.isArray(value.headings) || !value.headings.every(item => fields(item, 'title') && whole(item.line) && whole(item.level)) ||
      !Array.isArray(value.backlinks) || !value.backlinks.every(item => isLink(item) && fields(item, 'fileId')) ||
      !Array.isArray(value.outgoing) || !value.outgoing.every(isLink) ||
      !Array.isArray(value.tags) || !value.tags.every(tag => typeof tag === 'string') ||
      !['aliases', 'systems'].every(key => {
        const property = payload.properties[key as 'aliases' | 'systems']
        return property == null || (Array.isArray(property) && property.every(item => typeof item === 'string'))
      })) invalidOverview()
    return payload
  }, result => {
    loading.value = false
    if (result.generation >= props.generation) data.value = result
  }, reason => {
    loading.value = false
    failure.value = explanation(reason)
  })
}

function more(incoming: boolean) {
  const current = data.value
  if (!current) return
  const cursor = incoming ? current.incomingCursor : current.outgoingCursor
  if (!cursor) return
  paging.value = true
  pageFailure.value = ''
  const fileId = props.fileId
  const revision = current.revision
  void request.run(props.sessionId, async req => {
    const payload = await call(() => bindings.NoteLinksPage({ ...req, fileId, revision, cursor, incoming }))
    const value: unknown = payload
    if (!snapshot(value) || !fields(value, 'nextCursor', 'revision') ||
      !Array.isArray(value.items) || !value.items.every(item => isLink(item) && fields(item, 'fileId'))) invalidOverview()
    return payload
  }, page => {
    paging.value = false
    if (page.generation !== current.generation || page.revision !== current.revision) {
      load()
      return
    }
    if (incoming) {
      current.backlinks.push(...page.items)
      current.incomingCursor = page.nextCursor
    } else {
      current.outgoing.push(...page.items)
      current.outgoingCursor = page.nextCursor
    }
    current.partial ||= page.partial
  }, reason => {
    if (reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      load()
      return
    }
    paging.value = false
    pageFailure.value = explanation(reason)
  })
}

watch([() => props.sessionId, () => props.fileId, () => props.generation, () => props.revision, () => props.indexKey], load, { immediate: true })
</script>

<template>
  <aside class="note-links" aria-label="Сведения о документе">
    <div class="section-title"><h2>Сведения</h2><button class="ghost" aria-label="Закрыть сведения" @click="emit('close')">×</button></div>
    <p v-if="loading" role="status">Загрузка…</p>
    <p v-else-if="failure" role="alert">{{ failure }} <button class="link-button" type="button" @click="load">Повторить</button></p>
    <p v-else-if="!data?.revision && !updating" role="status">Сведений в индексе пока нет.</p>
    <p v-else-if="data?.revision !== revision" role="status">Сведения обновляются.</p>
    <template v-else-if="data">
      <p v-if="dirty" class="note-data-state" role="status">Сведения относятся к сохранённой версии. Для перехода по строкам сохраните правки.</p>
      <p v-if="updating || data.partial" class="note-data-state" role="status">Индекс сверяется с диском.</p>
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
        </dl>
      </details>
      <details open>
        <summary>Теги</summary>
        <p v-if="!data.tags.length">{{ data.properties.invalid ? 'Теги недоступны из-за ошибки YAML.' : 'Тегов нет.' }}</p>
        <ul v-else class="tag-cloud note-tag-list">
          <li v-for="tag in data.tags" :key="tag"><button type="button" class="tag-chip" @click="emit('tag', tag)">{{ tag }}</button></li>
        </ul>
      </details>
      <details open>
        <summary>Оглавление</summary>
        <p v-if="!outline.length">Заголовков нет.</p>
        <OutlineTree v-else :items="outline" :disabled="!canJump" @jump="line => emit('heading', line, revision)" />
      </details>
      <details open>
        <summary>Входящие связи</summary>
        <p v-if="!data.backlinks.length && !data.incomingCursor">Входящих ссылок нет.</p>
        <ul v-else class="link-items">
          <li v-for="(item, position) in data.backlinks" :key="position">
            <button type="button" class="link-button" @click="emit('backlink', item)">{{ item.path }} · {{ item.line }}</button>
            <small v-if="item.label || item.snippet">{{ item.label || item.snippet }}</small>
            <small v-if="item.state !== 'resolved'">{{ labels[item.state] || item.state }}</small>
          </li>
        </ul>
        <button v-if="data.incomingCursor" type="button" class="link-button" :disabled="paging" @click="more(true)">Ещё входящие ссылки</button>
      </details>
      <details open>
        <summary>Исходящие ссылки</summary>
        <p v-if="!data.outgoing.length && !data.outgoingCursor">Исходящих ссылок нет.</p>
        <ul v-else class="link-items">
          <li v-for="(item, position) in data.outgoing" :key="position">
            <button
              v-if="!isExternal(item.target) && item.state !== 'blocked' && item.state !== 'missing'"
              type="button" class="link-button" :title="item.target" @click="emit('outgoing', item)"
            >{{ item.label || item.target }}</button>
            <span v-else>{{ item.label || item.target }}</span>
            <small v-if="item.label && item.label !== item.target">{{ item.target }}</small>
            <small v-if="isExternal(item.target)">Внешний адрес</small>
            <small v-else-if="item.state !== 'resolved'">{{ labels[item.state] || item.state }}</small>
            <button type="button" class="link-button note-link-line" :disabled="!canJump" @click="emit('heading', item.line, revision)">
              Строка {{ item.line }}
            </button>
          </li>
        </ul>
        <button v-if="data.outgoingCursor" type="button" class="link-button" :disabled="paging" @click="more(false)">Ещё исходящие ссылки</button>
      </details>
      <p v-if="pageFailure" class="note-data-state" role="alert">{{ pageFailure }}</p>
    </template>
  </aside>
</template>
