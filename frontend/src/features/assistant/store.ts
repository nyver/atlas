import { computed, ref, watch } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, explanation, type AnswerEvent, type app, type assistant } from '../../bridge'
import { app as modelsDTO, assistant as assistantModels } from '../../../wailsjs/go/models'

export type Scope = 'vault' | 'document' | 'folder' | 'selection'
export type TaskMode = 'question' | 'edit' | 'review' | 'generate' | 'diagram' | 'change-review'
export type QuestionInput = Pick<app.QuestionRequest, 'scope' | 'scopeId' | 'overview' | 'selection'> &
  Partial<Pick<app.QuestionRequest, 'mode' | 'engine' | 'docType' | 'fromCommit' | 'toCommit' | 'commandId'>>

export interface Exchange {
  question: string
  plan: assistant.Plan
  answer: assistant.Answer
}

export interface Chat {
  id: string
  title: string
  exchanges: Exchange[]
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
  const running = ref<{ chatId: string; requestId: string }>()
  const preparing = ref(false)
  const stopping = ref(false)
  const error = ref('')
  const settingsError = ref('')
  const review = ref<assistant.Plan>()
  const refining = ref(false)
  let reviewChatId = ''
  const activeChat = computed(() => chats.value.find(chat => chat.id === activeChatId.value))
  const busy = computed(() => preparing.value || !!running.value || !!review.value)
  const persistedQuestion = computed(() => submittedQuestion.value && question.value === submittedQuestion.value ? '' : question.value)
  const taskModes: readonly TaskMode[] = ['question', 'edit', 'review', 'generate', 'diagram', 'change-review']
  watch(question, value => {
    if (submittedQuestion.value && value !== submittedQuestion.value) submittedQuestion.value = ''
  })
  let epoch = 0
  let reviewEpoch = 0
  let reviewCurrent: (() => boolean) | undefined
  let reviewTimer: ReturnType<typeof setTimeout> | undefined
  let ticker: ReturnType<typeof setInterval> | undefined
  const snapshotting = new Set<string>()

  function bind(id: string, draft?: { question?: string; mode?: string }) {
    epoch++
    clearReview()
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
    chats.value = [createChat()]
    activeChatId.value = chats.value[0].id
    running.value = undefined
    error.value = settingsError.value = ''
    preparing.value = stopping.value = false
    if (id) restoreDraft(draft)
    if (id) {
      void loadSettings()
      void loadCommands()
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

  function createChat(): Chat {
    return { id: crypto.randomUUID(), title: 'Новый чат', exchanges: [] }
  }

  function newChat() {
    const chat = createChat()
    chats.value = [...chats.value, chat]
    activeChatId.value = chat.id
  }

  function selectChat(id: string) {
    if (chats.value.some(chat => chat.id === id)) activeChatId.value = id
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

  async function ask(input: QuestionInput, current: () => boolean) {
    if (busy.value || !sessionId.value) return
    const ref = { sessionId: sessionId.value }
    const id = ++epoch
    const chatId = activeChatId.value
    const text = question.value.trim()
    preparing.value = true
    error.value = ''
    try {
      const plan = await call(() => bindings.PrepareQuestion(new modelsDTO.QuestionRequest({ ...ref, ...input, question: text })))
      const request = planRequest(plan, ref.sessionId)
      if (epoch !== id || !current() || question.value.trim() !== text) {
        if (ref.sessionId === sessionId.value) {
          await call(() => bindings.CancelQuestion(request))
          if (epoch === id) error.value = 'Вопрос или источник изменился. Отправьте вопрос заново.'
        }
        return
      }
      if (plan.preview) {
        reviewCurrent = current
        reviewChatId = chatId
        review.value = plan
        reviewTimer = setTimeout(() => {
          void dismissReview('Срок просмотра истёк. Подготовьте запрос заново.')
        }, Math.max(0, plan.expiresAt - Date.now()))
        return
      }
      const started = await call(() => bindings.Send(request))
      if (epoch !== id) return
      if (question.value.trim() === text) submittedQuestion.value = question.value
      await startedAnswer(plan, text, started.requestId, chatId)
    } catch (reason) {
      if (epoch === id) error.value = explanation(reason)
    } finally {
      if (epoch === id) preparing.value = false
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
    review.value = undefined
    refining.value = false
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

  function validateReview() {
    if (review.value && !reviewCurrent?.()) {
      void dismissReview('Вопрос или источник изменился. Подготовьте запрос заново.')
      return false
    }
    return !!review.value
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
    } catch (reason) {
      if (id === reviewEpoch) await dismissReview(explanation(reason))
    } finally {
      if (id === reviewEpoch) refining.value = false
    }
  }

  async function confirmReview() {
    if (!validateReview() || refining.value || preparing.value || !review.value?.sources.length) return
    const plan = review.value
    const request = planRequest(plan)
    const id = reviewEpoch
    const sessionEpoch = epoch
    const text = question.value.trim()
    const chatId = reviewChatId
    clearTimeout(reviewTimer)
    reviewTimer = undefined
    preparing.value = true
    try {
      const started = await call(() => bindings.ConfirmQuestion(request))
      if (id !== reviewEpoch || sessionEpoch !== epoch) return
      if (question.value.trim() === text) submittedQuestion.value = question.value
      clearReview()
      await startedAnswer(plan, text, started.requestId, chatId)
    } catch (reason) {
      if (id === reviewEpoch) await dismissReview(explanation(reason))
    } finally {
      if (sessionEpoch === epoch) preparing.value = false
    }
  }

  async function startedAnswer(plan: assistant.Plan, text: string, requestId: string, chatId: string) {
    const chat = chats.value.find(item => item.id === chatId)
    if (!chat) return
    const answer = new assistantModels.Answer({ requestId, seq: 0, text: '', status: 'running', mode: plan.mode ?? 'question',
      code: '', finishReason: '', retryAfter: '', citedIds: [], unknownIds: [] })
    if (!chat.exchanges.length) chat.title = text.slice(0, 60) || 'Новый чат'
    chat.exchanges = [...chat.exchanges.slice(-11), { plan, question: text, answer }]
    running.value = { chatId, requestId }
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

  return {
    sessionId, question, persistedQuestion, scope, overview, mode, engine, docType, commandId, commands, commandsError,
    settings, models, chats, activeChatId, activeChat, running, preparing, stopping, busy, error, settingsError,
    review, refining, bind, restoreDraft, loadSettings, loadCommands, saveSettings, setSecret, probe, ask, receive, snapshot, stop, newChat, selectChat,
    validateReview, dismissReview, excludeSource, confirmReview, citationSnapshot,
  }
})
