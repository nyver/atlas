import MarkdownIt from 'markdown-it'

const markdown = new MarkdownIt({ html: false, linkify: false, typographer: false })

function internal(value: string) {
  return value !== '' && !value.startsWith('/') && !/^[a-z][a-z0-9+.-]*:/i.test(value)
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
  return markdown.render(text)
}
