<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, useTemplateRef, watch, watchEffect } from 'vue'
import { storeToRefs } from 'pinia'
import { ClipboardSetText } from '../../../wailsjs/runtime/runtime'
import { app as modelsDTO } from '../../../wailsjs/go/models'
import { bindings, BridgeError, call, explanation, onIndex, type assistant, type app, type gitversion, type vault } from '../../bridge'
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
const { sessionId, question, scope, overview, mode, engine, docType, commandId, commands, commandsError,
  settings, models, settingsError, chats, activeChatId, activeChat, busy, preparing, stopping, running,
  error, review, refining, reviewContinuityAck, continuity, historyAvailable, historyNoticeRequired, historyError: historyStoreError,
  verifying, verifyProgress, verifyError, activeVerification, searchQuery, searchHits, searchCursor, searchError,
  searchLoading, searchAttempted, exportPreview, exportError, exportNotice, exporting, chatDeleteBlocked,
  scrollTarget, chatsError, chatsCursor, loadingChats } = storeToRefs(store)
const input = useTemplateRef('question')
const reviewDialog = useTemplateRef<HTMLDialogElement>('reviewDialog')
const deleteDialog = useTemplateRef<HTMLDialogElement>('deleteDialog')
const exportDialog = useTemplateRef<HTMLDialogElement>('exportDialog')
const scrollArea = useTemplateRef('scroll')
const renaming = ref(false)
const renameTitle = ref('')
const renameInput = useTemplateRef<HTMLInputElement>('renameInput')
const deleteBusy = ref(false)
const deleteError = ref('')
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
const history = ref<gitversion.Commit[]>([])
const historyError = ref('')
const fromCommit = ref('')
const toCommit = ref('')
const rangeFiles = ref<gitversion.FileDiff[]>([])
const rangeTotal = ref(0)
const rangeTruncated = ref(false)
const rangeError = ref('')
const rangeLoading = ref(false)
let unsubscribeIndex: (() => void) | undefined

const commandScopes: Record<string, Scope> = {
  selection: 'selection', 'current-document': 'document', 'current-folder': 'folder', vault: 'vault',
}
const selectedCommand = computed(() => commands.value.find(command => command.path === commandId.value))
const modeBlocked = computed(() => {
  if (mode.value === 'change-review') return !fromCommit.value || !toCommit.value || fromCommit.value === toCommit.value
  if (commandId.value && !selectedCommand.value?.available) return true
  return false
})

watch(mode, value => {
  if (value === 'change-review') void loadHistory()
})
watch(commandId, value => {
  const command = commands.value.find(item => item.path === value)
  if (command) scope.value = commandScopes[command.scope] ?? 'vault'
})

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
  renaming.value = false
  deleteError.value = ''
})
watch(exportPreview, async preview => {
  await nextTick()
  const dialog = exportDialog.value
  if (preview && dialog && !dialog.open) dialog.showModal()
  if (!preview && dialog?.open) dialog.close()
})
watch(scrollTarget, async target => {
  if (!target) return
  await nextTick()
  if (target.chatId !== activeChatId.value) return
  const area = scrollArea.value
  if (!area) return
  if (!target.requestId) {
    area.scrollTop = 0
    return
  }
  const node = area.querySelector<HTMLElement>(`[data-request-id="${target.requestId}"]`)
  if (node) {
    node.scrollIntoView({ block: 'center' })
    node.focus?.()
  }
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
  if (area && !settingsOpen.value) area.scrollTop = area.scrollHeight
}, { flush: 'post' })
watch(settingsOpen, async open => {
  await nextTick()
  const area = scrollArea.value
  if (area) area.scrollTop = open ? 0 : area.scrollHeight
})
watchEffect(() => { store.validateReview() })
watchEffect(() => { store.validateContinuity() })
watch(() => !!review.value, async (open, wasOpen) => {
  await nextTick()
  if (open && review.value && !reviewDialog.value?.open) reviewDialog.value?.showModal()
  if (!open && wasOpen && !review.value) focus()
})
onBeforeUnmount(() => {
  copyVersion++
  unsubscribeIndex?.()
  void store.dismissReview()
})

