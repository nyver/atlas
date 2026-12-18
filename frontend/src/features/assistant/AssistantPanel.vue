<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, shallowRef, useTemplateRef, watch, watchEffect } from 'vue'
import { storeToRefs } from 'pinia'
import { bindings, call, explanation, type assistant, type app } from '../../bridge'
import { useWorkspace } from '../workspace/store'
import { renderAnswer } from './answerMarkdown'
import AnswerDiagram from './AnswerDiagram.vue'
import { useAssistant, type QuestionInput, type Scope } from './store'
import { tocInsert } from './tocInsert'

const emit = defineEmits<{
  close: []
  navigate: [citation: app.CitationResponse]
  insert: [text: string, path: string]
}>()
const workspace = useWorkspace()
const store = useAssistant()
const { sessionId, question, scope, overview, settings, models, settingsError, history, tocDocs, viewing, busy, preparing, stopping, running,
  exchange, error, review, refining } = storeToRefs(store)
const input = useTemplateRef('question')
const reviewDialog = useTemplateRef<HTMLDialogElement>('reviewDialog')
const settingsOpen = ref(false)
const settingsBusy = ref(false)
const checked = ref(false)
const config = ref<assistant.Settings>()
const allowDirs = ref('')
const denyPaths = ref('')
const secret = ref('')
const citation = ref<app.CitationResponse>()
const citationLoading = ref(false)
const citationError = ref('')
let citationVersion = 0

const selection = computed(() => {
  const tab = workspace.current
  const state = tab && workspace.state(tab)
  const range = state?.selection.main
  if (!tab || !state || !range || range.empty || workspace.current?.mode === 'read') return
  return { tab, state, range }
})
const dirty = computed(() => scope.value === 'document' && !!workspace.current?.dirty)
const canConnect = (value: assistant.Settings) =>
  value.mode === 'EXTERNAL_REVIEW' || (value.mode === 'LOCAL_ONLY' && value.profileId !== 'router')
const ready = computed(() => !!settings.value?.model && canConnect(settings.value))
const savedProfile = computed(() => !!config.value && config.value.profileId === settings.value?.profileId &&
  config.value.baseUrl === settings.value.baseUrl)
const rendered = computed(() => {
  const answer = exchange.value?.answer
  return answer && answer.status !== 'running' ? renderAnswer(answer.text, answer.citedIds) : { html: '', diagrams: [] }
})
type DiagramBlock = { element: HTMLElement; key: number; source: string }
const answerBody = useTemplateRef('answerBody')
const answerDiagrams = shallowRef<DiagramBlock[]>([])
let diagramGeneration = 0
watch(() => rendered.value.html, async () => {
  const stamp = ++diagramGeneration
  await nextTick()
  if (!answerBody.value || stamp !== diagramGeneration) return
  const points = Array.from(answerBody.value.querySelectorAll<HTMLElement>('[data-diagram]'))
  answerDiagrams.value = points.flatMap((element, index) => {
    const descriptor = rendered.value.diagrams[Number(element.dataset.diagram)]
    return descriptor ? [{ element, key: index, source: descriptor.source }] : []
  })
}, { flush: 'post' })
const TOC_PROMPT = 'Построй иерархическое оглавление документа в Markdown: маркированный список разделов с отступами по уровням заголовков. Верни только список без пояснений и без ссылок на источники.'
const tocCommand = ref(false)
const tocTarget = computed(() => {
  const tab = workspace.current
  return tocInsert(exchange.value?.answer, tocDocs.value, tab && { path: tab.path, readOnly: tab.base.readOnly })
})

