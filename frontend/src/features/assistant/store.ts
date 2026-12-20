import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, explanation, type AnswerEvent, type app, type assistant } from '../../bridge'
import { app as modelsDTO, assistant as assistantModels } from '../../../wailsjs/go/models'

export type Scope = 'vault' | 'document' | 'folder' | 'selection'
export type TaskMode = 'question' | 'edit' | 'review' | 'generate' | 'diagram' | 'change-review'
export type QuestionInput = Pick<app.QuestionRequest, 'scope' | 'scopeId' | 'overview' | 'selection'> &
  Partial<Pick<app.QuestionRequest, 'mode' | 'engine' | 'docType' | 'fromCommit' | 'toCommit' | 'commandId'>>

export interface ExchangeFeedback {
  answer: boolean
  sources: string[]
}

export interface Exchange {
  question: string
  plan: assistant.Plan
  answer: assistant.Answer
  chatId?: string
  ordinal?: number
  contextRequestIds?: string[]
  feedback?: ExchangeFeedback
  operations?: assistant.EditOperation[]
  historical?: boolean
}

export interface Chat {
  id: string
  title: string
  pinned: boolean
  version: number
  createdAt: number
  updatedAt: number
  lastOrdinal: number
  exchanges: Exchange[]
  nextCursor: string
  loaded: boolean
  loading: boolean
  loadingOlder: boolean
  error: string
  generation: number
}

function normalizePlan(plan: assistant.Plan): assistant.Plan {
  const copy = { ...plan }
  copy.planId = ''
  copy.digest = ''
  copy.expiresAt = 0
  copy.preview = undefined
  copy.context = plan.context ?? []
  copy.continuity = undefined
  copy.sources = plan.sources ?? []
  return copy as unknown as assistant.Plan
}

function mapHistoryExchange(item: assistant.HistoryExchange): Exchange {
  const answer = { ...item.answer, draft: undefined, draftError: '' }
  const feedback = {
    answer: !!item.feedback?.answer,
    sources: Array.isArray(item.feedback?.sources) ? [...item.feedback.sources] : [],
  }
  return {
    question: item.question,
    plan: normalizePlan(item.plan),
    answer: answer as unknown as assistant.Answer,
    chatId: item.chatId,
    ordinal: item.ordinal,
    contextRequestIds: Array.isArray(item.contextRequestIds) ? [...item.contextRequestIds] : [],
    feedback,
    operations: Array.isArray(item.operations) ? [...item.operations] : [],
    historical: true,
  }
}

function toChat(source: assistant.Chat): Chat {
  const empty = source.lastOrdinal === 0
  return {
    id: source.id,
    title: source.title,
    pinned: !!source.pinned,
    version: source.version,
    createdAt: source.createdAt,
    updatedAt: source.updatedAt,
    lastOrdinal: source.lastOrdinal,
    exchanges: [],
    nextCursor: '',
    loaded: empty,
    loading: false,
    loadingOlder: false,
    error: '',
    generation: 0,
  }
}

