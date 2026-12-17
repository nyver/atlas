import { ref } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, type gitversion } from '../../bridge'

export const useGit = defineStore('git', () => {
  const sessionId = ref('')
  const settings = ref<gitversion.Settings>()
  const status = ref<gitversion.Snapshot>()
  const commit = ref<gitversion.CommitReview>()
  const sync = ref<gitversion.SyncReview>()
  let loading = Promise.resolve()

  function bind(id: string) {
    sessionId.value = id
    settings.value = undefined
    status.value = undefined
    commit.value = undefined
    sync.value = undefined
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

  function ready() { return loading }

  return { settings, status, commit, sync, bind, ready }
})
