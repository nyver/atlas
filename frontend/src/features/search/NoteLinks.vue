<script setup lang="ts">
import { computed, onBeforeUnmount, ref, watch } from 'vue'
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
  mention: [item: app.MentionItem]
}>()
const data = ref<app.NoteInfo>()
const failure = ref('')
const pageFailure = ref('')
const loading = ref(false)
const paging = ref(false)
const request = useOverviewRead()
const mentionTaskId = ref('')
const mentionState = ref('')
const mentionItems = ref<app.MentionItem[]>([])
const mentionNextCursor = ref('')
const mentionProcessed = ref(0)
const mentionTotal = ref(0)
const mentionPartial = ref(false)
const mentionLimited = ref(false)
const mentionFailure = ref('')
const mentionPaging = ref(false)
let mentionToken = 0
let mentionTimer: ReturnType<typeof setTimeout> | undefined
let mentionGeneration = 0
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
  stopMentions(true)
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
    if (result.generation >= props.generation) {
      data.value = result
      if (result.revision === props.revision) void startMentions(result.revision)
    }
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

function isMentionSnapshot(value: unknown): value is app.MentionSnapshotView & Record<string, unknown> {
  return fields(value, 'taskId', 'state', 'title', 'targetRevision') &&
    whole(value.processed) && whole(value.total) && whole(value.generation) &&
    typeof value.partial === 'boolean' && typeof value.limited === 'boolean' &&
    (value.code === undefined || typeof value.code === 'string')
}

function isMention(value: unknown): value is app.MentionItem {
  return fields(value, 'fileId', 'path', 'revision', 'snippet') && whole(value.line)
}

function clearMentionTimer() {
  if (mentionTimer !== undefined) clearTimeout(mentionTimer)
  mentionTimer = undefined
}

function resetMentionView() {
  mentionTaskId.value = ''
  mentionState.value = ''
  mentionItems.value = []
  mentionNextCursor.value = ''
  mentionProcessed.value = 0
  mentionTotal.value = 0
  mentionPartial.value = false
  mentionLimited.value = false
  mentionFailure.value = ''
  mentionPaging.value = false
}

function stopMentions(cancel = false) {
  mentionToken++
  clearMentionTimer()
  const taskId = mentionTaskId.value
  if (cancel && taskId) void call(() => bindings.CancelMentions({ sessionId: props.sessionId, taskId })).catch(() => undefined)
  resetMentionView()
}

async function startMentions(revision: string) {
  stopMentions(true)
  const token = ++mentionToken
  const sessionId = props.sessionId
  const fileId = props.fileId
  const stillCurrent = () => token === mentionToken && props.sessionId === sessionId &&
    props.fileId === fileId && props.revision === revision
  resetMentionView()
  mentionState.value = 'starting'
  try {
    const started: unknown = await call(() => bindings.StartMentions({ sessionId, fileId, revision }))
    if (!stillCurrent()) {
      if (record(started) && typeof started.taskId === 'string') {
        void call(() => bindings.CancelMentions({ sessionId, taskId: String(started.taskId) })).catch(() => undefined)
      }
      return
    }
    if (!isMentionSnapshot(started)) invalidOverview()
    mentionTaskId.value = started.taskId
    mentionState.value = started.state
    mentionProcessed.value = started.processed
    mentionTotal.value = started.total
    mentionPartial.value = started.partial
    mentionLimited.value = started.limited
    mentionGeneration = started.generation
    if (started.state === 'running') scheduleMentionPoll(stillCurrent)
    else if (started.state === 'complete') void loadMentionPage('', stillCurrent)
    else handleMentionStop(started)
  } catch (reason) {
    if (!stillCurrent()) return
    if (reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE') {
      mentionState.value = ''
      return
    }
    mentionState.value = 'failed'
    mentionFailure.value = explanation(reason)
  }
}

function handleMentionStop(snapshot: app.MentionSnapshotView) {
  const taskGone = snapshot.state === 'stale' || snapshot.state === 'cancelled' || snapshot.state === 'failed'
  if (!taskGone) return
  if (snapshot.state === 'cancelled') {
    mentionState.value = 'cancelled'
    mentionFailure.value = 'Проверка отменена.'
  } else if (snapshot.state === 'stale') {
    mentionState.value = 'stale'
    mentionFailure.value = 'Индекс изменился. Повторите проверку упоминаний.'
  } else {
    mentionState.value = 'failed'
    mentionFailure.value = 'Проверка упоминаний не завершилась.'
  }
}

