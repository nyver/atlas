import MarkdownIt from 'markdown-it'
import { classHighlighter, highlightTree } from '@lezer/highlight'
import { codeLanguage } from '../editor/codeLanguages'
import { visualEngine, type DiagramEngine } from './formats'
import { parseImageMarker } from '../editor/imageParams'

export type FencePreview = { engine: DiagramEngine; source: string; firstLine: number }
export type QueryPreview = {
  source: string; firstLine: number; startLine: number; endLine: number
  from: number; to: number; blockText: string
}
type CommentRange = { from: number; to: number }
type PreviewEnvironment = {
  diagrams: FencePreview[]; queries: QueryPreview[]; highlightRemaining: number; imageOrdinal: number
  sourceText?: string; originalText?: string; sourceLines?: string[]; comments?: CommentRange[]
}

const markdown = new MarkdownIt({ html: false, linkify: false, typographer: false })

export function isInternalLink(value: string) {
  return value !== '' && !value.startsWith('/') && !/^[a-z][a-z0-9+.-]*:/i.test(value)
}

export function markdownLinkTarget(value: string) {
  return markdown.normalizeLink(markdown.utils.unescapeAll(value))
}

export function readWikiLink(raw: string) {
  if (raw.includes('\n')) return
  const pipe = raw.indexOf('|')
  const target = (pipe >= 0 ? raw.slice(0, pipe) : raw).trim()
  if (!isInternalLink(target) || target.includes('[') || target.includes(']')) return
  return { target, label: pipe >= 0 ? raw.slice(pipe + 1).trim() : '' }
}

markdown.inline.ruler.before('link', 'atlas_comment', (state, silent) => {
  if (!state.src.startsWith('<!--', state.pos)) return false
  const end = state.src.indexOf('-->', state.pos + 4)
  if (end < 0 || end + 3 > state.posMax) return false
  if (!silent) state.push('atlas_comment', '', 0).content = state.src.slice(state.pos, end + 3)
  state.pos = end + 3
  return true
})

markdown.core.ruler.after('inline', 'atlas_image_params', state => {
  for (const block of state.tokens) {
    const children = block.children
    if (!children) continue
    for (let index = 0; index < children.length; index++) {
      const token = children[index]
      const isWikiImage = token.type === 'atlas_wiki' && token.attrGet('image') === '1'
      if (token.type !== 'image' && !isWikiImage) continue
      const next = children[index + 1]
      if (!next || next.type !== 'atlas_comment' || typeof next.content !== 'string') continue
      const marker = parseImageMarker(next.content, 0)
      if (!marker || marker.end !== next.content.length) continue
      next.meta = { ...(next.meta as Record<string, unknown> | null), hidden: true }
      if (marker.width) token.attrSet('width', String(marker.width))
      if (marker.caption) token.attrSet('caption', marker.caption)
    }
  }
})

markdown.renderer.rules.atlas_comment = (tokens, index) => {
  const token = tokens[index]
  if (token.meta && (token.meta as { hidden?: boolean }).hidden) return ''
  return markdown.utils.escapeHtml(token.content)
}

markdown.inline.ruler.before('link', 'atlas_wiki', (state, silent) => {
  const startsImage = state.src.startsWith('![[', state.pos)
  if (state.linkLevel || (!startsImage && !state.src.startsWith('[[', state.pos))) return false
  const start = state.pos + (startsImage ? 3 : 2)
  const end = state.src.indexOf(']]', start)
  if (end < start || end - start > 2048 || end + 2 > state.posMax) return false
  const link = readWikiLink(state.src.slice(start, end))
  if (!link) return false
  const { target, label } = link
  if (!silent) {
    const token = state.push('atlas_wiki', '', 0)
    token.content = label || target
    token.attrSet('target', target)
    const engine = startsImage && visualEngine(target)
    if (engine) {
      token.attrSet(engine === 'image' || engine === 'svg' ? 'image' : 'diagram', '1')
      if (token.attrGet('image') && /^[1-9][0-9]{0,3}$/.test(label)) {
        token.attrSet('width', String(Math.min(Number(label), 1200)))
        token.content = target
      }
    }
  }
  state.pos = end + 2
  return true
})

