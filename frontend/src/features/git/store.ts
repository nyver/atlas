import { computed, ref } from 'vue'
import { defineStore } from 'pinia'
import { autoCommitOutcome, bindings, call, type AutoCommitEvent, type AutoCommitOutcome, type gitversion } from '../../bridge'

export const useGit = defineStore('git', () => {
  const sessionId = ref('')
  const settings = ref<gitversion.Settings>()
  const status = ref<gitversion.Snapshot>()
  const commit = ref<gitversion.CommitReview>()
  const sync = ref<gitversion.SyncReview>()
  const autoCommit = ref<{ file: string; outcome: AutoCommitOutcome }>()
  const autoCommitJob = ref('')
  const autoCommitLabel = computed(() => {
    const item = autoCommit.value
    if (!item) return ''
    const { file, outcome } = item
    if (outcome.status === 'pending') return `Автокоммит ${file} выполняется…`
    if (outcome.status === 'committed') return `Автокоммит ${file} · ${outcome.oid?.slice(0, 8) ?? ''}`
    const result = outcome.status === 'skipped' ? 'Автокоммит пропущен' : 'Проверьте автокоммит'
    return `${result} · ${file}. ${outcome.failure?.message ?? ''}${outcome.staged ? ' Файл остался в разделе «Подготовлено».' : ''}`
  })
  let loading = Promise.resolve()
  let refreshing = Promise.resolve()
  let autoCommitDone: Promise<boolean> | undefined
  let autoCommitPoll: AbortController | undefined

  function bind(id: string) {
    sessionId.value = id
    settings.value = undefined
    status.value = undefined
    commit.value = undefined
    sync.value = undefined
    autoCommitPoll?.abort()
    autoCommitPoll = undefined
    autoCommitDone = undefined
    autoCommit.value = undefined
    autoCommitJob.value = ''
    refreshing = Promise.resolve()
    loading = id ? discover(id) : Promise.resolve()
  }

  async function discover(id: string) {
    try {
      const state = await call(() => bindings.GitSettings({ sessionId: id }))
      if (sessionId.value !== id) return
      settings.value = state
      if (!state.trusted || !state.available) return
      const snapshot = await call(() => bindings.GitStatus({ sessionId: id, jobId: crypto.randomUUID() }))
      if (sessionId.value === id) status.value = snapshot
    } catch {
      // The panel retries discovery and displays the bridge error.
    }
  }

  function ready() { return Promise.all([loading, refreshing]) }

  function observeAutoCommit(id: string, operationId: string, file: string, value: unknown, auto = false) {
    const outcome = autoCommitOutcome(value)
    if (!outcome || sessionId.value !== id) return
    autoCommit.value = { file, outcome }
    if (outcome.status !== 'pending') {
      if (outcome.status === 'committed' || (outcome.staged && outcome.status !== 'uncertain')) refreshing = refreshAfterAutoCommit(id)
      return
    }
    // Batched auto-saves settle through AutoCommitEvent when the window expires;
    // polling a 60-second batch with the immediate-commit timeout would report
    // a false uncertain result.
    if (auto) return
    autoCommitPoll?.abort()
    const poll = new AbortController()
    autoCommitPoll = poll
    autoCommitJob.value = operationId
    autoCommitDone = trackAutoCommit(id, operationId, file, poll.signal).finally(() => {
      if (autoCommitPoll !== poll) return
      autoCommitJob.value = ''
      autoCommitPoll = undefined
      autoCommitDone = undefined
    })
  }

  function waitAutoCommit(id: string, operationId: string, file: string): Promise<boolean> {
    autoCommitPoll?.abort()
    const poll = new AbortController()
    autoCommitPoll = poll
    autoCommitJob.value = operationId
    autoCommitDone = trackAutoCommit(id, operationId, file, poll.signal).finally(() => {
      if (autoCommitPoll !== poll) return
      autoCommitJob.value = ''
      autoCommitPoll = undefined
      autoCommitDone = undefined
    })
    return autoCommitDone
  }

  function receiveAutoCommit(event: AutoCommitEvent) {
    if (sessionId.value !== event.sessionId) return
    autoCommit.value = { file: event.path, outcome: event.outcome }
    if (event.outcome.status !== 'pending') {
      if (event.outcome.status === 'committed' || (event.outcome.staged && event.outcome.status !== 'uncertain')) {
        refreshing = refreshAfterAutoCommit(event.sessionId)
      }
    }
  }

  async function trackAutoCommit(id: string, operationId: string, file: string, signal: AbortSignal): Promise<boolean> {
    for (let elapsed = 0; elapsed < 37_000 && !signal.aborted; elapsed += 250) {
      await new Promise<void>(resolve => setTimeout(resolve, 250))
      if (signal.aborted) return false
      try {
        const response = await call(() => bindings.GetOperation({ sessionId: id, operationId }))
        if (signal.aborted || sessionId.value !== id) return false
        const outcome = autoCommitOutcome(response.receipt?.autoCommit)
        if (!outcome || outcome.status === 'pending') continue
        autoCommit.value = { file, outcome }
        if (outcome.status !== 'uncertain') refreshing = refreshAfterAutoCommit(id)
        return true
      } catch {
        // A subsequent read can recover a lost bridge response.
      }
    }
    if (!signal.aborted && sessionId.value === id) {
      autoCommit.value = { file, outcome: {
        status: 'uncertain', failure: { code: 'GIT_UNCERTAIN', message: 'Сверьте результат автокоммита в Git-панели.', retryable: true },
      } }
    }
    return false
  }

  async function refreshAfterAutoCommit(id: string) {
    const previous = status.value
    try {
      const current = await call(() => bindings.GitStatus({ sessionId: id, jobId: crypto.randomUUID() }))
      if (sessionId.value === id && status.value === previous) status.value = current
    } catch {
      // Opening the Git panel refreshes the snapshot.
    }
  }

  async function finishAutoCommit(cancel: boolean) {
    const done = autoCommitDone
    if (!done) return true
    if (cancel) await call(() => bindings.CancelGit({ sessionId: sessionId.value, jobId: autoCommitJob.value }))
    return done
  }

  return { settings, status, commit, sync, autoCommit, autoCommitJob, autoCommitLabel, bind, ready, observeAutoCommit, waitAutoCommit, receiveAutoCommit, finishAutoCommit }
})