export const useAssistant = defineStore('assistant', () => {
  const sessionId = ref('')
  const question = ref('')
  const submittedQuestion = ref('')
  const scope = ref<Scope>('vault')
  const overview = ref(false)
  const mode = ref<TaskMode>('question')
  const engine = ref<'mermaid' | 'plantuml'>('mermaid')
  const docType = ref<'hld' | 'lld' | 'adr' | 'rfc' | 'api' | 'spec' | 'requirements' | 'data-model' | 'glossary' | 'faq'>('hld')
  const commandId = ref('')
  const commands = ref<assistant.CommandView[]>([])
  const commandsError = ref('')
  const settings = ref<assistant.SettingsView>()
  const models = ref<string[]>([])
  const chats = ref<Chat[]>([])
  const activeChatId = ref('')
  const chatsCursor = ref('')
  const loadingChats = ref(false)
  const chatsError = ref('')
  const historyAvailable = ref(true)
  const historyNoticeRequired = ref(false)
  const historyError = ref('')
  const selectedContextIds = ref<string[]>([])
  const running = ref<{ chatId: string; requestId: string }>()
  const preparing = ref(false)
  const stopping = ref(false)
  const error = ref('')
  const settingsError = ref('')
  const review = ref<assistant.Plan>()
  const reviewContinuityAck = ref(false)
  const continuity = ref<assistant.Plan>()
  const refining = ref(false)
  const writingRequestIds = ref<string[]>([])

  const verification = ref<assistant.ChatVerification>()
  const verificationChatId = ref('')
  const verifying = ref(false)
  const verifyProgress = ref({ done: 0, total: 0 })
  const verifyJobId = ref('')
  const verifyError = ref('')

  const searchQuery = ref('')
  const searchHits = ref<assistant.ChatSearchHit[]>([])
  const searchCursor = ref('')
  const searchError = ref('')
  const searchLoading = ref(false)
  const searchAttempted = ref(false)
  const scrollTarget = ref<{ chatId: string; requestId: string; nonce: number }>()
  let scrollNonce = 0

  const exportPreview = ref<assistant.ChatExportPreview>()
  const exportError = ref('')
  const exportNotice = ref('')
  const exporting = ref(false)

  let reviewChatId = ''
  let reviewText = ''
  let reviewTimer: ReturnType<typeof setTimeout> | undefined
  let continuityChatId = ''
  let continuityText = ''
  let continuityTimer: ReturnType<typeof setTimeout> | undefined
  let reviewEpoch = 0
  let reviewCurrent: (() => boolean) | undefined
  let continuityCurrent: (() => boolean) | undefined
  let initPromise: Promise<void> | undefined
  let verifyPoll: ReturnType<typeof setInterval> | undefined
  let verifyGeneration = 0
  let searchEpoch = 0
  let epoch = 0
  let ticker: ReturnType<typeof setInterval> | undefined
  const snapshotting = new Set<string>()

  const activeChat = computed(() => chats.value.find(chat => chat.id === activeChatId.value))
  const busy = computed(() => preparing.value || !!running.value || !!review.value || !!continuity.value)
  const persistedQuestion = computed(() => submittedQuestion.value && question.value === submittedQuestion.value ? '' : question.value)
  const activeVerification = computed(() =>
    verification.value && verificationChatId.value === activeChatId.value ? verification.value : undefined)
  const chatDeleteBlocked = computed(() => {
    const chat = activeChat.value
    if (!chat) return true
    if (preparing.value) return true
    if (running.value?.chatId === chat.id) return true
    if (verifying.value && verificationChatId.value === chat.id) return true
    return chat.exchanges.some(item =>
      writingRequestIds.value.includes(item.answer.requestId) ||
      item.answer.status === 'running' ||
      !!item.answer.saveError ||
      (item.operations ?? []).some(operation => operation.status === 'preparing' || operation.status === 'uncertain' ||
        (operation.files ?? []).some(file => file.undoStatus === 'uncertain')))
  })
  const taskModes: readonly TaskMode[] = ['question', 'edit', 'review', 'generate', 'diagram', 'change-review']

  watch(question, value => {
    if (submittedQuestion.value && value !== submittedQuestion.value) submittedQuestion.value = ''
  })

  function resetChatState() {
    chats.value = []
    activeChatId.value = ''
    chatsCursor.value = ''
    loadingChats.value = false
    chatsError.value = ''
    selectedContextIds.value = []
    writingRequestIds.value = []
    verification.value = undefined
    verificationChatId.value = ''
    verifying.value = false
    verifyProgress.value = { done: 0, total: 0 }
    verifyJobId.value = ''
    verifyError.value = ''
    stopVerifyPolling()
    searchQuery.value = ''
    searchHits.value = []
    searchCursor.value = ''
    searchError.value = ''
    searchLoading.value = false
    searchAttempted.value = false
    scrollTarget.value = undefined
    exportPreview.value = undefined
    exportError.value = ''
    exportNotice.value = ''
    exporting.value = false
  }

  function bind(id: string, draft?: { question?: string; mode?: string }) {
    const previousSession = sessionId.value
    const previousVerifyJob = verifyJobId.value
    if (previousSession && previousVerifyJob && typeof bindings.CancelChatVerification === 'function') {
      void call(() => bindings.CancelChatVerification({ sessionId: previousSession, jobId: previousVerifyJob })).catch(() => {})
    }
    epoch++
    clearReview()
    clearContinuity()
    sessionId.value = id
    clearInterval(ticker)
    ticker = undefined
    snapshotting.clear()
    question.value = ''
    submittedQuestion.value = ''
    scope.value = 'vault'
    overview.value = false
    mode.value = 'question'
    engine.value = 'mermaid'
    docType.value = 'hld'
    commandId.value = ''
    commands.value = []
    commandsError.value = ''
    settings.value = undefined
    models.value = []
    running.value = undefined
    error.value = settingsError.value = ''
    preparing.value = stopping.value = false
    historyAvailable.value = true
    historyNoticeRequired.value = false
    historyError.value = ''
    resetChatState()
    if (id) restoreDraft(draft)
    initPromise = id ? initialize() : Promise.resolve()
    if (id) {
      void loadSettings()
      void loadCommands()
    }
  }

  async function initialize() {
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    try {
      const status = await call(() => bindings.HistoryStatus(ref))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
      historyAvailable.value = !!status?.available
      historyNoticeRequired.value = !!status?.noticeRequired
      historyError.value = historyAvailable.value ? '' : (status?.reason || 'История ассистента недоступна. Остальные функции базы продолжают работать.')
      if (!historyAvailable.value) return
      const page = await call(() => bindings.ListChats({ ...ref, cursor: '', limit: 30 }))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
      chatsCursor.value = page?.nextCursor ?? ''
      let list = (page?.chats ?? []).map(toChat)
      if (!list.length) {
        const chat = await call(() => bindings.NewChat(ref))
        if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
        list = [toChat(chat)]
      }
      chats.value = list
      sortChats()
      const first = chats.value[0]
      activeChatId.value = first.id
      if (!first.loaded) await loadInitialExchanges(first.id)
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
      if (activeChatId.value === first.id) await activateChat(first)
    } catch (reason) {
      if (myEpoch === epoch && ref.sessionId === sessionId.value) {
        historyAvailable.value = false
        historyError.value = explanation(reason)
      }
    }
  }

  function restoreDraft(draft?: { question?: string; mode?: string }) {
    const value = typeof draft?.question === 'string' ? draft.question.slice(0, 8192) : ''
    question.value = value
    submittedQuestion.value = ''
    if (typeof draft?.mode === 'string' && taskModes.includes(draft.mode as TaskMode)) {
      mode.value = draft.mode as TaskMode
    }
  }

  async function loadCommands() {
    const ref = { sessionId: sessionId.value }
    if (!ref.sessionId) return
    try {
      const list = await call(() => bindings.ListCommands(ref))
      if (ref.sessionId === sessionId.value) {
        commands.value = list
        commandsError.value = ''
        if (commandId.value && !list.some(command => command.path === commandId.value && command.available)) commandId.value = ''
      }
    } catch (reason) {
      if (ref.sessionId === sessionId.value) {
        commands.value = []
        commandsError.value = explanation(reason)
      }
    }
  }

  function sortChats() {
    chats.value = [...chats.value].sort((a, b) => {
      if (a.pinned !== b.pinned) return a.pinned ? -1 : 1
      if (a.updatedAt !== b.updatedAt) return b.updatedAt - a.updatedAt
      return a.id.localeCompare(b.id)
    })
  }

  async function loadMoreChats() {
    if (loadingChats.value || !chatsCursor.value || !historyAvailable.value) return
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    loadingChats.value = true
    try {
      const page = await call(() => bindings.ListChats({ ...ref, cursor: chatsCursor.value, limit: 30 }))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
      const known = new Set(chats.value.map(chat => chat.id))
      for (const item of page.chats ?? []) {
        if (!known.has(item.id)) {
          chats.value.push(toChat(item))
          known.add(item.id)
        }
      }
      chatsCursor.value = page.nextCursor ?? ''
      sortChats()
    } catch (reason) {
      if (myEpoch === epoch) chatsError.value = explanation(reason)
    } finally {
      if (myEpoch === epoch) loadingChats.value = false
    }
  }

  async function refreshChats() {
    if (!historyAvailable.value) return
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    try {
      const page = await call(() => bindings.ListChats({ ...ref, cursor: '', limit: 30 }))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
      chatsCursor.value = page.nextCursor ?? ''
      const existing = new Map(chats.value.map(chat => [chat.id, chat]))
      const next = (page.chats ?? []).map(item => {
        const old = existing.get(item.id)
        if (!old) return toChat(item)
        old.title = item.title
        old.version = item.version
        old.pinned = item.pinned
        old.updatedAt = item.updatedAt
        old.createdAt = item.createdAt
        old.lastOrdinal = Math.max(old.lastOrdinal, item.lastOrdinal)
        return old
      })
      if (next.length) {
        chats.value = next
        sortChats()
      }
    } catch {
      // Keep the local list; mutations report their own errors.
    }
  }

  async function loadInitialExchanges(chatId: string) {
    const chat = chats.value.find(item => item.id === chatId)
    if (!chat) return
    const ref = { sessionId: sessionId.value, chatId }
    const seq = ++chat.generation
    chat.loading = true
    chat.error = ''
    try {
      const page = await call(() => bindings.ListChatExchanges({ ...ref, cursor: '', limit: 30 }))
      const current = chats.value.find(item => item.id === chatId)
      if (ref.sessionId !== sessionId.value || !current || current.generation !== seq) return
      current.exchanges = (page.exchanges ?? []).map(mapHistoryExchange)
      current.nextCursor = page.nextCursor ?? ''
      current.loaded = true
      current.loading = false
    } catch (reason) {
      const current = chats.value.find(item => item.id === chatId)
      if (ref.sessionId !== sessionId.value || !current || current.generation !== seq) return
      current.error = explanation(reason)
      current.loading = false
      current.loaded = true
    }
  }

  async function reloadActiveChat() {
    const chat = activeChat.value
    if (!chat) return
    await loadInitialExchanges(chat.id)
  }

  async function loadOlderExchanges(chatId = activeChatId.value) {
    const chat = chats.value.find(item => item.id === chatId)
    if (!chat || !chat.nextCursor || chat.loadingOlder) return
    const ref = { sessionId: sessionId.value, chatId }
    const cursor = chat.nextCursor
    chat.loadingOlder = true
    chat.error = ''
    try {
      const page = await call(() => bindings.ListChatExchanges({ ...ref, cursor, limit: 30 }))
      const current = chats.value.find(item => item.id === chatId)
      if (ref.sessionId !== sessionId.value || !current || current.nextCursor !== cursor) return
      const known = new Set(current.exchanges.map(item => item.answer.requestId))
      const older = (page.exchanges ?? []).map(mapHistoryExchange).filter(item => !known.has(item.answer.requestId))
      current.exchanges = [...older, ...current.exchanges]
      current.nextCursor = page.nextCursor ?? ''
    } catch (reason) {
      const current = chats.value.find(item => item.id === chatId)
      if (ref.sessionId === sessionId.value && current && current.nextCursor === cursor) current.error = explanation(reason)
    } finally {
      const current = chats.value.find(item => item.id === chatId)
      if (current && current.nextCursor !== undefined) current.loadingOlder = false
    }
  }

  async function activateChat(chat: Chat) {
    const myEpoch = epoch
    if (!chat.loaded) await loadInitialExchanges(chat.id)
    if (myEpoch !== epoch || activeChatId.value !== chat.id) return
    if (!chat.error && chat.exchanges.length) {
      void startChatVerification(chat.id)
    } else if (!chat.exchanges.length) {
      stopVerification()
    }
  }

  function selectChat(id: string) {
    if (id === activeChatId.value) return
    const target = chats.value.find(chat => chat.id === id)
    if (!target) return
    if (review.value) void dismissReview('Чат изменён. Подготовьте запрос заново.')
    if (continuity.value) void dismissContinuity('Чат изменён. Подготовьте запрос заново.')
    activeChatId.value = id
    selectedContextIds.value = []
    exportNotice.value = ''
    void activateChat(target)
  }

  async function createBackendChat(): Promise<Chat | undefined> {
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    const chat = await call(() => bindings.NewChat(ref))
    if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return
    const view = toChat(chat)
    chats.value = [...chats.value, view]
    sortChats()
    return chats.value.find(item => item.id === view.id) ?? view
  }

  async function newChat() {
    if (!sessionId.value) return
    await initPromise
    if (!historyAvailable.value) return
    if (continuity.value) void dismissContinuity()
    try {
      const chat = await createBackendChat()
      if (!chat) return
      activeChatId.value = chat.id
      selectedContextIds.value = []
      exportNotice.value = ''
      stopVerification()
      verification.value = undefined
      verificationChatId.value = ''
    } catch (reason) {
      error.value = explanation(reason)
    }
  }

  async function renameChat(id: string, title: string) {
    const chat = chats.value.find(item => item.id === id)
    const value = title.trim()
    if (!chat || !value) return false
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    try {
      const updated = await call(() => bindings.RenameChat({ ...ref, chatId: id, title: value, version: chat.version }))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return false
      chat.title = updated.title
      chat.version = updated.version
      chat.updatedAt = updated.updatedAt
      sortChats()
      error.value = ''
      return true
    } catch (reason) {
      if (myEpoch === epoch) error.value = explanation(reason)
      return false
    }
  }

  async function pinChat(id: string, pinned: boolean) {
    const chat = chats.value.find(item => item.id === id)
    if (!chat) return false
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    try {
      const updated = await call(() => bindings.PinChat({ ...ref, chatId: id, pinned, version: chat.version }))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return false
      chat.pinned = updated.pinned
      chat.version = updated.version
      chat.updatedAt = updated.updatedAt
      sortChats()
      error.value = ''
      return true
    } catch (reason) {
      if (myEpoch === epoch) error.value = explanation(reason)
      return false
    }
  }

  async function deleteChat(id: string) {
    const chat = chats.value.find(item => item.id === id)
    if (!chat) return false
    if (id === activeChatId.value && chatDeleteBlocked.value) {
      error.value = 'Дождитесь завершения записи или сверки перед удалением чата.'
      return false
    }
    const ref = { sessionId: sessionId.value }
    const myEpoch = epoch
    try {
      await call(() => bindings.DeleteChat({ ...ref, chatId: id }))
      if (myEpoch !== epoch || ref.sessionId !== sessionId.value) return false
      const wasActive = activeChatId.value === id
      chats.value = chats.value.filter(item => item.id !== id)
      if (wasActive) {
        if (verificationChatId.value === id) stopVerification()
        verification.value = undefined
        verificationChatId.value = ''
        selectedContextIds.value = []
        if (!chats.value.length) {
          const created = await createBackendChat()
          if (created) activeChatId.value = created.id
        } else {
          const next = chats.value[0]
          activeChatId.value = next.id
          void activateChat(next)
        }
      }
      error.value = ''
      return true
    } catch (reason) {
      if (myEpoch === epoch) error.value = explanation(reason)
      return false
    }
  }

  async function loadSettings() {
    const ref = { sessionId: sessionId.value }
    try {
      const local = await call(() => bindings.ModelSettings(ref))
      if (ref.sessionId === sessionId.value) {
        settings.value = local
        settingsError.value = ''
      }
    } catch (reason) {
      if (ref.sessionId === sessionId.value) settingsError.value = explanation(reason)
    }
  }

  async function saveSettings(config: assistant.Settings) {
    const ref = { sessionId: sessionId.value }
    settingsError.value = ''
    try {
      const updated = await call(() => bindings.SaveProfile(new modelsDTO.ModelSettingsRequest({ ...ref, settings: config })))
      if (ref.sessionId !== sessionId.value) return false
      if (settings.value?.baseUrl !== updated.baseUrl || settings.value?.profileId !== updated.profileId) models.value = []
      settings.value = updated
      if (review.value) void dismissReview('Настройки изменились. Подготовьте запрос заново.')
      if (continuity.value) void dismissContinuity('Настройки изменились. Подготовьте запрос заново.')
      return true
    } catch (reason) {
      if (ref.sessionId === sessionId.value) settingsError.value = explanation(reason)
      return false
    }
  }

  async function setSecret(profileId: string, secret: string) {
    const ref = { sessionId: sessionId.value }
    settingsError.value = ''
    try {
      const updated = await call(() => bindings.SetSecret({ ...ref, profileId, secret }))
      if (ref.sessionId === sessionId.value) {
        settings.value = updated
        if (review.value) void dismissReview('Ключ изменился. Подготовьте запрос заново.')
        if (continuity.value) void dismissContinuity('Ключ изменился. Подготовьте запрос заново.')
      }
    } catch (reason) {
      if (ref.sessionId === sessionId.value) settingsError.value = explanation(reason)
    }
  }

  async function probe() {
    const ref = { sessionId: sessionId.value }
    settingsError.value = ''
    models.value = []
    try {
      const found = await call(() => bindings.Probe(ref))
      if (ref.sessionId !== sessionId.value) return false
      models.value = found.models
      return true
    } catch (reason) {
      if (ref.sessionId === sessionId.value) settingsError.value = explanation(reason)
      return false
    }
  }

  function planRequest(plan: assistant.Plan, session = sessionId.value): app.QuestionPlanRequest {
    return { sessionId: session, planId: plan.planId, digest: plan.digest }
  }

  function clearReview() {
    reviewEpoch++
    clearTimeout(reviewTimer)
    reviewTimer = undefined
    reviewCurrent = undefined
    reviewChatId = ''
    reviewText = ''
    reviewContinuityAck.value = false
    review.value = undefined
    refining.value = false
  }

  function clearContinuity() {
    clearTimeout(continuityTimer)
    continuityTimer = undefined
    continuityCurrent = undefined
    continuityChatId = ''
    continuityText = ''
    continuity.value = undefined
  }

  async function dismissReview(message = '') {
    const plan = review.value
    if (!plan) return
    const request = planRequest(plan)
    clearReview()
    if (message) error.value = message
    try {
      await call(() => bindings.CancelQuestion(request))
    } catch (reason) {
      if (request.sessionId === sessionId.value && !review.value && !error.value) error.value = explanation(reason)
    }
  }

  async function dismissContinuity(message = '') {
    const plan = continuity.value
    if (!plan) return
    const request = planRequest(plan)
    clearContinuity()
    if (message) error.value = message
    try {
      await call(() => bindings.CancelQuestion(request))
    } catch (reason) {
      if (request.sessionId === sessionId.value && !continuity.value && !error.value) error.value = explanation(reason)
    }
  }

  function validateReview() {
    if (review.value && !reviewCurrent?.()) {
      void dismissReview('Вопрос или источник изменился. Подготовьте запрос заново.')
      return false
    }
    return !!review.value
  }

  function validateContinuity() {
    if (continuity.value && !continuityCurrent?.()) {
      void dismissContinuity('Вопрос или источник изменился. Подготовьте запрос заново.')
      return false
    }
    return !!continuity.value
  }

  async function excludeSource(sourceId: string) {
    const plan = review.value
    if (!plan || !validateReview() || refining.value || preparing.value) return
    const request = planRequest(plan)
    const id = reviewEpoch
    const keepSourceIds = plan.sources.filter(source => source.id !== sourceId).map(source => source.id)
    refining.value = true
    try {
      const refined = await call(() => bindings.RefinePlan({ ...request, keepSourceIds }))
      if (id !== reviewEpoch || !validateReview()) {
        if (request.sessionId === sessionId.value) await call(() => bindings.CancelQuestion(planRequest(refined)))
        return
      }
      review.value = refined
      reviewContinuityAck.value = false
    } catch (reason) {
      if (id === reviewEpoch) await dismissReview(explanation(reason))
    } finally {
      if (id === reviewEpoch) refining.value = false
    }
  }

  async function ask(input: QuestionInput, current: () => boolean) {
    if (busy.value || !sessionId.value) return
    await initPromise
    if (!sessionId.value || busy.value) return
    if (!historyAvailable.value || !activeChatId.value) {
      error.value = historyError.value || 'История ассистента недоступна.'
      return
    }
    const ref = { sessionId: sessionId.value }
    const id = ++epoch
    const chatId = activeChatId.value
    const text = question.value.trim()
    const contextIds = [...selectedContextIds.value]
    preparing.value = true
    error.value = ''
    try {
      const plan = await call(() => bindings.PrepareQuestion(new modelsDTO.QuestionRequest({
        ...ref, ...input, question: text, chatId, contextRequestIds: contextIds,
      })))
      const request = planRequest(plan, ref.sessionId)
      if (epoch !== id || !current() || question.value.trim() !== text || activeChatId.value !== chatId) {
        if (ref.sessionId === sessionId.value) {
          await call(() => bindings.CancelQuestion(request))
          if (epoch === id) error.value = 'Вопрос, чат или источник изменился. Отправьте вопрос заново.'
        }
        return
      }
      if (plan.preview) {
        reviewCurrent = current
        reviewChatId = chatId
        reviewText = text
        reviewContinuityAck.value = false
        review.value = plan
        reviewTimer = setTimeout(() => {
          void dismissReview('Срок просмотра истёк. Подготовьте запрос заново.')
        }, Math.max(0, plan.expiresAt - Date.now()))
        return
      }
      if (plan.continuity?.issues?.length) {
        continuityCurrent = current
        continuityChatId = chatId
        continuityText = text
        continuity.value = plan
        continuityTimer = setTimeout(() => {
          void dismissContinuity('Срок ожидания истёк. Подготовьте запрос заново.')
        }, Math.max(0, (plan.expiresAt || Date.now() + 120000) - Date.now()))
        return
      }
      const started = await call(() => bindings.Send(request))
      if (epoch !== id) return
      if (question.value.trim() === text) submittedQuestion.value = question.value
      await startedAnswer(plan, text, started.requestId, started.chatId || plan.chatId || chatId, started)
    } catch (reason) {
      if (epoch === id) error.value = explanation(reason)
    } finally {
      if (epoch === id) preparing.value = false
    }
  }

  async function confirmContinuity() {
    const plan = continuity.value
    if (!plan || !validateContinuity() || preparing.value) return
    const request = planRequest(plan)
    const id = epoch
    const sessionEpoch = epoch
    const text = continuityText
    const chatId = continuityChatId
    const digest = plan.continuity?.digest ?? ''
    const formText = question.value.trim()
    preparing.value = true
    error.value = ''
    try {
      const started = await call(() => bindings.SendWithContinuity({ ...request, continuityDigest: digest }))
      if (id !== epoch || sessionEpoch !== epoch) return
      clearContinuity()
      // Keep the original question if the user has not changed the input while waiting.
      if (question.value.trim() === formText || !formText) submittedQuestion.value = question.value
      const originalText = text || formText
      await startedAnswer(plan, originalText, started.requestId, started.chatId || plan.chatId || chatId, started)
    } catch (reason) {
      if (id === epoch) {
        clearContinuity()
        error.value = explanation(reason)
      }
    } finally {
      if (sessionEpoch === epoch) preparing.value = false
    }
  }

  async function confirmReview() {
    const plan = review.value
    if (!plan || !validateReview() || refining.value || preparing.value || !plan.sources.length) return
    if (plan.continuity?.issues?.length && !reviewContinuityAck.value) {
      error.value = 'Подтвердите ознакомление с изменениями источников.'
      return
    }
    const request = planRequest(plan)
    const id = reviewEpoch
    const sessionEpoch = epoch
    const text = reviewText || question.value.trim()
    const chatId = reviewChatId
    const digest = plan.continuity?.digest ?? ''
    clearTimeout(reviewTimer)
    reviewTimer = undefined
    preparing.value = true
    error.value = ''
    try {
      const started = await call(() => plan.continuity?.issues?.length
        ? bindings.ConfirmQuestionWithContinuity({ ...request, continuityDigest: digest })
        : bindings.ConfirmQuestion(request))
      if (id !== reviewEpoch || sessionEpoch !== epoch) return
      if (question.value.trim() === text) submittedQuestion.value = question.value
      clearReview()
      await startedAnswer(plan, text, started.requestId, started.chatId || plan.chatId || chatId, started)
    } catch (reason) {
      if (id === reviewEpoch) await dismissReview(explanation(reason))
    } finally {
      if (sessionEpoch === epoch) preparing.value = false
    }
  }

  function toggleReviewContinuityAck(value: boolean) {
    reviewContinuityAck.value = value
  }

  function toggleContext(requestId: string) {
    const exchange = activeChat.value?.exchanges.find(item => item.answer.requestId === requestId)
    if (!exchange || exchange.answer.status !== 'complete') return
    const selected = selectedContextIds.value
    selectedContextIds.value = selected.includes(requestId)
      ? selected.filter(id => id !== requestId)
      : [...selected, requestId]
    if (review.value) void dismissReview('Выбор реплик изменился. Подготовьте запрос заново.')
    if (continuity.value) void dismissContinuity('Выбор реплик изменился. Подготовьте запрос заново.')
  }

  function isContextSelected(requestId: string) {
    return selectedContextIds.value.includes(requestId)
  }

  async function startedAnswer(plan: assistant.Plan, text: string, requestId: string, chatId: string, started?: { chatId?: string; title?: string; ordinal?: number }) {
    const chat = chats.value.find(item => item.id === chatId) ?? activeChat.value
    if (!chat) return
    const answer = new assistantModels.Answer({ requestId, seq: 0, text: '', status: 'running', mode: plan.mode ?? 'question',
      code: '', finishReason: '', retryAfter: '', citedIds: [], unknownIds: [] })
    const first = chat.exchanges.length === 0
    const startedTitle = started?.title && started.title !== 'Новый чат' ? started.title : ''
    const title = first
      ? (startedTitle || text.slice(0, 60) || 'Новый чат')
      : (startedTitle || chat.title)
    chat.title = title
    chat.exchanges = [...chat.exchanges, {
      question: text, plan, answer, chatId: chat.id, ordinal: started?.ordinal,
      contextRequestIds: [...selectedContextIds.value],
      feedback: { answer: false, sources: [] }, operations: [], historical: false,
    }]
    selectedContextIds.value = []
    chat.loaded = true
    chat.updatedAt = Date.now()
    if (started?.ordinal) chat.lastOrdinal = Math.max(chat.lastOrdinal, started.ordinal)
    sortChats()
    running.value = { chatId: chat.id, requestId }
    clearInterval(ticker)
    ticker = setInterval(() => { void snapshot(requestId) }, 1000)
    await snapshot(requestId)
  }

  function findExchange(requestId: string) {
    for (const chat of chats.value) {
      const match = chat.exchanges.find(item => item.answer.requestId === requestId)
      if (match) return match
    }
    return undefined
  }

  function citationSnapshot(requestId: string, sourceId: string) {
    const exchange = findExchange(requestId)
    if (!exchange?.answer.citedIds.includes(sourceId)) return
    return exchange.plan.sources.find(source => source.id === sourceId)
  }

  async function snapshot(id: string) {
    if (snapshotting.has(id)) return
    const ref = { sessionId: sessionId.value, requestId: id }
    snapshotting.add(id)
    try {
      const answer = await call(() => bindings.AnswerSnapshot(ref))
      if (ref.sessionId !== sessionId.value || answer.requestId !== id) return
      const exchange = findExchange(id)
      if (exchange && answer.seq >= exchange.answer.seq) exchange.answer = answer
      if (running.value?.requestId === id && answer.status !== 'running') {
        clearInterval(ticker)
        ticker = undefined
        running.value = undefined
        stopping.value = false
        if (answer.chatId) {
          const chat = chats.value.find(item => item.id === answer.chatId)
          if (chat) {
            chat.updatedAt = Date.now()
            sortChats()
          }
        }
      }
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    } finally {
      snapshotting.delete(id)
    }
  }

  function receive(event: AnswerEvent) {
    const run = running.value
    if (event.sessionId !== sessionId.value || !run || event.requestId !== run.requestId) return
    const chat = chats.value.find(item => item.id === run.chatId)
    const match = chat?.exchanges.find(item => item.answer.requestId === event.requestId)
    if (!match || event.seq <= match.answer.seq) return
    if (event.topic === 'answer.done' || event.seq !== match.answer.seq + 1) {
      void snapshot(event.requestId)
      return
    }
    if (stopping.value) return
    match.answer.text += event.text
    match.answer.seq = event.seq
  }

  async function stop() {
    const run = running.value
    if (!run || stopping.value) return
    const ref = { sessionId: sessionId.value, requestId: run.requestId }
    stopping.value = true
    try {
      await call(() => bindings.Stop(ref))
      if (ref.sessionId === sessionId.value) await snapshot(ref.requestId)
    } catch (reason) {
      if (ref.sessionId === sessionId.value) {
        error.value = explanation(reason)
        stopping.value = false
      }
    }
  }

  async function retrySave(requestId: string) {
    const ref = { sessionId: sessionId.value, requestId }
    try {
      await call(() => bindings.RetrySaveAnswer(ref))
      if (ref.sessionId === sessionId.value) await snapshot(requestId)
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    }
  }

  function setAnswerWriting(requestId: string, busy: boolean) {
    const current = writingRequestIds.value
    if (busy) {
      if (!current.includes(requestId)) writingRequestIds.value = [...current, requestId]
    } else {
      writingRequestIds.value = current.filter(id => id !== requestId)
    }
  }

  async function refreshOperations(requestId: string) {
    const ref = { sessionId: sessionId.value, requestId }
    try {
      const operations = await call(() => bindings.EditOperations(ref))
      if (ref.sessionId !== sessionId.value) return
      const exchange = findExchange(requestId)
      if (exchange) exchange.operations = [...(operations ?? [])]
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    }
  }

  async function setAnswerFeedback(requestId: string, active: boolean) {
    const ref = { sessionId: sessionId.value, requestId, active }
    const exchange = findExchange(requestId)
    try {
      await call(() => bindings.SetAnswerFeedback(ref))
      if (ref.sessionId !== sessionId.value || !exchange) return
      exchange.feedback ??= { answer: false, sources: [] }
      exchange.feedback.answer = active
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    }
  }

  async function setSourceFeedback(requestId: string, sourceId: string, active: boolean) {
    const ref = { sessionId: sessionId.value, requestId, sourceId, active }
    const exchange = findExchange(requestId)
    try {
      await call(() => bindings.SetSourceFeedback(ref))
      if (ref.sessionId !== sessionId.value || !exchange) return
      exchange.feedback ??= { answer: false, sources: [] }
      const set = new Set(exchange.feedback.sources)
      if (active) set.add(sourceId)
      else set.delete(sourceId)
      exchange.feedback.sources = [...set]
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    }
  }

  async function acknowledgeHistoryNotice() {
    if (!historyNoticeRequired.value) return
    const ref = { sessionId: sessionId.value }
    try {
      await call(() => bindings.AcknowledgeHistoryNotice(ref))
      if (ref.sessionId === sessionId.value) historyNoticeRequired.value = false
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    }
  }

  function stopVerifyPolling() {
    clearInterval(verifyPoll)
    verifyPoll = undefined
  }

  function stopVerification() {
    verifyGeneration++
    stopVerifyPolling()
    const job = verifyJobId.value
    const ref = { sessionId: sessionId.value }
    verifyJobId.value = ''
    verifying.value = false
    verifyProgress.value = { done: 0, total: 0 }
    if (job && typeof bindings.CancelChatVerification === 'function') {
      void call(() => bindings.CancelChatVerification({ ...ref, jobId: job })).catch(() => {})
    }
  }

  async function startChatVerification(chatId = activeChatId.value) {
    if (!chatId || !historyAvailable.value || typeof bindings.StartChatVerification !== 'function') return
    stopVerifyPolling()
    const generation = ++verifyGeneration
    const ref = { sessionId: sessionId.value }
    verificationChatId.value = chatId
    verifying.value = true
    verifyProgress.value = { done: 0, total: 0 }
    verifyError.value = ''
    verification.value = undefined
    try {
      const started = await call(() => bindings.StartChatVerification({ ...ref, chatId }))
      if (generation !== verifyGeneration || ref.sessionId !== sessionId.value || verificationChatId.value !== chatId) return
      verifyJobId.value = started.jobId
      verifyProgress.value = { done: started.done ?? 0, total: started.total ?? 0 }
      const poll = async () => {
        if (generation !== verifyGeneration || ref.sessionId !== sessionId.value) return
        try {
          const status = await call(() => bindings.ChatVerifyStatus({ ...ref, jobId: started.jobId }))
          if (generation !== verifyGeneration || ref.sessionId !== sessionId.value || verificationChatId.value !== chatId) return
          verifyProgress.value = { done: status.done ?? 0, total: status.total ?? 0 }
          if (status.status === 'ready' || status.status === 'failed' || status.status === 'cancelled') {
            stopVerifyPolling()
            verifying.value = false
            verifyJobId.value = ''
            if (status.status === 'ready') verification.value = status.verification
            else if (status.status === 'failed') verifyError.value = status.error || 'Не удалось проверить источники чата.'
          }
        } catch (reason) {
          if (generation === verifyGeneration) {
            stopVerifyPolling()
            verifying.value = false
            verifyError.value = explanation(reason)
          }
        }
      }
      verifyPoll = setInterval(() => { void poll() }, 250)
      void poll()
    } catch (reason) {
      if (generation === verifyGeneration && ref.sessionId === sessionId.value) {
        verifying.value = false
        verifyError.value = explanation(reason)
      }
    }
  }

  async function cancelChatVerification() {
    const job = verifyJobId.value
    if (!job) {
      stopVerifyPolling()
      verifying.value = false
      return
    }
    const ref = { sessionId: sessionId.value }
    try {
      await call(() => bindings.CancelChatVerification({ ...ref, jobId: job }))
      if (ref.sessionId === sessionId.value) {
        stopVerifyPolling()
        verifying.value = false
        verifyJobId.value = ''
      }
    } catch (reason) {
      if (ref.sessionId === sessionId.value) verifyError.value = explanation(reason)
    }
  }

  async function search(reset = true) {
    const query = searchQuery.value.trim()
    if (!query) {
      searchHits.value = []
      searchCursor.value = ''
      searchError.value = ''
      searchAttempted.value = false
      return
    }
    if (searchLoading.value && !reset) return
    const ref = { sessionId: sessionId.value }
    const id = ++searchEpoch
    const myEpoch = epoch
    searchLoading.value = true
    searchError.value = ''
    if (reset) {
      searchAttempted.value = false
      searchHits.value = []
      searchCursor.value = ''
    }
    try {
      const page = await call(() => bindings.SearchChats({ ...ref, query, cursor: reset ? '' : searchCursor.value, limit: 20 }))
      if (id !== searchEpoch || myEpoch !== epoch || ref.sessionId !== sessionId.value || searchQuery.value.trim() !== query) return
      searchHits.value = reset ? [...(page.hits ?? [])] : [...searchHits.value, ...(page.hits ?? [])]
      searchCursor.value = page.nextCursor ?? ''
      searchAttempted.value = true
    } catch (reason) {
      if (id === searchEpoch && myEpoch === epoch && ref.sessionId === sessionId.value) {
        searchError.value = explanation(reason)
        searchAttempted.value = true
      }
    } finally {
      if (id === searchEpoch && myEpoch === epoch) searchLoading.value = false
    }
  }

  function clearSearch() {
    searchEpoch++
    searchQuery.value = ''
    searchHits.value = []
    searchCursor.value = ''
    searchError.value = ''
    searchLoading.value = false
    searchAttempted.value = false
  }

  async function openSearchHit(hit: assistant.ChatSearchHit) {
    if (hit.chatId !== activeChatId.value) {
      selectChat(hit.chatId)
    }
    const chat = chats.value.find(item => item.id === hit.chatId)
    if (!chat) return
    if (!hit.requestId) {
      scrollTarget.value = { chatId: chat.id, requestId: '', nonce: ++scrollNonce }
      return
    }
    let found = chat.exchanges.some(item => item.answer.requestId === hit.requestId)
    let guard = 0
    while (!found && chat.nextCursor && guard < 100) {
      guard++
      const cursor = chat.nextCursor
      const ref = { sessionId: sessionId.value, chatId: chat.id }
      try {
        const page = await call(() => bindings.ListChatExchanges({ ...ref, cursor, limit: 30 }))
        const current = chats.value.find(item => item.id === chat.id)
        if (!current || ref.sessionId !== sessionId.value || current.nextCursor !== cursor) break
        const known = new Set(current.exchanges.map(item => item.answer.requestId))
        const older = (page.exchanges ?? []).map(mapHistoryExchange).filter(item => !known.has(item.answer.requestId))
        current.exchanges = [...older, ...current.exchanges]
        current.nextCursor = page.nextCursor ?? ''
        found = current.exchanges.some(item => item.answer.requestId === hit.requestId)
      } catch (reason) {
        if (ref.sessionId === sessionId.value) error.value = explanation(reason)
        break
      }
    }
    if (found) scrollTarget.value = { chatId: chat.id, requestId: hit.requestId, nonce: ++scrollNonce }
  }

  async function openExport() {
    const chat = activeChat.value
    if (!chat || exporting.value) return
    exporting.value = true
    exportError.value = ''
    exportNotice.value = ''
    const ref = { sessionId: sessionId.value, chatId: chat.id }
    try {
      const preview = await call(() => bindings.PreviewChatExport(ref))
      if (ref.sessionId !== sessionId.value || activeChatId.value !== chat.id) return
      exportPreview.value = preview
    } catch (reason) {
      if (ref.sessionId === sessionId.value) exportError.value = explanation(reason)
    } finally {
      if (ref.sessionId === sessionId.value) exporting.value = false
    }
  }

  async function cancelExport() {
    const preview = exportPreview.value
    exportPreview.value = undefined
    if (!preview) return
    const ref = { sessionId: sessionId.value, exportId: preview.exportId }
    try {
      await call(() => bindings.CancelChatExport(ref))
    } catch {
      // A consumed preview is harmless; the export remains cancelled locally.
    }
  }

  async function confirmExport() {
    const preview = exportPreview.value
    if (!preview || exporting.value) return
    exporting.value = true
    exportError.value = ''
    const ref = { sessionId: sessionId.value, exportId: preview.exportId }
    try {
      const result = await call(() => bindings.ConfirmChatExport(ref))
      if (ref.sessionId !== sessionId.value) return
      exportPreview.value = undefined
      if (result?.cancelled) return
      if (result?.saved) exportNotice.value = `Чат экспортирован: ${result.name ?? preview.defaultName} (${result.bytes ?? preview.bytes} байт).`
    } catch (reason) {
      if (ref.sessionId === sessionId.value) exportError.value = explanation(reason)
    } finally {
      if (ref.sessionId === sessionId.value) exporting.value = false
    }
  }

  return {
    sessionId, question, persistedQuestion, scope, overview, mode, engine, docType, commandId, commands, commandsError,
    settings, models, chats, activeChatId, activeChat, chatsCursor, loadingChats, chatsError,
    historyAvailable, historyNoticeRequired, historyError, selectedContextIds, running, preparing, stopping, busy, error,
    settingsError, review, reviewContinuityAck, continuity, refining, writingRequestIds, activeVerification, verifying,
    verifyProgress, verifyError, searchQuery, searchHits, searchCursor, searchError, searchLoading, searchAttempted,
    scrollTarget, exportPreview, exportError, exportNotice, exporting, chatDeleteBlocked,
    bind, restoreDraft, loadSettings, loadCommands, saveSettings, setSecret, probe, ask, receive, snapshot, stop, retrySave,
    newChat, selectChat, renameChat, pinChat, deleteChat, loadMoreChats, refreshChats, loadOlderExchanges, reloadActiveChat,
    validateReview, dismissReview, excludeSource, confirmReview, toggleReviewContinuityAck,
    validateContinuity, dismissContinuity, confirmContinuity, toggleContext, isContextSelected, citationSnapshot,
    setAnswerWriting, refreshOperations, setAnswerFeedback, setSourceFeedback, acknowledgeHistoryNotice,
    startChatVerification, cancelChatVerification, search, clearSearch, openSearchHit, openExport, cancelExport, confirmExport,
  }
})
