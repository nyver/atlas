import { computed, nextTick, ref, watch, type Ref } from 'vue'

// Keep the workspace inert across confirmation, asynchronous writes and
// session changes. Restore focus if an operation leaves the workspace open.
export function useWorkspaceTransition(switching: Ref<boolean>, setAutoSavePaused: (paused: boolean) => void) {
  const transitioning = ref(false)
  const locked = computed(() => switching.value || transitioning.value)
  let returnFocus: HTMLElement | null = null

  watch(locked, async value => {
    setAutoSavePaused(value)
    if (value) {
      returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
      return
    }
    const target = returnFocus
    returnFocus = null
    await nextTick()
    if (!locked.value && target?.isConnected && document.activeElement === document.body) target.focus()
  }, { flush: 'sync' })

  async function run(operation: () => Promise<void>) {
    if (locked.value) return
    transitioning.value = true
    try {
      await operation()
    } finally {
      transitioning.value = false
    }
  }

  return { locked, run }
}
