import MarkdownIt from 'markdown-it'

const markdown = new MarkdownIt({ html: false, linkify: false, typographer: false })

function internal(value: string) {
  return value !== '' && !value.startsWith('/') && !/^[a-z][a-z0-9+.-]*:/i.test(value)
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
  const raw = state.src.slice(start, end)
  if (raw.includes('\n')) return false
  const pipe = raw.indexOf('|')
  const target = (pipe >= 0 ? raw.slice(0, pipe) : raw).trim()
  const label = pipe >= 0 ? raw.slice(pipe + 1).trim() : ''
  if (!internal(target) || target.includes('[') || target.includes(']')) return false
  if (!silent) {
    const token = state.push('atlas_wiki', '', 0)
    token.content = label || target
    token.attrSet('target', target)
    if (startsImage && /\.(?:png|jpe?g|gif|webp)$/i.test(target)) {
      token.attrSet('image', '1')
      if (/^[1-9][0-9]{0,3}$/.test(label)) {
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
  return '<button type="button" class="document-link" data-wiki="1" data-target="' + target + '">' + text + '</button>'
}

export function slug(value: string) {
  return value.trim().toLocaleLowerCase('ru').replace(/[^\p{L}\p{N}\s_-]/gu, '').replace(/\s+/g, '-')
}

markdown.renderer.rules.link_open = (tokens, index) => {
  const href = String(tokens[index].attrGet('href') ?? '')
  if (!internal(href)) return '<span class="external-reference">'
  return '<button type="button" class="document-link" data-target="' + markdown.utils.escapeHtml(href) + '">'
}

markdown.renderer.rules.link_close = (tokens, index) => {
  for (let i = index - 1; i >= 0; i--) {
    if (tokens[i].type !== 'link_open') continue
    return internal(String(tokens[i].attrGet('href') ?? '')) ? '</button>' : '</span>'
  }
  return '</span>'
}

markdown.renderer.rules.image = (tokens, index) => {
  const token = tokens[index]
  const target = String(token.attrGet('src') ?? '')
  const label = markdown.utils.escapeHtml(token.content || 'Изображение')
  if (!internal(target) || !/\.(?:png|jpe?g|gif|webp)$/i.test(target)) {
    return '<span class="asset-label">Изображение: ' + label + '</span>'
  }
  return '<span class="asset-label" data-image="' + markdown.utils.escapeHtml(target) + '">' + label + '</span>'
}

markdown.renderer.rules.heading_open = (tokens, index, options, _env, renderer) => {
  tokens[index].attrSet('data-heading', slug(tokens[index + 1]?.content ?? ''))
  return renderer.renderToken(tokens, index, options)
}

export function renderMarkdown(text: string) {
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
  return markdown.render(lines.join('\n'))
}