markdown.renderer.rules.atlas_wiki = (tokens, index, _options, env) => {
  const token = tokens[index]
  const target = markdown.utils.escapeHtml(String(token.attrGet('target') ?? ''))
  const text = markdown.utils.escapeHtml(token.content)
  const environment = env as PreviewEnvironment | undefined
  if (token.attrGet('image')) {
    const width = Number(token.attrGet('width')) || 0
    const caption = String(token.attrGet('caption') ?? '')
    const order = environment ? environment.imageOrdinal++ : -1
    return '<span class="asset-label" data-image="' + target + '" data-wiki="1" data-width="' + width + '"' +
      (caption ? ' data-caption="' + markdown.utils.escapeHtml(caption) + '"' : '') +
      (order >= 0 ? ' data-order="' + order + '"' : '') + '>' + text + '</span>'
  }
  if (token.attrGet('diagram')) return '<span class="asset-label" data-embed="' + target + '" data-wiki="1">' + text + '</span>'
  return '<button type="button" class="document-link" data-wiki="1" data-target="' + target + '">' + text + '</button>'
}

export function slug(value: string) {
  return value.trim().toLocaleLowerCase('ru').replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s+/g, '-')
}

markdown.renderer.rules.link_open = (tokens, index) => {
  const href = String(tokens[index].attrGet('href') ?? '')
  if (!isInternalLink(href)) return '<span class="external-reference">'
  return '<button type="button" class="document-link" data-target="' + markdown.utils.escapeHtml(href) + '">'
}

markdown.renderer.rules.link_close = (tokens, index) => {
  for (let i = index - 1; i >= 0; i--) {
    if (tokens[i].type !== 'link_open') continue
    return isInternalLink(String(tokens[i].attrGet('href') ?? '')) ? '</button>' : '</span>'
  }
  return '</span>'
}

markdown.renderer.rules.image = (tokens, index, _options, env) => {
  const token = tokens[index]
  const target = String(token.attrGet('src') ?? '')
  const label = markdown.utils.escapeHtml(token.content || 'Изображение')
  const engine = isInternalLink(target) && visualEngine(target)
  if (engine !== 'image' && engine !== 'svg') {
    return '<span class="asset-label">Изображение: ' + label + '</span>'
  }
  const width = Number(token.attrGet('width')) || 0
  const caption = String(token.attrGet('caption') ?? '')
  const environment = env as PreviewEnvironment | undefined
  const order = environment ? environment.imageOrdinal++ : -1
  return '<span class="asset-label" data-image="' + markdown.utils.escapeHtml(target) + '"' +
    (width > 0 ? ' data-width="' + width + '"' : '') +
    (caption ? ' data-caption="' + markdown.utils.escapeHtml(caption) + '"' : '') +
    (order >= 0 ? ' data-order="' + order + '"' : '') + '>' + label + '</span>'
}

type MarkdownToken = ReturnType<typeof markdown.parse>[number]

function diagramFromToken(token: MarkdownToken): FencePreview | undefined {
  if (token.type !== 'fence' || !token.map) return
  const info = token.info.trim().split(/\s+/u)[0].toLowerCase()
  const engine = info === 'puml' ? 'plantuml' : info
  if (engine === 'mermaid' || engine === 'plantuml') {
    return { engine, source: token.content, firstLine: token.map[0] + 2 }
  }
}

function highlightedCode(source: string, info: string, environment: PreviewEnvironment | undefined) {
  const { language } = codeLanguage(info)
  const escape = markdown.utils.escapeHtml
  if (!language || source.length > 65_536 || !environment || source.length > environment.highlightRemaining) return escape(source)
  environment.highlightRemaining -= source.length
  try {
    const parts: string[] = []
    let position = 0
    highlightTree(language.parser.parse(source), classHighlighter, (from, to, classes) => {
      parts.push(escape(source.slice(position, from)), '<span class="' + escape(classes) + '">', escape(source.slice(from, to)), '</span>')
      position = to
    })
    parts.push(escape(source.slice(position)))
    return parts.join('')
  } catch {
    return escape(source)
  }
}

function lineStarts(text: string) {
  const starts = [0]
  for (let index = 0; index < text.length; index++) {
    if (text[index] === '\n') starts.push(index + 1)
  }
  return starts
}

function offsetForLine(starts: number[], line: number, length: number) {
  return line >= starts.length ? length : starts[Math.max(0, line)]
}

function commentRanges(text: string): CommentRange[] {
  const ranges: CommentRange[] = []
  let cursor = 0
  while (cursor < text.length) {
    const start = text.indexOf('<!--', cursor)
    if (start < 0) break
    const close = text.indexOf('-->', start + 4)
    const end = close < 0 ? text.length : close + 3
    ranges.push({ from: start, to: end })
    cursor = end
  }
  return ranges
}

function insideComment(ranges: CommentRange[], offset: number) {
  return ranges.some(range => offset >= range.from && offset < range.to)
}

