import MarkdownIt from 'markdown-it'

const markdown = new MarkdownIt({ html: false, linkify: false })

markdown.renderer.rules.link_open = () => '<span>'
markdown.renderer.rules.link_close = () => '</span>'
markdown.renderer.rules.image = (tokens, index) => markdown.utils.escapeHtml(tokens[index].content)
markdown.renderer.rules.text = (tokens, index, _options, env) => {
  const escaped = markdown.utils.escapeHtml(tokens[index].content)
  const cited: unknown = env?.cited
  return escaped.replace(/\[(S[0-9]+)\]/g, (label, id: string) =>
    cited instanceof Set && cited.has(id) ? `<button type="button" class="link-button" data-source="${id}">${label}</button>`
      : `<span class="unconfirmed-source">${label}</span>`,
  )
}

const fenceLine = /^ {0,3}(`{3,}|~{3,})[ \t]*(\S.*)?$/

function unwrapMarkdownFences(text: string) {
  const lines = text.split('\n')
  const result: string[] = []
  let index = 0
  while (index < lines.length) {
    const open = lines[index].match(fenceLine)
    if (open && /^(markdown|md)$/i.test((open[2] ?? '').trim())) {
      const marker = open[1][0]
      let depth = 0
      let close = -1
      for (let at = index + 1; at < lines.length; at++) {
        const inner = lines[at].match(fenceLine)
        if (!inner || inner[1][0] !== marker) continue
        if ((inner[2] ?? '').trim() !== '') {
          depth++
        } else if (depth > 0) {
          depth--
        } else if (inner[1].length >= open[1].length) {
          close = at
          break
        }
      }
      if (close >= 0) {
        result.push(...lines.slice(index + 1, close))
        index = close + 1
        continue
      }
    }
    result.push(lines[index])
    index++
  }
  return result.join('\n')
}

export type AnswerDiagram = { source: string }
type AnswerEnvironment = { cited?: unknown; diagrams?: AnswerDiagram[] }

function codeFence(token: { info: string; content: string }) {
  const language = token.info.trim().split(/\s+/u)[0]
  const label = language ? ' class="language-' + markdown.utils.escapeHtml(language) + '"' : ''
  return '<pre><code' + label + '>' + markdown.utils.escapeHtml(token.content) + '</code></pre>\n'
}

markdown.renderer.rules.fence = (tokens, index, _options, env) => {
  const token = tokens[index]
  const diagrams = (env as AnswerEnvironment | undefined)?.diagrams
  if (diagrams && token.info.trim().split(/\s+/u)[0].toLowerCase() === 'mermaid') {
    const position = diagrams.push({ source: token.content }) - 1
    return '<span class="diagram-placeholder" data-diagram="' + position + '"></span>\n'
  }
  return codeFence(token)
}

export function renderAnswer(text: string, cited: string[]) {
  const diagrams: AnswerDiagram[] = []
  const html = markdown.render(unwrapMarkdownFences(text), { cited: new Set(cited), diagrams })
  return { html, diagrams }
}