async function loadHistory() {
  historyError.value = ''
  const ref = { sessionId: sessionId.value, jobId: crypto.randomUUID(), fileId: '', cursor: '' }
  try {
    const page = await call(() => bindings.GitHistory(ref))
    if (ref.sessionId !== sessionId.value) return
    history.value = page.items
    if (!page.items.length) historyError.value = 'История Git пуста. Анализ изменений недоступен.'
  } catch (reason) {
    if (ref.sessionId === sessionId.value) {
      history.value = []
      historyError.value = explanation(reason)
    }
  }
}

async function loadRange() {
  if (!fromCommit.value || !toCommit.value || fromCommit.value === toCommit.value || rangeLoading.value) return
  rangeLoading.value = true
  rangeError.value = ''
  rangeFiles.value = []
  const ref = { sessionId: sessionId.value, jobId: crypto.randomUUID(), fromCommit: fromCommit.value, toCommit: toCommit.value }
  try {
    const range = await call(() => bindings.ChangeRange(ref))
    if (ref.sessionId !== sessionId.value) return
    rangeFiles.value = range.files
    rangeTotal.value = range.total
    rangeTruncated.value = range.truncated
    if (range.truncated) rangeError.value = 'Diff превышает бюджет контекста. Сузьте диапазон или выберите отдельные файлы.'
  } catch (reason) {
    if (ref.sessionId === sessionId.value) rangeError.value = explanation(reason)
  } finally {
    rangeLoading.value = false
  }
}

async function taskApplied(requestId: string, results: app.EditApplyResult[]) {
  if (results.some(item => item.status === 'applied')) await workspace.checkDisk()
  await store.refreshOperations(requestId)
}

async function loadOlderMessages() {
  const area = scrollArea.value
  const previousHeight = area?.scrollHeight ?? 0
  const previousTop = area?.scrollTop ?? 0
  await store.loadOlderExchanges()
  await nextTick()
  if (area) area.scrollTop = area.scrollHeight - previousHeight + previousTop
}

function onScroll() {
  const area = scrollArea.value
  if (!area || area.scrollTop > 48 || !activeChat.value?.nextCursor || activeChat.value.loadingOlder) return
  void loadOlderMessages()
}

function startRename() {
  const chat = activeChat.value
  if (!chat) return
  renameTitle.value = chat.title
  renaming.value = true
  void nextTick(() => { renameInput.value?.focus(); renameInput.value?.select() })
}

function cancelRename() {
  renaming.value = false
  renameTitle.value = ''
}

async function saveRename() {
  const chat = activeChat.value
  if (!chat || !renameTitle.value.trim()) return
  const ok = await store.renameChat(chat.id, renameTitle.value)
  if (ok) cancelRename()
}

async function openDelete() {
  deleteError.value = ''
  if (deleteDialog.value && !deleteDialog.value.open) deleteDialog.value.showModal()
}

function closeDelete() {
  if (deleteBusy.value) return
  if (deleteDialog.value?.open) deleteDialog.value.close()
}

async function confirmDelete() {
  const chat = activeChat.value
  if (!chat || deleteBusy.value) return
  deleteBusy.value = true
  deleteError.value = ''
  try {
    const removed = await store.deleteChat(chat.id)
    if (removed) {
      if (deleteDialog.value?.open) deleteDialog.value.close()
    } else {
      deleteError.value = store.error || 'Не удалось удалить чат.'
    }
  } finally {
    deleteBusy.value = false
  }
}

function setReviewAck(event: Event) {
  store.toggleReviewContinuityAck(event.target instanceof HTMLInputElement && event.target.checked)
}

async function submitSearch() {
  await store.search()
}

function closeSearch() {
  store.clearSearch()
}

async function runSearchAgain() {
  await store.search()
}

async function loadMoreSearch() {
  await store.search(false)
}

async function openExportDialog() {
  exportError.value = ''
  await store.openExport()
}

async function cancelExportDialog() {
  if (exporting.value) return
  await store.cancelExport()
}

async function confirmExportDialog() {
  await store.confirmExport()
}

