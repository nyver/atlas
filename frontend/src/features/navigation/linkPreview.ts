import { ref } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, explanation, type app } from '../../bridge'
import { useWorkspace } from '../workspace/store'

export interface LinkPreviewView {
  sessionId: string
  fromId: string
  target: string
  wiki: boolean
  path: string
  x: number
  y: number
  loading: boolean
  result?: app.LinkPreview
  error?: string
}

export const useLinkPreview = defineStore('linkPreview', () => {
  const visible = ref(false)
  const current = ref<LinkPreviewView>()
  let sequence = 0

  function signature(sessionId: string, workspace = useWorkspace()) {
    const buffers = workspace.buffers()
      .map(buffer => [buffer.fileId, buffer.baseRevision ?? '', buffer.editSeq ?? 0])
      .sort((left, right) => String(left[0]).localeCompare(String(right[0])))
    return JSON.stringify([sessionId, workspace.active?.sessionId ?? '', buffers])
  }

  async function requestAt(options: {
    sessionId: string
    fromId: string
    target: string
    wiki: boolean
    x?: number
    y?: number
  }) {
    if (!options.sessionId || !options.fromId || !options.target) return
    const workspace = useWorkspace()
    const id = ++sequence
    const expected = signature(options.sessionId, workspace)
    const targetPath = options.target.split('#')[0]
    const view: LinkPreviewView = {
      sessionId: options.sessionId, fromId: options.fromId, target: options.target, wiki: options.wiki,
      path: targetPath, x: options.x ?? 60, y: options.y ?? 60, loading: true,
    }
    current.value = view
    visible.value = true
    try {
      const result = await call(() => bindings.PreviewLink({
        sessionId: options.sessionId, fromId: options.fromId, target: options.target, wiki: options.wiki,
        buffers: workspace.buffers(),
      } as unknown as app.LinkPreviewRequest))
      if (id !== sequence || !visible.value) return
      if (signature(options.sessionId, workspace) !== expected || workspace.active?.sessionId !== options.sessionId) {
        hide()
        return
      }
      current.value = { ...view, loading: false, result: result ?? { state: 'missing' } as app.LinkPreview }
    } catch (reason) {
      if (id !== sequence || !visible.value) return
      if (signature(options.sessionId, workspace) !== expected || workspace.active?.sessionId !== options.sessionId) {
        hide()
        return
      }
      current.value = { ...view, loading: false, error: explanation(reason) }
    }
  }

  function hide() {
    sequence++
    visible.value = false
    current.value = undefined
  }

  return { visible, current, requestAt, hide }
})