function scheduleMentionPoll(stillCurrent: () => boolean) {
  clearMentionTimer()
  mentionTimer = setTimeout(async () => {
    mentionTimer = undefined
    const taskId = mentionTaskId.value
    if (!taskId || !stillCurrent()) return
    try {
      const status: unknown = await call(() => bindings.MentionsStatus({ sessionId: props.sessionId, taskId }))
      if (!stillCurrent() || mentionTaskId.value !== taskId) return
      if (!isMentionSnapshot(status)) invalidOverview()
      mentionState.value = status.state
      mentionProcessed.value = status.processed
      mentionTotal.value = status.total
      mentionPartial.value = status.partial
      mentionLimited.value = status.limited
      if (status.state === 'running') {
        scheduleMentionPoll(stillCurrent)
        return
      }
      if (status.state === 'complete') void loadMentionPage('', stillCurrent)
      else handleMentionStop(status)
    } catch (reason) {
      if (!stillCurrent()) return
      if (reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
        mentionFailure.value = 'Индекс изменился. Повторите проверку упоминаний.'
      } else {
        mentionFailure.value = explanation(reason)
      }
      mentionState.value = 'failed'
    }
  }, 80)
}

async function loadMentionPage(cursor: string, stillCurrent: () => boolean) {
  const taskId = mentionTaskId.value
  if (!taskId || !stillCurrent()) return
  const token = mentionToken
  if (cursor) mentionPaging.value = true
  mentionFailure.value = ''
  try {
    const page: unknown = await call(() => bindings.MentionsPage({ sessionId: props.sessionId, taskId, cursor }))
    if (token !== mentionToken || !stillCurrent() || mentionTaskId.value !== taskId) return
    if (!isMentionSnapshot(page) || typeof page.nextCursor !== 'string' ||
      !Array.isArray(page.items) || !page.items.every(isMention)) invalidOverview()
    if (page.generation !== mentionGeneration || page.generation < props.generation) {
      mentionState.value = 'stale'
      mentionFailure.value = 'Индекс изменился. Повторите проверку упоминаний.'
      return
    }
    mentionItems.value = cursor ? [...mentionItems.value, ...page.items] : page.items
    mentionNextCursor.value = page.nextCursor
    mentionProcessed.value = page.processed
    mentionTotal.value = page.total
    mentionPartial.value = page.partial
    mentionLimited.value = page.limited
    mentionState.value = page.state
    if (page.state !== 'complete') handleMentionStop(page)
  } catch (reason) {
    if (token !== mentionToken || !stillCurrent()) return
    if (reason instanceof BridgeError && reason.code === 'CURSOR_STALE') {
      mentionFailure.value = 'Индекс изменился. Повторите проверку упоминаний.'
      mentionState.value = 'stale'
    } else {
      mentionFailure.value = explanation(reason)
    }
  } finally {
    if (token === mentionToken) mentionPaging.value = false
  }
}

function retryMentions() {
  const current = data.value
  if (!current || current.revision !== props.revision) {
    load()
    return
  }
  void startMentions(current.revision)
}

function cancelMentions() {
  const taskId = mentionTaskId.value
  if (!taskId) return
  mentionToken++
  clearMentionTimer()
  void call(() => bindings.CancelMentions({ sessionId: props.sessionId, taskId }))
    .catch(() => undefined)
    .finally(() => {
      mentionState.value = 'cancelled'
      mentionFailure.value = 'Проверка отменена.'
    })
}

function moreMentions() {
  const cursor = mentionNextCursor.value
  if (!cursor || !mentionTaskId.value) return
  const token = mentionToken
  const fileId = props.fileId
  const revision = props.revision
  const sessionId = props.sessionId
  void loadMentionPage(cursor, () => token === mentionToken && props.sessionId === sessionId &&
    props.fileId === fileId && props.revision === revision)
}

watch([() => props.sessionId, () => props.fileId, () => props.generation, () => props.revision, () => props.indexKey], load, { immediate: true })
onBeforeUnmount(() => {
  stopMentions(true)
})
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
      <details open>
        <summary>Упоминания</summary>
        <p v-if="mentionState === 'starting' || mentionState === 'running'" role="status">
          Проверка упоминаний… {{ mentionProcessed }} из {{ mentionTotal }}
          <button type="button" class="link-button" @click="cancelMentions">Отменить проверку</button>
        </p>
        <p v-else-if="mentionFailure" role="alert">
          {{ mentionFailure }} <button type="button" class="link-button" @click="retryMentions">Повторить</button>
        </p>
        <template v-else-if="mentionState === 'complete'">
          <p v-if="mentionPartial" role="status">Проверка неполная: часть источников недоступна.</p>
          <p v-if="mentionLimited" role="status">Показана часть найденных упоминаний.</p>
          <p v-if="!mentionItems.length">{{ mentionPartial ? 'Подтверждённых упоминаний нет.' : 'Упоминаний без ссылки нет.' }}</p>
          <ul v-else class="link-items mention-list">
            <li v-for="(item, position) in mentionItems" :key="position">
              <button
                type="button" class="link-button" :disabled="!canJump"
                @click="emit('mention', item)"
              >{{ item.path }} · {{ item.line }}</button>
              <small>{{ item.snippet }}</small>
            </li>
          </ul>
          <button v-if="mentionNextCursor" type="button" class="link-button" :disabled="mentionPaging" @click="moreMentions">Показать ещё упоминания</button>
        </template>
      </details>
      <p v-if="pageFailure" class="note-data-state" role="alert">{{ pageFailure }}</p>
    </template>
  </aside>
</template>
