import { rasterize, SvgFailure } from './svg'

type Platform = {
  postMessage(value: string): void
  addEventListener(event: 'message', listener: (event: MessageEvent<string>) => void): void
}
const host = (window as Window & { chrome?: { webview?: Platform } }).chrome?.webview
if (!host) throw new Error('WebView2 worker channel unavailable')

// The offscreen worker window is never composited, so Chromium may suspend
// requestAnimationFrame and stall PDF.js' chunked page renderer. A zero-delay
// timer preserves the render loop without requiring a visible window.
window.requestAnimationFrame = callback => window.setTimeout(() => callback(performance.now()), 0)
window.cancelAnimationFrame = handle => window.clearTimeout(handle)

function safeMermaid(source: string) {
  if (source.includes('%%{')) return false
  const lines = source.split('\n')
  if (lines[0].trim() !== '---') return true
  const end = lines.findIndex((line, index) => index > 0 && line.trim() === '---')
  return end > 0 && lines.slice(1, end).every(line => line.trim() === '' || /^title:\s+[^\][{}|>&*!]+$/u.test(line))
}

// The isolated render page is already a separate WebView2 process and runs one
// request per process. Loading pdf.js' worker module in this page lets PDF.js
// use its loopback port, avoiding a nested Worker resource from the locked-down
// worker origin while keeping decoding out of the main Atlas window.
async function loadPDFWorkerMessageHandler() {
  // @ts-expect-error pdf.js worker entry has no bundled declaration file
  await import('pdfjs-dist/build/pdf.worker.min.mjs')
  return (globalThis as { pdfjsWorker?: { WorkerMessageHandler?: unknown } }).pdfjsWorker?.WorkerMessageHandler
}

async function renderPdf(request: { id: string; source: string }, reply: (value: object) => void) {
  let payload: { data: string; page: number }
  try {
    payload = JSON.parse(request.source) as { data: string; page: number }
  } catch {
    reply({ code: 'format' })
    return
  }
  if (typeof payload?.data !== 'string' || !Number.isSafeInteger(payload.page) || payload.page < 1) {
    reply({ code: 'page' })
    return
  }
  let bytes: Uint8Array
  try {
    const binary = atob(payload.data)
    bytes = new Uint8Array(binary.length)
    for (let index = 0; index < binary.length; index++) bytes[index] = binary.charCodeAt(index)
  } catch {
    reply({ code: 'format' })
    return
  }
  let loadingTask: {
    promise: Promise<{ numPages: number; getPage(number: number): Promise<unknown> }>
    destroy?: () => Promise<void>
  } | undefined
  try {
    const pdfjs = await import('pdfjs-dist')
    if (!(await loadPDFWorkerMessageHandler())) throw new Error('PDF worker unavailable')
    const parameters = {
      data: bytes, isEvalSupported: false, useWorkerFetch: false, disableAutoFetch: true, disableStream: true,
      withCredentials: false, enableXfa: false, stopAtErrors: true, verbosity: 0,
    } as unknown as Parameters<typeof pdfjs.getDocument>[0]
    loadingTask = pdfjs.getDocument(parameters) as unknown as typeof loadingTask
    const pdfDocument = await loadingTask!.promise
    if (payload.page > pdfDocument.numPages) {
      reply({ code: 'page', pages: pdfDocument.numPages })
      return
    }
    const page = await pdfDocument.getPage(payload.page) as {
      getViewport(options: { scale: number }): { width: number; height: number }
      render(options: Record<string, unknown>): { promise: Promise<void> }
    }
    const scale = 1.5
    const base = page.getViewport({ scale: 1 })
    const width = Math.ceil(base.width * scale)
    const height = Math.ceil(base.height * scale)
    if (width < 1 || height < 1 || width > 8192 || height > 8192 || width * height > 16_000_000) {
      reply({ code: 'limit', pages: pdfDocument.numPages })
      return
    }
    const viewport = page.getViewport({ scale })
    const canvas = document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const context = canvas.getContext('2d')
    if (!context) {
      reply({ code: 'engine' })
      return
    }
    context.fillStyle = '#ffffff'
    context.fillRect(0, 0, width, height)
    await page.render({
      canvasContext: context, viewport, background: '#ffffff', annotationMode: 0, intent: 'display',
    }).promise
    const png = canvas.toDataURL('image/png').split(',')[1] ?? ''
    if (!png || png.length > Math.ceil((16 << 20) / 3) * 4) {
      reply({ code: 'limit', pages: pdfDocument.numPages })
      return
    }
    reply({ png, pages: pdfDocument.numPages })
  } catch (reason) {
    const error = reason as { name?: string; message?: string }
    const name = error?.name ?? ''
    if (name === 'PasswordException') reply({ code: 'password' })
    else if (name === 'InvalidPDFException' || name === 'FormatError' || name === 'MissingPDFException') reply({ code: 'format' })
    else if (/password/iu.test(error?.message ?? '')) reply({ code: 'password' })
    else reply({ code: 'format' })
  } finally {
    if (loadingTask?.destroy) await loadingTask.destroy().catch(() => {})
  }
}

async function run(raw: string) {
  const request = JSON.parse(raw) as { id: string; engine: string; source: string; theme: 'default' | 'dark'; scale: number }
  const reply = (value: object) => host?.postMessage(JSON.stringify({ id: request.id, ...value }))
  if (request.engine === 'probe') {
    const blocked = await fetch(request.source).then(() => false, () => true)
    reply({ code: blocked && !('go' in window) && !('runtime' in window) ? 'isolated' : 'engine' })
    return
  }
  if (request.engine === 'wait') return
  if (request.engine === 'pdf') {
    await renderPdf(request, reply)
    return
  }
  let svg: string
  if (request.engine === 'mermaid') {
    if (!safeMermaid(request.source)) {
      reply({ code: 'syntax', line: 1 })
      return
    }
    try {
      const { default: mermaid } = await import('mermaid')
      mermaid.initialize({ securityLevel: 'strict', startOnLoad: false, htmlLabels: false,
        maxTextSize: 128 << 10, maxEdges: 500, theme: request.theme, suppressErrorRendering: true,
        secure: ['secure', 'securityLevel', 'startOnLoad', 'htmlLabels', 'maxTextSize', 'maxEdges', 'dompurifyConfig'] })
      svg = (await mermaid.render('atlas-diagram', request.source)).svg
    } catch (reason) {
      const error = reason as { hash?: { loc?: { first_line?: number }; line?: number }; message?: string }
      const match = error?.message?.match(/\bline (\d+)/iu)
      reply({ code: 'syntax', line: match ? Number(match[1]) : (error?.hash?.loc?.first_line ?? error?.hash?.line ?? 0) })
      return
    }
  } else {
    svg = request.source
  }
  try {
    reply({ png: await rasterize(svg, request.scale) })
  } catch (err) {
    reply({ code: err instanceof SvgFailure ? err.code : 'svg' })
  }
}

host.addEventListener('message', event => {
  if (typeof event.data === 'string' && event.data.startsWith('{')) void run(event.data)
})
host.postMessage('ready')
