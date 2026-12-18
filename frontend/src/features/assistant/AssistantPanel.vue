<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch, watchEffect } from 'vue'
import { storeToRefs } from 'pinia'
import { ClipboardSetText } from '../../../wailsjs/runtime/runtime'
import { app as modelsDTO } from '../../../wailsjs/go/models'
import { bindings, BridgeError, call, explanation, type assistant, type app } from '../../bridge'
import { useWorkspace } from '../workspace/store'
import AssistantExchange from './AssistantExchange.vue'
import type { AnswerCopyBlock } from './answerMarkdown'
import { useAssistant, type QuestionInput, type Scope } from './store'

defineProps<{ fullscreen: boolean }>()
const emit = defineEmits<{
  close: []
  navigate: [citation: app.CitationResponse]
  fullscreen: []
}>()
const workspace = useWorkspace()
const store = useAssistant()
const { sessionId, question, scope, overview, settings, models, settingsError, chats, activeChatId, activeChat, busy, preparing, stopping, running,
  error, review, refining } = storeToRefs(store)
const input = useTemplateRef('question')
const reviewDialog = useTemplateRef<HTMLDialogElement>('reviewDialog')
const scrollArea = useTemplateRef('scroll')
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
const citationRequestId = ref('')
let citationVersion = 0
const copyFeedback = ref<{ message: string; failed: boolean }>()
let copyVersion = 0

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
const chatSelection = computed({
  get: () => activeChatId.value,
  set: id => store.selectChat(id),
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
watch(activeChatId, () => {
  citationVersion++
  citation.value = undefined
  citationError.value = ''
  citationLoading.value = false
  citationRequestId.value = ''
})
watch([sessionId, activeChatId], () => {
  copyVersion++
  copyFeedback.value = undefined
}, { flush: 'sync' })
watch(() => {
  const exchanges = activeChat.value?.exchanges ?? []
  const last = exchanges.at(-1)
  return [activeChatId.value, exchanges.length, last?.answer.seq, last?.answer.status, last?.answer.text.length].join(':')
}, async () => {
  await nextTick()
  const area = scrollArea.value
  if (area) area.scrollTop = area.scrollHeight
}, { flush: 'post' })
watchEffect(() => { store.validateReview() })
watch(() => !!review.value, async (open, wasOpen) => {
  await nextTick()
  if (open && review.value && !reviewDialog.value?.open) reviewDialog.value?.showModal()
  if (!open && wasOpen && !review.value) focus()
})
onBeforeUnmount(() => {
  copyVersion++
  void store.dismissReview()
})

function command(questionText: string, summarize = false, requestScope: Scope = 'document') {
  scope.value = requestScope
  overview.value = summarize
  question.value = questionText
  void nextTick(() => input.value?.focus())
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
  await store.ask(request, isCurrent)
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

async function showCitation(requestId: string, sourceId: string, navigate = false) {
  if (!requestId) return
  const sequence = ++citationVersion
  const ref = { sessionId: sessionId.value, requestId, sourceId }
  citationError.value = ''
  citationLoading.value = true
  try {
    const result = await call(() => bindings.OpenCitation(ref))
    if (sequence !== citationVersion || ref.sessionId !== sessionId.value) return
    citationRequestId.value = requestId
    citation.value = result
    if (navigate) emit('navigate', result)
  } catch (reason) {
    if (sequence !== citationVersion || ref.sessionId !== sessionId.value) return
    // The backend retains only the recent session answers. Older chat
    // exchanges still own the exact source snapshot, but cannot navigate it.
    const source = reason instanceof BridgeError && reason.code === 'ANSWER_UNAVAILABLE'
      ? store.citationSnapshot(requestId, sourceId) : undefined
    if (source) {
      citationRequestId.value = requestId
      citation.value = new modelsDTO.CitationResponse({ source, state: 'snapshot', fileId: '', currentRevision: '', line: 0, column: 0, endLine: 0, endColumn: 0 })
    } else {
      citationError.value = explanation(reason)
    }
  } finally {
    if (sequence === citationVersion) citationLoading.value = false
  }
}

async function copyMessage(text: string, kind?: AnswerCopyBlock['kind']) {
  if (!text) return
  const version = ++copyVersion
  copyFeedback.value = undefined
  try {
    const runtime: unknown = (window as Window & { runtime?: unknown }).runtime
    if (runtime && typeof runtime === 'object' && 'ClipboardSetText' in runtime && typeof runtime.ClipboardSetText === 'function') {
      if (await ClipboardSetText(text) !== true) throw new Error('Clipboard write failed')
    } else {
      await navigator.clipboard.writeText(text)
    }
    if (version === copyVersion) {
      const message = kind === 'table' ? 'Таблица скопирована.' : kind === 'diagram' ? 'Диаграмма скопирована.' : 'Сообщение скопировано.'
      copyFeedback.value = { message, failed: false }
    }
  } catch {
    if (version === copyVersion) {
      const target = kind === 'table' ? 'таблицу' : kind === 'diagram' ? 'диаграмму' : 'сообщение'
      copyFeedback.value = { message: `Не удалось скопировать ${target}.`, failed: true }
    }
  }
}
</script>

<template>
  <aside class="assistant-panel" aria-label="Ассистент" @keydown.esc.stop="emit('close')">
    <header class="assistant-header">
      <h2>Ассистент</h2>
      <button class="ghost" type="button" :aria-expanded="settingsOpen" @click="settingsOpen = !settingsOpen">Настройки модели</button>
      <button class="ghost" type="button" aria-label="Закрыть ассистента" @click="emit('close')">×</button>
    </header>
    <div class="assistant-chats">
      <label>Чат
        <select v-model="chatSelection">
          <option v-for="chat in chats" :key="chat.id" :value="chat.id">{{ chat.title }}</option>
        </select>
      </label>
      <button class="ghost" type="button" @click="store.newChat()">Новый чат</button>
      <button class="ghost" type="button" :aria-pressed="fullscreen" @click="emit('fullscreen')">
        {{ fullscreen ? 'В колонку' : 'Развернуть' }}
      </button>
    </div>
    <div ref="scroll" class="assistant-scroll">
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

      <div class="assistant-feed" aria-label="Лента диалога">
        <AssistantExchange
          v-for="item in activeChat?.exchanges ?? []" :key="item.answer.requestId"
          :exchange="item" :session-id="sessionId"
          @cite="sourceId => showCitation(item.answer.requestId, sourceId)"
          @repeat="question = item.question; focus()"
          @copy="copyMessage"
        />
        <p v-if="!activeChat?.exchanges.length" class="assistant-muted">Задайте вопрос, чтобы начать диалог.</p>
      </div>
      <section v-if="citation" class="assistant-citation" aria-label="Цитата">
        <header><h3>{{ citation.source.id }} · {{ citation.source.path }}</h3><button class="ghost" aria-label="Закрыть цитату" @click="citation = undefined">×</button></header>
        <p v-if="citation.source.heading">{{ citation.source.heading }}</p>
        <p class="assistant-muted">Строки {{ citation.source.firstLine }}–{{ citation.source.lastLine }}</p>
        <p v-if="citation.state === 'changed'" role="status">Источник изменился. Показан снимок на момент ответа.</p>
        <p v-if="citation.state === 'missing' || citation.state === 'unavailable'" role="status">Исходный файл недоступен. Показан снимок.</p>
        <p v-if="citation.state === 'snapshot'" role="status">Ответ вышел из истории сервера. Показан сохранённый снимок источника; переход к файлу недоступен.</p>
        <p v-if="citation.source.draft" role="status">Черновик</p>
        <pre>{{ citation.source.text }}</pre>
        <button v-if="citation.fileId" class="button" type="button" :disabled="citationLoading" @click="showCitation(citationRequestId, citation.source.id, true)">
          {{ citation.state === 'changed' ? 'Найти отрывок в текущей версии' : 'Перейти к источнику' }}
        </button>
      </section>
      <p v-if="citationError" class="message error" role="alert">{{ citationError }}</p>
    </div>

    <p
      v-if="copyFeedback" class="assistant-copy-feedback" :class="{ 'message error': copyFeedback.failed }"
      :role="copyFeedback.failed ? 'alert' : 'status'"
    >{{ copyFeedback.message }}</p>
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
