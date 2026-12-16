import { rasterize, SvgFailure } from './svg'

type Platform = {
  postMessage(value: string): void
  addEventListener(event: 'message', listener: (event: MessageEvent<string>) => void): void
}
const host = (window as Window & { chrome?: { webview?: Platform } }).chrome?.webview
if (!host) throw new Error('WebView2 worker channel unavailable')

function safeMermaid(source: string) {
  if (source.includes('%%{')) return false
  const lines = source.split('\n')
  if (lines[0].trim() !== '---') return true
  const end = lines.findIndex((line, index) => index > 0 && line.trim() === '---')
  return end > 0 && lines.slice(1, end).every(line => line.trim() === '' || /^title:\s+[^\][{}|>&*!]+$/u.test(line))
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
