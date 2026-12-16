import { onBeforeUnmount, onMounted, ref, watch, type Ref } from 'vue'
import { bindings, call, onIndex, type index } from '../../bridge'

export function useIndexStatus(sessionId: Ref<string>) {
  const status = ref<index.Status>()
  let version = 0
  let unsubscribe: (() => void) | undefined
  let timer: ReturnType<typeof setInterval> | undefined

  async function snapshot() {
    const ref = sessionId.value
    const ticket = ++version
    if (!ref) return
    try {
      const current = await call(() => bindings.JobStatus({ sessionId: ref, jobId: '' }))
      if (ticket === version && sessionId.value === ref) status.value = current
    } catch {
      // The next snapshot can recover a lost event or a temporarily unavailable bridge.
    }
  }

  watch(sessionId, () => {
    status.value = undefined
    void snapshot()
  })

  onMounted(() => {
    unsubscribe = onIndex((owner, next) => {
      if (owner !== sessionId.value) return
      const current = status.value
      if (!current || current.jobId !== next.jobId || current.seq + 1 !== next.seq) {
        if (current?.jobId === next.jobId && current.seq >= next.seq) return
        void snapshot()
        return
      }
      version++
      status.value = next
    })
    timer = setInterval(() => { void snapshot() }, 3000)
    void snapshot()
  })

  onBeforeUnmount(() => {
    version++
    unsubscribe?.()
    clearInterval(timer)
  })

  return { status, snapshot }
}
