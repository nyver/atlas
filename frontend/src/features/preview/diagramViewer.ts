import { ref } from 'vue'
import { defineStore } from 'pinia'
import { explanation } from '../../bridge'
import type { PreviewPicture } from './diagramCache'

export type DiagramRerender = (scale: number, signal: AbortSignal) => Promise<PreviewPicture>
export interface DiagramViewerPayload { label: string; picture: PreviewPicture; rerender?: DiagramRerender }

export const ZOOM_MIN = 0.1
export const ZOOM_MAX = 8
export const ZOOM_STEP = 1.25

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function viewerPayload(value: unknown): DiagramViewerPayload | undefined {
  if (!record(value) || typeof value.label !== 'string') return
  const picture = value.picture
  if (!record(picture)) return
  const { url, width, height } = picture
  if (typeof url !== 'string' || !/^data:image\/(?:png|jpeg|gif|webp);base64,/.test(url) ||
    typeof width !== 'number' || typeof height !== 'number' || !Number.isSafeInteger(width) ||
    !Number.isSafeInteger(height) || width < 1 || height < 1) return
  if (value.rerender !== undefined && typeof value.rerender !== 'function') return
  return { label: value.label, picture: { url, width, height }, rerender: value.rerender as DiagramRerender | undefined }
}

function clampZoom(value: number) {
  return Math.min(ZOOM_MAX, Math.max(ZOOM_MIN, value))
}

export const useDiagramViewerStore = defineStore('diagramViewer', () => {
  const view = ref<DiagramViewerPayload>()
  const zoom = ref(1)
  const tx = ref(0)
  const ty = ref(0)
  const rendering = ref(false)
  const renderIssue = ref('')
  // baseScale keeps `zoom * baseScale` equal to the engine scale the current
  // picture needs, so replacing it with a sharper render preserves screen size.
  let baseScale = 1
  let imageScale = 1
  let lastScale = 0
  let version = 0
  let timer: ReturnType<typeof setTimeout> | undefined
  let controller: AbortController | undefined

  function open(payload: unknown) {
    const checked = viewerPayload(payload)
    if (!checked) return
    close()
    view.value = checked
  }

  function close() {
    version++
    clearTimeout(timer)
    timer = undefined
    controller?.abort()
    controller = undefined
    view.value = undefined
    zoom.value = 1
    tx.value = 0
    ty.value = 0
    baseScale = 1
    imageScale = 1
    lastScale = 0
    rendering.value = false
    renderIssue.value = ''
  }

  function center(width: number, height: number) {
    const picture = view.value?.picture
    if (!picture) return
    tx.value = (width - picture.width * zoom.value) / 2
    ty.value = (height - picture.height * zoom.value) / 2
  }

  function fit(width: number, height: number) {
    const picture = view.value?.picture
    if (!picture || width < 1 || height < 1) return
    zoom.value = clampZoom(Math.min(width / picture.width, height / picture.height))
    center(width, height)
    scheduleRerender()
  }

  function actualSize(width: number, height: number) {
    if (!view.value) return
    zoom.value = 1
    center(width, height)
    scheduleRerender()
  }

  function zoomAt(factor: number, cx: number, cy: number) {
    if (!view.value) return
    const next = clampZoom(zoom.value * factor)
    const ratio = next / zoom.value
    tx.value = cx - (cx - tx.value) * ratio
    ty.value = cy - (cy - ty.value) * ratio
    zoom.value = next
    scheduleRerender()
  }

  function pan(dx: number, dy: number) {
    tx.value += dx
    ty.value += dy
  }

  function scheduleRerender() {
    const rerender = view.value?.rerender
    if (!rerender) return
    const scale = Math.min(3, Math.max(0.5, zoom.value * baseScale))
    clearTimeout(timer)
    timer = undefined
    if (scale <= imageScale + 1e-6) return
    lastScale = scale
    timer = setTimeout(() => { timer = undefined; void run(rerender, scale) }, 300)
  }

  async function run(rerender: DiagramRerender, scale: number) {
    const stamp = ++version
    controller?.abort()
    const current = new AbortController()
    controller = current
    rendering.value = true
    renderIssue.value = ''
    try {
      const next = await rerender(scale, current.signal)
      if (stamp !== version || !view.value) return
      const ratio = view.value.picture.width / next.width
      zoom.value = clampZoom(zoom.value * ratio)
      baseScale = scale / zoom.value
      imageScale = scale
      view.value = { ...view.value, picture: next }
    } catch (reason) {
      if (stamp === version && view.value && !current.signal.aborted) renderIssue.value = explanation(reason)
    } finally {
      if (stamp === version) {
        rendering.value = false
        if (controller === current) controller = undefined
      }
    }
  }

  function retry() {
    const rerender = view.value?.rerender
    if (rerender && lastScale > 0) void run(rerender, lastScale)
  }

  return { view, zoom, tx, ty, rendering, renderIssue, open, close, fit, actualSize, zoomAt, pan, retry }
})