watch(settings, value => {
  if (!value) {
    config.value = undefined
    return
  }
  config.value = { mode: value.mode, profileId: value.profileId, baseUrl: value.baseUrl, model: value.model,
    contextTokens: value.contextTokens, outputTokens: value.outputTokens,
    externalAllowDirs: value.externalAllowDirs, externalDenyPaths: value.externalDenyPaths }
  allowDirs.value = value.externalAllowDirs.join('\n')
  denyPaths.value = value.externalDenyPaths.join('\n')
}, { immediate: true })
watch(viewing, () => {
  citationVersion++
  citation.value = undefined
  citationError.value = ''
  citationLoading.value = false
})
watchEffect(() => { store.validateReview() })
watch(() => !!review.value, async (open, wasOpen) => {
  await nextTick()
  if (open && review.value && !reviewDialog.value?.open) reviewDialog.value?.showModal()
  if (!open && wasOpen && !review.value) focus()
})
onBeforeUnmount(() => { void store.dismissReview() })

function command(questionText: string, summarize = false, requestScope: Scope = 'document') {
  scope.value = requestScope
  overview.value = summarize
  question.value = questionText
  void nextTick(() => input.value?.focus())
}

function createToc() {
  tocCommand.value = true
  command(TOC_PROMPT, true)
}

function focus() {
  input.value?.focus()
}

defineExpose({ command, focus })
onMounted(focus)

async function submit() {
  if (busy.value || !ready.value || dirty.value || !question.value.trim()) return
  const ref = sessionId.value
  const modelSettings = settings.value
  const textBefore = question.value
  const selectedScope = scope.value
  const tab = workspace.current
  const tabRevision = tab?.base.revision
  const editSeq = tab?.editSeq
  const selected = selection.value
  const selectedFolder = workspace.selectedFolder
  const isOverview = overview.value
  const toc = tocCommand.value && textBefore === TOC_PROMPT && selectedScope === 'document' && isOverview
  tocCommand.value = false
  const isCurrent = () => {
    if (sessionId.value !== ref || settings.value !== modelSettings || question.value !== textBefore ||
      scope.value !== selectedScope || overview.value !== isOverview) return false
    switch (selectedScope) {
      case 'vault': return true
      case 'folder': return workspace.selectedFolder === selectedFolder
      case 'document':
        return workspace.current?.key === tab?.key && workspace.current?.base.revision === tabRevision && !workspace.current?.dirty
      case 'selection':
        return selected?.state === selection.value?.state && workspace.current?.key === tab?.key &&
          workspace.current?.editSeq === editSeq && workspace.current?.base.revision === tabRevision
    }
  }
  const request: QuestionInput = {
    scope: selectedScope, scopeId: '', overview: selectedScope === 'document' && overview.value,
  }
  if (selectedScope === 'folder') request.scopeId = selectedFolder
  if (selectedScope === 'document' || selectedScope === 'selection') {
    if (!tab) return
    request.scopeId = tab.fileId
  }
  if (selectedScope === 'selection') {
    if (!selected || !tab || !tabRevision || editSeq === undefined) return
    const { state, range } = selected
    const line = state.doc.lineAt(range.from)
    const text = state.doc.sliceString(range.from, range.to)
    const bytes = new TextEncoder()
    const content = bytes.encode(text)
    if (content.length > 65536) {
      error.value = 'Сократите выделение до 64 КиБ.'
      return
    }
    const hash = new Uint8Array(await crypto.subtle.digest('SHA-256', content))
    if (!isCurrent()) return
    request.selection = {
      text, digest: Array.from(hash, byte => byte.toString(16).padStart(2, '0')).join(''),
      start: bytes.encode(state.doc.sliceString(0, range.from)).length, firstLine: line.number,
      column: Array.from(state.doc.sliceString(line.from, range.from)).length + 1,
      revision: tabRevision, editSeq, draft: tab.dirty,
    }
  }
  await store.ask(request, isCurrent, toc && tab ? { path: tab.path, fileId: tab.fileId } : undefined)
}

function enter(event: KeyboardEvent) {
  if (event.key !== 'Enter' || event.shiftKey || event.isComposing || event.keyCode === 229) return
  event.preventDefault()
  void submit()
}

