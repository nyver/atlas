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
        for (let at = index + 1; at < close; at++) result.push(lines[at])
        index = close + 1
        continue
      }
    }
    // Keep ordinary fenced examples intact, including Markdown-looking lines
    // inside them. Only top-level Markdown wrappers are unwrapped.
    if (open && (open[1][0] === '~' || !open[2]?.includes('`'))) {
      let end = index + 1
      for (; end < lines.length; end++) {
        const close = lines[end].match(fenceLine)
        if (close && !close[2] && close[1][0] === open[1][0] && close[1].length >= open[1].length) {
          end++
          break
        }
      }
      for (let at = index; at < end; at++) result.push(lines[at])
      index = end
      continue
    }
    result.push(lines[index])
    index++
  }
  return result.join('\n')
}

export type AnswerDiagram = { source: string }
export type AnswerCopyBlock = { kind: 'table' | 'diagram'; markdown: string }
type AnswerEnvironment = { cited: Set<string>; diagrams: AnswerDiagram[]; copyBlocks: AnswerCopyBlock[] }

// Capture the original table lines while the block parser still knows the
// logical line offsets inside lists and blockquotes. Preserve its rule chains.
const tableRule = markdown.block.ruler.__rules__.find(rule => rule.name === 'table')
if (!tableRule) throw new Error('Markdown table rule is unavailable')
const parseTable = tableRule.fn
markdown.block.ruler.at('table', (state, start, end, silent) => {
  const index = state.tokens.length
  const matched = parseTable(state, start, end, silent)
  if (matched && !silent) {
    const token = state.tokens[index]
    if (token.type === 'table_open' && token.map) {
      const lines: string[] = []
      for (let line = token.map[0]; line < token.map[1]; line++) {
        lines.push(state.src.slice(state.bMarks[line] + state.tShift[line], state.eMarks[line]))
      }
      token.meta = { ...token.meta, tableMarkdown: lines.join('\n') }
    }
  }
  return matched
}, { alt: tableRule.alt })

function copyButton(env: AnswerEnvironment, block: AnswerCopyBlock) {
  const index = env.copyBlocks.push(block) - 1
  const label = block.kind === 'table' ? 'Копировать таблицу' : 'Копировать диаграмму'
  return `<div class="assistant-block-actions"><button type="button" class="ghost" data-copy-block="${index}">${label}</button></div>\n`
}

markdown.renderer.rules.table_open = (tokens, index, options, environment, renderer) => {
  const env = environment as AnswerEnvironment | undefined
  const source = tokens[index].meta?.tableMarkdown
  const button = env && typeof source === 'string' ? copyButton(env, { kind: 'table', markdown: source }) : ''
  return button + '<div class="assistant-table-scroll">' + renderer.renderToken(tokens, index, options)
}
markdown.renderer.rules.table_close = (tokens, index, options, _env, renderer) =>
  renderer.renderToken(tokens, index, options) + '</div>\n'

function diagramMarkdown(token: { info: string; content: string; markup: string }) {
  const marker = token.markup[0]
  const runs = marker === '~' ? /~{3,}/gu : /`{3,}/gu
  let length = token.markup.length
  for (const match of token.content.matchAll(runs)) length = Math.max(length, match[0].length + 1)
  const fence = marker.repeat(length)
  const body = token.content && !token.content.endsWith('\n') ? token.content + '\n' : token.content
  return fence + token.info.trim() + '\n' + body + fence
}

function codeFence(token: { info: string; content: string }) {
  const language = token.info.trim().split(/\s+/u)[0]
  const label = language ? ' class="language-' + markdown.utils.escapeHtml(language) + '"' : ''
  return '<pre><code' + label + '>' + markdown.utils.escapeHtml(token.content) + '</code></pre>\n'
}

markdown.renderer.rules.fence = (tokens, index, _options, environment) => {
  const env = environment as AnswerEnvironment | undefined
  const token = tokens[index]
  const language = token.info.trim().split(/\s+/u)[0].toLowerCase()
  if (env && (language === 'mermaid' || language === 'plantuml' || language === 'puml')) {
    const button = copyButton(env, { kind: 'diagram', markdown: diagramMarkdown(token) })
    if (language === 'mermaid') {
      const position = env.diagrams.push({ source: token.content }) - 1
      return button + '<span class="diagram-placeholder" data-diagram="' + position + '"></span>\n'
    }
    return button + codeFence(token)
  }
  return codeFence(token)
}

export function renderAnswer(text: string, cited: string[]) {
  const env: AnswerEnvironment = { cited: new Set(cited), diagrams: [], copyBlocks: [] }
  const html = markdown.render(unwrapMarkdownFences(text.replace(/\r\n?/gu, '\n')), env)
  return { html, diagrams: env.diagrams, copyBlocks: env.copyBlocks }
}
