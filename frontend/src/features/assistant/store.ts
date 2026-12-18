import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, explanation, type AnswerEvent, type app, type assistant } from '../../bridge'
import { app as modelsDTO } from '../../../wailsjs/go/models'
import type { TocDoc } from './tocInsert'

export type Scope = 'vault' | 'document' | 'folder' | 'selection'
export type QuestionInput = Pick<app.QuestionRequest, 'scope' | 'scopeId' | 'overview' | 'selection'>

interface Exchange {
  question: string
  plan: assistant.Plan
  answer: assistant.Answer
}

export const useAssistant = defineStore('assistant', () => {
  const sessionId = ref('')
  const question = ref('')
  const scope = ref<Scope>('vault')
  const overview = ref(false)
  const settings = ref<assistant.SettingsView>()
  const models = ref<string[]>([])
  const history = ref<Exchange[]>([])
  const viewing = ref('')
  const running = ref('')
  const preparing = ref(false)
  const stopping = ref(false)
  const error = ref('')
  const settingsError = ref('')
  const review = ref<assistant.Plan>()
  const refining = ref(false)
  const tocDocs = ref<Record<string, TocDoc>>({})
  let reviewToc: TocDoc | undefined
  const exchange = computed(() => history.value.find(item => item.answer.requestId === viewing.value))
  const busy = computed(() => preparing.value || running.value !== '' || !!review.value)
  let epoch = 0
  let reviewEpoch = 0
  let reviewCurrent: (() => boolean) | undefined
  let reviewTimer: ReturnType<typeof setTimeout> | undefined
  let ticker: ReturnType<typeof setInterval> | undefined
  const snapshotting = new Set<string>()

  function bind(id: string) {
    epoch++
    clearReview()
    sessionId.value = id
    clearInterval(ticker)
    ticker = undefined
    snapshotting.clear()
    question.value = ''
    scope.value = 'vault'
    overview.value = false
    settings.value = undefined
    models.value = []
    history.value = []
    tocDocs.value = {}
    viewing.value = running.value = ''
    error.value = settingsError.value = ''
    preparing.value = stopping.value = false
    if (id) void loadSettings()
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

  async function ask(input: QuestionInput, current: () => boolean, toc?: TocDoc) {
    if (busy.value || !sessionId.value) return
    const ref = { sessionId: sessionId.value }
    const id = ++epoch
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
        reviewToc = toc
        review.value = plan
        reviewTimer = setTimeout(() => {
          void dismissReview('Срок просмотра истёк. Подготовьте запрос заново.')
        }, Math.max(0, plan.expiresAt - Date.now()))
        return
      }
      const started = await call(() => bindings.Send(request))
      if (epoch !== id) return
      await startedAnswer(plan, text, started.requestId, toc)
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
    reviewToc = undefined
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
    const toc = reviewToc
    clearTimeout(reviewTimer)
    reviewTimer = undefined
    preparing.value = true
    try {
      const started = await call(() => bindings.ConfirmQuestion(request))
      if (id !== reviewEpoch || sessionEpoch !== epoch) return
      clearReview()
      await startedAnswer(plan, text, started.requestId, toc)
    } catch (reason) {
      if (id === reviewEpoch) await dismissReview(explanation(reason))
    } finally {
      if (sessionEpoch === epoch) preparing.value = false
    }
  }

  async function startedAnswer(plan: assistant.Plan, text: string, requestId: string, toc?: TocDoc) {
    if (toc) tocDocs.value[requestId] = toc
    const answer: assistant.Answer = { requestId, seq: 0, text: '', status: 'running', code: '',
      finishReason: '', retryAfter: '', citedIds: [], unknownIds: [] }
    history.value = [...history.value.slice(-11), { plan, question: text, answer }]
    viewing.value = running.value = requestId
    ticker = setInterval(() => { void snapshot(requestId) }, 1000)
    await snapshot(requestId)
  }

  async function snapshot(id: string) {
    if (snapshotting.has(id)) return
    const ref = { sessionId: sessionId.value, requestId: id }
    snapshotting.add(id)
    try {
      const answer = await call(() => bindings.AnswerSnapshot(ref))
      if (ref.sessionId !== sessionId.value || answer.requestId !== id) return
      const exchange = history.value.find(item => item.answer.requestId === id)
      if (exchange && answer.seq >= exchange.answer.seq) exchange.answer = answer
      if (running.value === id && answer.status !== 'running') {
        clearInterval(ticker)
        ticker = undefined
        running.value = ''
        stopping.value = false
      }
    } catch (reason) {
      if (ref.sessionId === sessionId.value) error.value = explanation(reason)
    } finally {
      snapshotting.delete(id)
    }
  }

  function receive(event: AnswerEvent) {
    if (event.sessionId !== sessionId.value || event.requestId !== running.value) return
    const match = history.value.find(item => item.answer.requestId === event.requestId)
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
    if (!running.value || stopping.value) return
    const ref = { sessionId: sessionId.value, requestId: running.value }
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
    sessionId, question, scope, overview, settings, models, history, tocDocs, viewing, running, preparing, stopping, busy, error, settingsError, exchange,
    review, refining, bind, loadSettings, saveSettings, setSecret, probe, ask, receive, snapshot, stop,
    validateReview, dismissReview, excludeSource, confirmReview,
  }
})
