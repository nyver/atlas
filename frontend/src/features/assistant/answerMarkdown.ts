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

export function renderAnswer(text: string, cited: string[]) {
  return markdown.render(text, { cited: new Set(cited) })
}