async function retryVerification() {
  await store.startChatVerification()
}

async function taskGenerated(node: vault.Node) {
  await workspace.openFile(node.id)
}

function command(questionText: string, summarize = false, requestScope: Scope = 'document') {
  mode.value = 'question'
  commandId.value = ''
  scope.value = requestScope
  overview.value = summarize
  question.value = questionText
  void nextTick(() => input.value?.focus())
}

function focus() {
  input.value?.focus()
}

defineExpose({ command, focus })
onMounted(() => {
  focus()
  unsubscribeIndex = onIndex(id => {
    if (id === sessionId.value) void store.loadCommands()
  })
})

async function submit() {
  if (busy.value || !ready.value || dirty.value || modeBlocked.value || !question.value.trim() ||
    !historyAvailable.value || historyNoticeRequired.value) return
  const ref = sessionId.value
  const selectedChatId = activeChatId.value
  const modelSettings = settings.value
  const textBefore = question.value
  const selectedScope = mode.value === 'change-review' ? 'vault' : scope.value
  const selectedMode = mode.value
  const selectedEngine = engine.value
  const selectedDocType = docType.value
  const selectedCommandId = commandId.value
  const selectedFrom = fromCommit.value
  const selectedTo = toCommit.value
  const tab = workspace.current
  const tabKey = tab?.key
  const tabRevision = tab?.base.revision
  const editSeq = tab?.editSeq
  const selected = selection.value
  const selectedFolder = workspace.selectedFolder
  const isOverview = overview.value
  const targetTab = () => tabKey ? workspace.tabs.find(candidate => candidate.key === tabKey) : undefined
  const isCurrent = () => {
    if (sessionId.value !== ref || activeChatId.value !== selectedChatId || settings.value !== modelSettings || question.value !== textBefore ||
      scope.value !== selectedScope || overview.value !== isOverview || mode.value !== selectedMode ||
      engine.value !== selectedEngine || docType.value !== selectedDocType || commandId.value !== selectedCommandId ||
      fromCommit.value !== selectedFrom || toCommit.value !== selectedTo) return false
    switch (selectedScope) {
      case 'vault': return true
      case 'folder': return workspace.selectedFolder === selectedFolder
      case 'document': {
        const current = targetTab()
        return !!current && current.base.revision === tabRevision && !current.dirty
      }
      case 'selection': {
        const current = targetTab()
        return !!selected && !!current && current.editSeq === editSeq && current.base.revision === tabRevision
      }
    }
  }
  const request: QuestionInput = {
    scope: selectedScope, scopeId: '', overview: selectedScope === 'document' && overview.value,
    mode: selectedMode, commandId: selectedCommandId,
  }
  if (selectedMode === 'diagram') request.engine = selectedEngine
  if (selectedMode === 'generate') request.docType = selectedDocType
  if (selectedMode === 'change-review') {
    request.fromCommit = selectedFrom
    request.toCommit = selectedTo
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
        <select v-model="chatSelection" :disabled="!historyAvailable || historyNoticeRequired">
          <option v-for="chat in chats" :key="chat.id" :value="chat.id">{{ chat.pinned ? '★ ' : '' }}{{ chat.title }}</option>
        </select>
      </label>
      <button class="ghost" type="button" :disabled="!historyAvailable || historyNoticeRequired" @click="store.newChat()">Новый чат</button>
      <button class="ghost" type="button" :aria-pressed="fullscreen" @click="emit('fullscreen')">
        {{ fullscreen ? 'В колонку' : 'Развернуть' }}
      </button>
      <div class="row-actions assistant-chat-actions">
        <button v-if="activeChat" class="ghost" type="button" :disabled="!historyAvailable || historyNoticeRequired || renaming" @click="startRename()">Переименовать</button>
        <button
          v-if="activeChat" class="ghost" type="button" :aria-pressed="activeChat.pinned"
          :disabled="!historyAvailable || historyNoticeRequired" @click="store.pinChat(activeChat.id, !activeChat.pinned)"
        >{{ activeChat.pinned ? 'Открепить' : 'Закрепить' }}</button>
        <button
          v-if="activeChat" class="ghost" type="button" :disabled="!historyAvailable || historyNoticeRequired || chatDeleteBlocked"
          :title="chatDeleteBlocked ? 'Дождитесь завершения записи или сверки' : ''" @click="openDelete()"
        >Удалить чат</button>
        <button v-if="activeChat" class="ghost" type="button" :disabled="!historyAvailable || !!exportPreview || exporting" @click="openExportDialog()">Экспорт чата</button>
        <button v-if="chatsCursor" class="ghost" type="button" :disabled="loadingChats" @click="store.loadMoreChats()">{{ loadingChats ? 'Загрузка…' : 'Ещё чаты' }}</button>
      </div>
      <form v-if="renaming" class="assistant-rename" @submit.prevent="saveRename()">
        <label>Название чата
          <input ref="renameInput" v-model="renameTitle" type="text" maxlength="200" required @keydown.esc.stop.prevent="cancelRename()">
        </label>
        <button class="button" type="submit" :disabled="!renameTitle.trim()">Сохранить</button>
        <button class="ghost" type="button" @click="cancelRename()">Отмена</button>
      </form>
      <p v-if="chatsError" class="message error" role="alert">{{ chatsError }}</p>
      <form class="assistant-chat-search" role="search" @submit.prevent="submitSearch()">
        <label>Поиск по сообщениям
          <input v-model="searchQuery" type="search" maxlength="512" aria-label="Поиск по сообщениям" placeholder="Слово или фраза">
        </label>
        <button class="button" type="submit" :disabled="searchLoading || !historyAvailable">Найти</button>
        <button v-if="searchAttempted || searchQuery" class="ghost" type="button" @click="closeSearch()">Очистить</button>
      </form>
      <p v-if="searchLoading" role="status" class="assistant-muted">Поиск…</p>
      <p v-else-if="searchError" class="message error" role="alert">
        {{ searchError }}
        <button class="button" type="button" @click="runSearchAgain()">Повторить поиск</button>
      </p>
      <p v-else-if="searchAttempted && !searchHits.length" role="status" class="assistant-muted">Ничего не найдено.</p>
      <ul v-if="searchHits.length" class="assistant-search-results" aria-label="Результаты поиска">
        <li v-for="hit in searchHits" :key="hit.chatId + ':' + hit.requestId + ':' + hit.kind">
          <button type="button" class="link-button" @click="store.openSearchHit(hit)">
            {{ hit.chatTitle || 'Чат' }} · {{ hit.kind === 'title' ? 'название' : hit.kind === 'question' ? 'вопрос' : 'ответ' }}
            <span v-if="hit.ordinal"> · обмен {{ hit.ordinal }}</span>
          </button>
          <p class="assistant-muted">{{ hit.snippet }}</p>
        </li>
      </ul>
      <button v-if="searchCursor" class="ghost" type="button" :disabled="searchLoading" @click="loadMoreSearch()">Ещё результаты</button>
      <p v-if="exportNotice" role="status">{{ exportNotice }}</p>
      <p v-if="exportError && !exportPreview" class="message error" role="alert">{{ exportError }}</p>
    </div>
    <div ref="scroll" class="assistant-scroll" @scroll="onScroll">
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

      <section v-if="historyNoticeRequired" class="assistant-notice assistant-draft" role="alertdialog" aria-labelledby="history-notice-title">
        <h3 id="history-notice-title">История чатов сохраняется в профиле базы</h3>
        <p>До первой записи Атлас сохраняет вопросы, ответы и использованные фрагменты источников (включая фрагменты черновиков) в локальном файле истории профиля рядом с индексом документов. Данные не синхронизируются через Git и не шифруются отдельно средствами Атласа.</p>
        <p>Удалить можно отдельный чат (вместе с его снимками, отметками и возможностью отменить правки) или весь профиль базы через «Забыть базу». Документы базы при удалении истории не изменяются.</p>
        <button class="button primary" type="button" @click="store.acknowledgeHistoryNotice()">Понятно</button>
      </section>
      <p v-if="!historyAvailable" class="message error" role="alert">{{ historyStoreError || 'История ассистента недоступна; остальные функции базы продолжают работать.' }}</p>
      <section v-if="verifying" class="assistant-draft" aria-label="Проверка источников чата">
        <p role="status">Проверка источников: {{ verifyProgress.done }} из {{ verifyProgress.total || '…' }}</p>
        <button class="ghost" type="button" @click="store.cancelChatVerification()">Отменить проверку</button>
      </section>
      <p v-if="verifyError" class="message error" role="alert">
        {{ verifyError }}
        <button class="button" type="button" @click="retryVerification()">Повторить проверку</button>
      </p>
      <section v-if="activeVerification?.issues?.length" class="assistant-draft assistant-verification" aria-label="Изменения в источниках">
        <h3>Изменения в источниках прежних ответов</h3>
        <p v-if="activeVerification.cancelled" role="status">Проверка отменена; часть источников не проверена.</p>
        <ul>
          <li v-for="(issue, index) in activeVerification.issues" :key="index">
            Обмен {{ issue.ordinal || '—' }}: {{ issue.reason }}<span v-if="issue.path"> · {{ issue.path }}</span>
          </li>
        </ul>
        <p class="assistant-muted">При продолжении будут использованы заново собранные актуальные источники; устаревшие реплики не включаются автоматически.</p>
      </section>
      <div class="assistant-feed" aria-label="Лента диалога">
        <p v-if="activeChat?.loading" role="status" class="assistant-muted">Загрузка истории чата…</p>
        <p v-if="activeChat?.error" class="message error" role="alert">
          {{ activeChat.error }}
          <button class="button" type="button" @click="store.reloadActiveChat()">Повторить загрузку</button>
        </p>
        <button
          v-if="activeChat?.nextCursor" class="ghost" type="button" :disabled="activeChat.loadingOlder"
          @click="loadOlderMessages()"
        >{{ activeChat.loadingOlder ? 'Загрузка старых сообщений…' : 'Загрузить более ранние сообщения' }}</button>
        <AssistantExchange
          v-for="item in activeChat?.exchanges ?? []" :key="item.answer.requestId"
          :data-request-id="item.answer.requestId"
          :exchange="item" :session-id="sessionId"
          @cite="sourceId => showCitation(item.answer.requestId, sourceId)"
          @repeat="question = item.question; focus()"
          @copy="copyMessage"
          @applied="results => taskApplied(item.answer.requestId, results)"
          @generated="taskGenerated"
        />
        <p v-if="activeChat && !activeChat.loading && !activeChat.exchanges.length" class="assistant-muted">Задайте вопрос, чтобы начать диалог.</p>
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
      <section v-if="continuity?.continuity?.issues?.length" class="assistant-draft assistant-continuity" aria-label="Предупреждение об источниках">
        <h3>Перед продолжением чата</h3>
        <p>Источники прежних ответов изменились. Новый запрос будет использовать заново собранные актуальные источники; устаревшие реплики в него не попадут.</p>
        <ul>
          <li v-for="(issue, index) in continuity.continuity.issues" :key="index">
            Обмен {{ issue.ordinal || '—' }}: {{ issue.reason }}<span v-if="issue.path"> · {{ issue.path }}</span>
          </li>
        </ul>
        <div class="row-actions">
          <button type="button" class="button primary" :disabled="preparing" @click="store.confirmContinuity()">Ознакомлен, продолжить</button>
          <button type="button" class="button" :disabled="preparing" @click="store.dismissContinuity('Отправка отменена.')">Отмена</button>
        </div>
      </section>
      <p v-if="!ready" class="assistant-muted">
        {{ settings?.mode === 'OFF' ? 'Ассистент выключен для этой базы.' :
          settings?.profileId === 'router' && settings.mode !== 'EXTERNAL_REVIEW' ? 'Политика базы разрешает только локальную модель.' : 'Настройте выбранную модель.' }}
      </p>
      <label>Режим
        <select v-model="mode">
          <option value="question">Вопрос</option>
          <option value="edit">Правка</option>
          <option value="review">Ревизия</option>
          <option value="generate">Генерация документа</option>
          <option value="diagram">Диаграмма</option>
          <option value="change-review">Анализ изменений</option>
        </select>
      </label>
      <label v-if="mode === 'diagram'">Движок диаграммы
        <select v-model="engine">
          <option value="mermaid">Mermaid</option>
          <option value="plantuml">PlantUML</option>
        </select>
      </label>
      <label v-if="mode === 'generate'">Тип документа
        <select v-model="docType">
          <option value="hld">HLD</option>
          <option value="lld">LLD</option>
          <option value="adr">ADR</option>
          <option value="rfc">RFC</option>
          <option value="api">Спецификация API</option>
          <option value="spec">Функциональная спецификация</option>
          <option value="requirements">Технические требования</option>
          <option value="data-model">Модель данных</option>
          <option value="glossary">Глоссарий терминов</option>
          <option value="faq">FAQ</option>
        </select>
      </label>
      <label v-if="commands.length || commandId">Команда
        <select v-model="commandId">
          <option value="">Без команды</option>
          <option v-for="item in commands" :key="item.path" :value="item.path" :disabled="!item.available">
            {{ item.name }}{{ item.available ? '' : ' — ' + item.reason }}
          </option>
        </select>
      </label>
      <p v-if="commandsError" class="assistant-muted">{{ commandsError }}</p>
      <p v-if="selectedCommand" class="assistant-muted">
        Команда «{{ selectedCommand.name }}»: режим {{ selectedCommand.mode }}, провайдер {{ selectedCommand.provider === 'local' ? 'локальный' : 'внешний' }}.
      </p>
      <label>Область
        <select v-model="scope" :disabled="mode === 'change-review' || !!commandId" @change="overview = false">
          <option value="vault">Вся база</option>
          <option value="folder" :disabled="!workspace.selectedFolder">Выбранная папка</option>
          <option value="document" :disabled="!workspace.current">Открытый документ</option>
          <option value="selection" :disabled="!selection">Выделение</option>
        </select>
      </label>
      <section v-if="mode === 'change-review'" class="assistant-form" aria-label="Диапазон версий">
        <p v-if="historyError" class="message error" role="alert">{{ historyError }}</p>
        <template v-else>
          <label>Базовая версия
            <select v-model="fromCommit">
              <option value="">Не выбрана</option>
              <option v-for="commit in history" :key="commit.oid" :value="commit.oid">{{ commit.subject }} · {{ commit.time.slice(0, 10) }}</option>
            </select>
          </label>
          <label>Целевая версия
            <select v-model="toCommit">
              <option value="">Не выбрана</option>
              <option v-for="commit in history" :key="commit.oid" :value="commit.oid">{{ commit.subject }} · {{ commit.time.slice(0, 10) }}</option>
            </select>
          </label>
          <div class="row-actions">
            <button type="button" class="button" :disabled="rangeLoading || !fromCommit || !toCommit || fromCommit === toCommit" @click="loadRange()">
              {{ rangeLoading ? 'Чтение diff…' : 'Показать состав файлов' }}
            </button>
            <button type="button" class="ghost" :disabled="rangeLoading" @click="loadHistory()">Обновить историю</button>
          </div>
          <p v-if="rangeError" class="message error" role="alert">{{ rangeError }}</p>
          <ul v-if="rangeFiles.length" class="assistant-range" aria-label="Состав диапазона">
            <li v-for="file in rangeFiles" :key="file.path">{{ file.path }}<span v-if="!file.diff"> · diff не загружен</span></li>
          </ul>
          <p v-if="rangeFiles.length" class="assistant-muted">Файлов в диапазоне: {{ rangeTotal }}<span v-if="rangeTruncated"> · диапазон требует сужения</span>.</p>
        </template>
      </section>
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
          :disabled="busy || !ready || !historyAvailable || historyNoticeRequired || dirty || modeBlocked || !question.trim() || (scope === 'selection' && !selection) || (scope === 'document' && !workspace.current)"
        >
          {{ preparing ? 'Подготовка…' : settings?.profileId === 'router' ? 'Просмотреть запрос' : mode === 'question' ? 'Задать вопрос' : 'Выполнить задачу' }}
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
      <section v-if="review.context?.length" aria-label="Включённые реплики">
        <h3>Включённые реплики истории</h3>
        <div v-for="reply in review.context" :key="reply.requestId" class="assistant-context">
          <p>Обмен {{ reply.ordinal }}<span v-if="reply.masked"> · маскировано</span></p>
          <p class="assistant-muted">Вопрос</p>
          <pre>{{ reply.question }}</pre>
          <p class="assistant-muted">Ответ</p>
          <pre>{{ reply.answer }}</pre>
        </div>
      </section>
      <section v-if="review.continuity?.issues?.length" class="assistant-draft">
        <h3>Изменения источников прежних ответов</h3>
        <ul>
          <li v-for="(issue, index) in review.continuity.issues" :key="index">
            Обмен {{ issue.ordinal || '—' }}: {{ issue.reason }}<span v-if="issue.path"> · {{ issue.path }}</span>
          </li>
        </ul>
        <label class="assistant-review-source">
          <input type="checkbox" :checked="reviewContinuityAck" :disabled="preparing" @change="setReviewAck"> Ознакомлен с изменениями источников
        </label>
      </section>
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
        <button
          type="button" class="button primary"
          :disabled="refining || preparing || !review.sources.length || (!!review.continuity?.issues?.length && !reviewContinuityAck)"
          @click="store.confirmReview()"
        >
          Подтвердить и отправить
        </button>
      </div>
    </dialog>
    <dialog ref="deleteDialog" class="dialog" aria-labelledby="delete-chat-title" @cancel.prevent="closeDelete()">
      <h2 id="delete-chat-title">Удалить чат?</h2>
      <p>Будут удалены сообщения, снимки цитат, результаты поиска, отметки и возможность отменить применённые в этом чате правки. Документы базы останутся без изменений.</p>
      <p v-if="deleteError" class="message error" role="alert">{{ deleteError }}</p>
      <div class="dialog-actions">
        <button type="button" class="button" :disabled="deleteBusy" @click="closeDelete()">Отмена</button>
        <button type="button" class="button primary" :disabled="deleteBusy || chatDeleteBlocked" @click="confirmDelete()">
          {{ deleteBusy ? 'Удаление…' : 'Удалить чат' }}
        </button>
      </div>
    </dialog>
    <dialog ref="exportDialog" class="dialog assistant-review" aria-labelledby="chat-export-title" @cancel.prevent="cancelExportDialog()">
      <template v-if="exportPreview">
        <h2 id="chat-export-title">Экспорт чата в Markdown</h2>
        <p>{{ exportPreview.title }} · {{ exportPreview.bytes }} байт · обменов: {{ exportPreview.included }}<span v-if="exportPreview.excluded"> · исключено: {{ exportPreview.excluded }}</span></p>
        <p v-if="exportPreview.warnings.length" class="message error" role="alert">
          Внимание: часть обменов исключена или требует проверки.
          <ul><li v-for="(warning, index) in exportPreview.warnings" :key="index">{{ warning }}</li></ul>
        </p>
        <p class="assistant-muted">Файл сохраняется локально в выбранное место вне базы и профиля. Содержимое снимков источников, ключи провайдера, служебные данные и резервные версии правок в экспорт не включаются. Текст экранирован и не содержит активного HTML.</p>
        <details open>
          <summary>Предварительный просмотр</summary>
          <pre data-testid="chat-export-preview">{{ exportPreview.markdown }}</pre>
        </details>
        <p v-if="exportError" class="message error" role="alert">{{ exportError }}</p>
        <div class="dialog-actions">
          <button type="button" class="button" :disabled="exporting" @click="cancelExportDialog()">Отмена</button>
          <button type="button" class="button primary" :disabled="exporting" @click="confirmExportDialog()">
            {{ exporting ? 'Экспорт…' : 'Подтвердить экспорт' }}
          </button>
        </div>
      </template>
    </dialog>
  </Teleport>
</template>
