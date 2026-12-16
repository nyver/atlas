import { describe, expect, it } from 'vitest'
import { renderMarkdown } from '../src/features/preview/markdown'

describe('Markdown preview', () => {
  it('escapes raw HTML and prevents remote resource loading', () => {
    const output = renderMarkdown([
      '<script>window.go.app.App.Quit()</script>',
      '',
      '![Запрос](https://example.test/secret.png)',
      '[Ссылка](https://example.test/path)',
      '![Локальный](Вложения/Контур.png)',
      '[Внутренняя](Заметки/ADR-007.md)',
    ].join('\n'))
    expect(output).toContain('&lt;script&gt;')
    expect(output).not.toContain('https://')
    expect(output).not.toContain('<img')
    expect(output).not.toContain('href=')
    expect(output).toContain('data-image=')
    expect(output).toContain('data-target=')
  })

  it('renders headings, tables, code and local links', () => {
    const output = renderMarkdown('# Окно расчёта\n\n| Ключ | Значение |\n| --- | --- |\n| `k` | 1 |\n\n[К началу](#Окно-расчёта)')
    expect(output).toContain('data-heading="окно-расчёта"')
    expect(output).toContain('<table>')
    expect(output).toContain('<code>k</code>')
    expect(output).toContain('data-target="#')
  })

  it('renders wiki links without activating links in code and comments', () => {
    const output = renderMarkdown([
      '---', 'tags: [secret-metadata]', '---', '# Заметка', '',
      '[[Цель#Раздел|Перейти]] ![[Фото.png|64]]', '',
      '`[[Код]]` <!-- [[Комментарий]] --> \\[[Экранирована]]',
    ].join('\n'))
    expect(output).toContain('data-target="Цель#Раздел"')
    expect(output).toContain('data-image="Фото.png"')
    expect(output).toContain('data-width="64"')
    expect(output.match(/data-wiki=/g)).toHaveLength(2)
    expect(output).not.toContain('secret-metadata')
  })
})
