import MarkdownIt from 'markdown-it'
import { visualEngine, type DiagramEngine } from './formats'

export type FencePreview = { engine: DiagramEngine; source: string; firstLine: number }
type PreviewEnvironment = { diagrams: FencePreview[] }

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
  if (!silent) state.push('text', '', 0).content = state.src.slice(state.pos, end + 3)
  state.pos = end + 3
  return true
})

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

markdown.renderer.rules.atlas_wiki = (tokens, index) => {
  const token = tokens[index]
  const target = markdown.utils.escapeHtml(String(token.attrGet('target') ?? ''))
  const text = markdown.utils.escapeHtml(token.content)
  if (token.attrGet('image')) {
    const width = Number(token.attrGet('width')) || 0
    return '<span class="asset-label" data-image="' + target + '" data-wiki="1" data-width="' + width + '">' + text + '</span>'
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

markdown.renderer.rules.image = (tokens, index) => {
  const token = tokens[index]
  const target = String(token.attrGet('src') ?? '')
  const label = markdown.utils.escapeHtml(token.content || 'Изображение')
  const engine = isInternalLink(target) && visualEngine(target)
  if (engine !== 'image' && engine !== 'svg') {
    return '<span class="asset-label">Изображение: ' + label + '</span>'
  }
  return '<span class="asset-label" data-image="' + markdown.utils.escapeHtml(target) + '">' + label + '</span>'
}

const renderFence = markdown.renderer.rules.fence
markdown.renderer.rules.fence = (tokens, index, options, environment, renderer) => {
  const token = tokens[index]
  const info = token.info.trim().split(/\s+/u)[0].toLowerCase()
  const engine = info === 'puml' ? 'plantuml' : info
  const diagrams = (environment as PreviewEnvironment | undefined)?.diagrams
  if ((engine !== 'mermaid' && engine !== 'plantuml') || !token.map || !diagrams) {
    return renderFence?.(tokens, index, options, environment, renderer) ?? ''
  }
  const position = diagrams.push({ engine, source: token.content, firstLine: token.map[0] + 2 }) - 1
  return '<span class="diagram-placeholder" data-diagram="' + position + '"></span>\n'
}

markdown.renderer.rules.heading_open = (tokens, index, options, _env, renderer) => {
  tokens[index].attrSet('data-heading', slug(tokens[index + 1]?.content ?? ''))
  return renderer.renderToken(tokens, index, options)
}

export function markdownDocument(text: string) {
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
  const diagrams: FencePreview[] = []
  return { html: markdown.render(lines.join('\n'), { diagrams }), diagrams }
}

export function renderMarkdown(text: string) {
  return markdownDocument(text).html
}