async function updateSettings(probe = false) {
  if (!config.value || settingsBusy.value) return
  settingsBusy.value = true
  checked.value = false
  try {
    const paths = (value: string) => value.split(/\r?\n/).map(line => line.trim().replaceAll('\\', '/')).filter(Boolean)
    const saved = await store.saveSettings({ ...config.value,
      externalAllowDirs: paths(allowDirs.value), externalDenyPaths: paths(denyPaths.value) })
    if (probe && saved) checked.value = await store.probe()
  } finally {
    settingsBusy.value = false
  }
}

function changeProfile() {
  if (!config.value) return
  const profile = settings.value?.profiles.find(item => item.id === config.value?.profileId)
  if (!profile) return
  const { baseUrl, model, contextTokens, outputTokens } = profile
  Object.assign(config.value, { baseUrl, model, contextTokens, outputTokens })
  secret.value = ''
  checked.value = false
  models.value = []
}

async function saveKey(remove = false) {
  if (settingsBusy.value || !savedProfile.value || !config.value) return
  const value = remove ? '' : secret.value
  secret.value = ''
  settingsBusy.value = true
  try {
    await store.setSecret(config.value.profileId, value)
  } finally {
    settingsBusy.value = false
  }
}

async function showCitation(sourceId: string, navigate = false) {
  const requestId = viewing.value
  if (!requestId) return
  const sequence = ++citationVersion
  const ref = { sessionId: sessionId.value, requestId, sourceId }
  citationError.value = ''
  citationLoading.value = true
  try {
    const result = await call(() => bindings.OpenCitation(ref))
    if (sequence !== citationVersion || ref.sessionId !== sessionId.value) return
    citation.value = result
    if (navigate) emit('navigate', result)
  } catch (reason) {
    if (sequence === citationVersion && ref.sessionId === sessionId.value) citationError.value = explanation(reason)
  } finally {
    if (sequence === citationVersion) citationLoading.value = false
  }
}

function readCitation(event: MouseEvent) {
  if (event.target instanceof HTMLButtonElement && event.target.dataset.source) {
    void showCitation(event.target.dataset.source)
  }
}

async function copyAnswer() {
  const text = exchange.value?.answer.text
  if (!text) return
  try {
    await navigator.clipboard.writeText(text)
  } catch {
    error.value = 'Не удалось скопировать ответ.'
  }
}

const providerMessages: Record<string, string> = {
  PROVIDER_AUTH: 'Сервер отклонил авторизацию. Проверьте ключ.',
  PROVIDER_BALANCE: 'Сервер ограничил доступ для этого профиля.',
  PROVIDER_ACCESS: 'Сервер запретил доступ к модели.',
  PROVIDER_RATE_LIMIT: 'Сервер ограничил частоту запросов.',
  PROVIDER_REDIRECT: 'Сервер вернул перенаправление. Атлас его отклонил.',
  PROVIDER_SERVER: 'Ошибка на стороне провайдера модели.',
  PROVIDER_TIMEOUT: 'Модель не ответила за отведённое время.',
  PROVIDER_STREAM: 'Поток ответа прервался.',
  PROVIDER_UNAVAILABLE: 'Модель недоступна. Проверьте подключение и настройки.',
}
</script>