function closedFence(token: MarkdownToken, lines: string[] | undefined): boolean {
  if (!token.map || !lines || token.map[1] <= token.map[0]) return false
  const marker = token.markup || ''
  if (marker.length < 3) return false
  const last = lines[token.map[1] - 1]
  if (last === undefined) return false
  const trimmed = last.trim()
  if (trimmed.length < marker.length) return false
  for (const character of trimmed) {
    if (character !== marker[0]) return false
  }
  return true
}

function queryFromToken(token: MarkdownToken, env: PreviewEnvironment | undefined): QueryPreview | undefined {
  if (token.type !== 'fence' || !token.map || token.level !== 0) return
  const info = token.info.trim().split(/\s+/u)[0].toLowerCase()
  if (info !== 'atlas-query') return
  const sourceText = env?.sourceText ?? ''
  const originalText = env?.originalText ?? sourceText
  const lines = env?.sourceLines ?? sourceText.split('\n')
  if (!closedFence(token, lines)) return
  const sourceStarts = lineStarts(sourceText)
  const startOffset = offsetForLine(sourceStarts, token.map[0], sourceText.length)
  const comments = env?.comments ?? commentRanges(sourceText)
  if (insideComment(comments, startOffset)) return
  const originalStarts = lineStarts(originalText)
  const originalLines = originalText.split('\n')
  const from = offsetForLine(originalStarts, token.map[0], originalText.length)
  const closingLine = token.map[1] - 1
  const closingLineStart = offsetForLine(originalStarts, closingLine, originalText.length)
  const to = Math.min(originalText.length, closingLineStart + (originalLines[closingLine]?.length ?? 0))
  return {
    source: token.content,
    firstLine: token.map[0] + 2,
    startLine: token.map[0],
    endLine: token.map[1],
    from,
    to,
    blockText: originalText.slice(from, to),
  }
}

markdown.renderer.rules.fence = (tokens, index, _options, environment) => {
  const token = tokens[index]
  const env = environment as PreviewEnvironment | undefined
  const query = queryFromToken(token, env)
  if (query && env) {
    const position = env.queries.push(query) - 1
    return '<span class="query-placeholder" data-atlas-query="' + position + '"></span>\n'
  }
  const diagram = diagramFromToken(token)
  if (diagram && env) {
    const position = env.diagrams.push(diagram) - 1
    return '<span class="diagram-placeholder" data-diagram="' + position + '"></span>\n'
  }
  const { label } = codeLanguage(token.info)
  const title = label ? '<div class="code-language">' + markdown.utils.escapeHtml(label) + '</div>' : ''
  return '<div class="code-fence">' + title + '<pre><code>' + highlightedCode(token.content, token.info, env) + '</code></pre></div>\n'
}

markdown.renderer.rules.heading_open = (tokens, index, options, _env, renderer) => {
  tokens[index].attrSet('data-heading', slug(tokens[index + 1]?.content ?? ''))
  return renderer.renderToken(tokens, index, options)
}

function withoutProperties(text: string) {
  const lines = text.split('\n')
  if (lines[0]?.trimEnd() === '---') {
    let bytes = 0
    for (let at = 1; at < lines.length; at++) {
      if (bytes > 64 * 1024) break
      if (lines[at].trimEnd() === '---') {
        lines.fill('', 0, at + 1)
        break
      }
      bytes += new TextEncoder().encode(lines[at]).length + 1
    }
  }
  return lines.join('\n')
}

function previewEnvironment(text: string, source: string): PreviewEnvironment {
  return {
    diagrams: [], queries: [], highlightRemaining: 262_144, imageOrdinal: 0,
    sourceText: source, originalText: text, sourceLines: source.split('\n'), comments: commentRanges(source),
  }
}

export function markdownDiagrams(text: string): FencePreview[] {
  return markdown.parse(withoutProperties(text), {}).flatMap(token => {
    const diagram = diagramFromToken(token)
    return diagram ? [diagram] : []
  })
}

export function markdownQueries(text: string): QueryPreview[] {
  const source = withoutProperties(text)
  const environment = previewEnvironment(text, source)
  for (const token of markdown.parse(source, environment)) {
    if (token.type !== 'fence') continue
    const query = queryFromToken(token, environment)
    if (query) environment.queries.push(query)
  }
  return environment.queries
}

export function markdownDocument(text: string) {
  const source = withoutProperties(text)
  const environment = previewEnvironment(text, source)
  return { html: markdown.render(source, environment), diagrams: environment.diagrams, queries: environment.queries }
}

export function renderMarkdown(text: string) {
  return markdownDocument(text).html
}