<template>
  <aside class="assistant-panel" aria-label="Ассистент" @keydown.esc.stop="emit('close')">
    <header class="assistant-header">
      <h2>Ассистент</h2>
      <button class="ghost" type="button" :aria-expanded="settingsOpen" @click="settingsOpen = !settingsOpen">Настройки модели</button>
      <button class="ghost" type="button" aria-label="Закрыть ассистента" @click="emit('close')">×</button>
    </header>
    <div class="assistant-scroll">
      <section v-if="settingsOpen" class="assistant-settings" aria-label="Настройки модели">
        <p v-if="settingsError" class="message error" role="alert">{{ settingsError }}</p>
        <template v-if="config">
          <form class="assistant-form" @submit.prevent="updateSettings()">
            <label>Режим
              <select v-model="config.mode" :disabled="settingsBusy">
                <option value="LOCAL_ONLY">Только локальная модель</option>
                <option value="EXTERNAL_REVIEW">Внешняя отправка с подтверждением</option>
                <option value="OFF">Выключен</option>
              </select>
            </label>
            <label>Профиль модели
              <select v-model="config.profileId" :disabled="settingsBusy" @change="changeProfile">
                <option value="local">llama-server</option><option value="router">OpenRouter</option>
              </select>
            </label>
            <label v-if="config.profileId !== 'router'">Адрес llama-server<input v-model.trim="config.baseUrl" type="text" required maxlength="100"></label>
            <template v-if="config.mode === 'EXTERNAL_REVIEW'">
              <label>Разрешённые папки<textarea v-model="allowDirs" rows="2" placeholder="Например, Заметки" /></label>
              <label>Исключённые пути<textarea v-model="denyPaths" rows="2" /></label>
              <p class="assistant-muted">Укажите по одному относительному пути на строку. Исключения имеют приоритет.</p>
            </template>
            <label>ID модели<input v-model.trim="config.model" type="text" aria-label="ID модели" list="atlas-local-models" maxlength="256"></label>
            <datalist id="atlas-local-models"><option v-for="model in models" :key="model" :value="model" /></datalist>
            <div class="assistant-budgets">
              <label>Токены контекста<input v-model.number="config.contextTokens" type="number" min="512" max="262144" required></label>
              <label>Токены ответа<input v-model.number="config.outputTokens" type="number" min="1" :max="config.contextTokens - 1" required></label>
            </div>
            <div class="row-actions">
              <button class="button" type="submit" :disabled="settingsBusy">Сохранить настройки модели</button>
              <button class="button" type="button" :disabled="settingsBusy || !canConnect(config)" @click="updateSettings(true)">Сохранить и проверить подключение</button>
            </div>
            <p v-if="checked" role="status">{{ models.length ? 'Модели получены. Выберите или введите ID.' : 'Список пуст. Введите ID модели вручную.' }}</p>
          </form>
          <div class="assistant-form">
            <label>{{ config.profileId === 'router' ? 'Ключ OpenRouter' : 'Ключ локального сервера' }}<input v-model="secret" type="password" maxlength="2048" autocomplete="off"></label>
            <div class="row-actions">
              <button class="button" type="button" :disabled="settingsBusy || !secret || !savedProfile" @click="saveKey()">Сохранить ключ</button>
              <button v-if="savedProfile && settings?.hasSecret" class="ghost" type="button" :disabled="settingsBusy" @click="saveKey(true)">Удалить ключ</button>
            </div>
            <span v-if="savedProfile && settings?.hasSecret">Ключ сохранён.</span>
          </div>
        </template>
        <button v-else class="button" type="button" @click="store.loadSettings()">Повторить чтение настроек</button>
      </section>

      <label v-if="history.length > 1" class="assistant-history">Предыдущие вопросы
        <select v-model="viewing">
          <option v-for="item in [...history].reverse()" :key="item.answer.requestId" :value="item.answer.requestId">{{ item.question }}</option>
        </select>
      </label>
      <article v-if="exchange" class="assistant-answer" aria-label="Ответ модели">
        <h3>{{ exchange.question }}</h3>
        <p class="assistant-muted">Фрагменты {{ exchange.plan.sources.length }} из {{ exchange.plan.total }}<span v-if="exchange.plan.partial"> · Индекс частичный</span></p>
        <details>
          <summary>Переданные источники</summary>
          <div v-for="source in exchange.plan.sources" :key="source.id" class="assistant-context">
            <p>{{ source.id }} · {{ source.path }} · строки {{ source.firstLine }}–{{ source.lastLine }}<span v-if="source.draft"> · Черновик</span></p>
            <pre>{{ source.text }}</pre>
          </div>
        </details>
        <p v-if="exchange.answer.status === 'cancelled'" role="status">
          Генерация остановлена.<span v-if="exchange.plan.preview"> Уже переданные сведения остаются у провайдера.</span>
        </p>
        <p v-if="exchange.answer.status === 'partial'" role="status">Ответ неполный.</p>
        <p v-if="exchange.answer.code" role="alert">
          {{ providerMessages[exchange.answer.code] }}
          <span v-if="exchange.answer.retryAfter"> Retry-After {{ exchange.answer.retryAfter }}.</span>
          <span v-if="exchange.plan.preview && ['PROVIDER_TIMEOUT', 'PROVIDER_STREAM', 'PROVIDER_UNAVAILABLE', 'PROVIDER_SERVER'].includes(exchange.answer.code)">
            Результат передачи может быть неизвестен. Повторный запрос может привести к повторному списанию.
          </span>
        </p>
        <p v-if="exchange.answer.finishReason === 'length' || exchange.answer.finishReason === 'limit'">Достигнут лимит ответа.</p>
        <pre v-if="exchange.answer.status === 'running'" class="assistant-stream">{{ exchange.answer.text }}</pre>
        <!-- eslint-disable-next-line vue/no-v-html -->
        <div v-else ref="answerBody" class="assistant-answer-body" @click="readCitation" v-html="rendered.html" />
        <Teleport v-for="block in answerDiagrams" :key="block.key" :to="block.element">
          <AnswerDiagram :session-id="sessionId" :source="block.source" :label="'Схема ' + (block.key + 1)" />
        </Teleport>
        <p v-if="exchange.answer.status !== 'running' && exchange.answer.text && !exchange.answer.citedIds.length" class="assistant-muted">Ответ без подтверждённых ссылок.</p>
        <p v-if="exchange.answer.unknownIds.length" class="assistant-muted">Неизвестные ссылки {{ exchange.answer.unknownIds.join(', ') }}.</p>
        <div v-if="exchange.answer.status !== 'running'" class="row-actions">
          <button v-if="tocTarget" type="button" class="button" @click="emit('insert', tocTarget.text, tocTarget.path)">Вставить в документ</button>
          <button v-if="exchange.answer.text" type="button" class="ghost" @click="copyAnswer">Копировать ответ</button>
          <button type="button" class="ghost" @click="question = exchange.question; focus()">Повторить вопрос</button>
        </div>
      </article>
      <section v-if="citation" class="assistant-citation" aria-label="Цитата">
        <header><h3>{{ citation.source.id }} · {{ citation.source.path }}</h3><button class="ghost" aria-label="Закрыть цитату" @click="citation = undefined">×</button></header>
        <p v-if="citation.source.heading">{{ citation.source.heading }}</p>
        <p class="assistant-muted">Строки {{ citation.source.firstLine }}–{{ citation.source.lastLine }}</p>
        <p v-if="citation.state === 'changed'" role="status">Источник изменился. Показан снимок на момент ответа.</p>
        <p v-if="citation.state === 'missing' || citation.state === 'unavailable'" role="status">Исходный файл недоступен. Показан снимок.</p>
        <p v-if="citation.source.draft" role="status">Черновик</p>
        <pre>{{ citation.source.text }}</pre>
        <button v-if="citation.fileId" class="button" type="button" :disabled="citationLoading" @click="showCitation(citation.source.id, true)">
          {{ citation.state === 'changed' ? 'Найти отрывок в текущей версии' : 'Перейти к источнику' }}
        </button>
      </section>
      <p v-if="citationError" class="message error" role="alert">{{ citationError }}</p>
    </div>

    <form class="assistant-composer" @submit.prevent="submit">
      <p v-if="!ready" class="assistant-muted">
        {{ settings?.mode === 'OFF' ? 'Ассистент выключен для этой базы.' :
          settings?.profileId === 'router' && settings.mode !== 'EXTERNAL_REVIEW' ? 'Политика базы разрешает только локальную модель.' : 'Настройте выбранную модель.' }}
      </p>
      <label>Область
        <select v-model="scope" @change="overview = false">
          <option value="vault">Вся база</option>
          <option value="folder" :disabled="!workspace.selectedFolder">Выбранная папка</option>
          <option value="document" :disabled="!workspace.current">Открытый документ</option>
          <option value="selection" :disabled="!selection">Выделение</option>
        </select>
      </label>
      <div v-if="workspace.current" class="row-actions assistant-commands">
        <button v-if="selection" type="button" class="link-button" @click="command('Объясни выделенный текст.', false, 'selection')">Спросить о выделении</button>
        <button type="button" class="link-button" @click="command('Объясни содержание документа.', true)">Объяснить</button>
        <button type="button" class="link-button" @click="command('Кратко изложи содержание документа.', true)">Кратко изложить</button>
        <button type="button" class="link-button" @click="command('Найди противоречия и укажи источники.', true)">Найти противоречия</button>
        <button type="button" class="link-button" @click="createToc">Создать содержание</button>
      </div>
      <p v-if="dirty" class="assistant-muted">Сохраните документ или явно выберите выделение.</p>
      <p v-if="error" class="message error" role="alert">{{ error }}</p>
      <label>Вопрос<textarea ref="question" v-model="question" rows="3" maxlength="8192" @keydown="enter" /></label>
      <div class="row-actions">
        <button v-if="running" type="button" class="button" :disabled="stopping" @click="store.stop()">{{ stopping ? 'Останавливается…' : 'Остановить' }}</button>
        <button
          v-else type="submit" class="button primary"
          :disabled="busy || !ready || dirty || !question.trim() || (scope === 'selection' && !selection) || (scope === 'document' && !workspace.current)"
        >
          {{ preparing ? 'Подготовка…' : settings?.profileId === 'router' ? 'Просмотреть запрос' : 'Задать вопрос' }}
        </button>
      </div>
    </form>
  </aside>
  <Teleport to="body">
    <dialog
      v-if="review?.preview" ref="reviewDialog" class="dialog assistant-review" aria-labelledby="external-review-title"
      @cancel.prevent="store.dismissReview()"
    >
      <h2 id="external-review-title">Передача во внешнюю модель</h2>
      <p>{{ review.preview.provider }} · {{ review.model }} · {{ review.preview.bytes }} байт</p>
      <p v-if="review.preview.masked" class="assistant-muted">Распознанные реквизиты скрыты в тексте запроса.</p>
      <p v-if="review.partial" class="assistant-muted">Индекс частичный.</p>
      <details>
        <summary>Системная инструкция</summary>
        <pre>{{ review.preview.system }}</pre>
      </details>
      <h3>Вопрос</h3>
      <pre>{{ review.preview.question }}</pre>
      <h3>Источники</h3>
      <p v-if="!review.sources.length" role="status">Для отправки нужен хотя бы один источник.</p>
      <div v-for="source in review.sources" :key="source.id" class="assistant-context">
        <label class="assistant-review-source">
          <input type="checkbox" checked :disabled="refining || preparing" @change="store.excludeSource(source.id)">
          {{ source.id }}<span v-if="source.draft"> · Черновик</span>
        </label>
        <pre>{{ source.text }}</pre>
      </div>
      <details>
        <summary>Точное тело JSON</summary>
        <pre data-testid="external-json">{{ review.preview.json }}</pre>
      </details>
      <div class="dialog-actions">
        <button type="button" class="button" autofocus @click="store.dismissReview()">Отмена</button>
        <button type="button" class="button primary" :disabled="refining || preparing || !review.sources.length" @click="store.confirmReview()">
          Подтвердить и отправить
        </button>
      </div>
    </dialog>
  </Teleport>
</template>
