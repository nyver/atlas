import { describe, expect, it } from 'vitest'
import { markdownDocument, renderMarkdown } from '../src/features/preview/markdown'
import { DiagramPreviewCache } from '../src/features/preview/diagramCache'

describe('diagram preview cache', () => {
  it('evicts least recently used pictures within its memory budget', () => {
    const cache = new DiagramPreviewCache(24)
    const picture = { url: 'image', width: 10, height: 10 }
    cache.set('a', picture)
    cache.set('b', picture)
    expect(cache.get('a')).toBe(picture)
    cache.set('c', picture)
    expect(cache.get('b')).toBeUndefined()
    expect(cache.get('a')).toBe(picture)
    expect(cache.get('c')).toBe(picture)
    cache.set('a', { ...picture, url: 'a'.repeat(20) })
    expect(cache.get('a')).toBeUndefined()
    expect(cache.get('c')).toBe(picture)
  })
})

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

  it('reserves inert diagram targets and maps source lines after front matter', () => {
    const note = [
      '---', 'tags: [sample]', '---', '', '```mermaid', 'A --> B', '```', '',
      '> ~~~puml', '> A -> B', '> ~~~', '', '![[Поток.mmd]] ![[Страница]] ![[Фото.svg|80]]',
      '', '```js', '<script>ignored</script>', '```',
    ].join('\n')
    const output = markdownDocument(note)
    expect(output.diagrams).toEqual([
      { engine: 'mermaid', source: 'A --> B\n', firstLine: 6 },
      { engine: 'plantuml', source: 'A -> B\n', firstLine: 10 },
    ])
    expect(output.html).toContain('data-diagram="0"')
    expect(output.html).toContain('data-embed="Поток.mmd"')
    expect(output.html).toContain('data-target="Страница"')
    expect(output.html).toContain('data-image="Фото.svg"')
    expect(output.html).toContain('data-width="80"')
    expect(output.html).not.toContain('A --> B')
    expect(output.html).not.toContain('<script>')
  })

  it.each([
    ['Java', 'public void main() {\n  int count = 3;\n}', 'Java'],
    ['js', 'const value = "str";', 'JavaScript'],
    ['TS extra', 'const value: number = 3;', 'TypeScript'],
    ['py', 'def f():\n    return 3', 'Python'],
    ['golang', 'package main\nvar value = 3', 'Go'],
    ['SQL', 'SELECT 3 FROM example', 'SQL'],
    ['json', '{"count": 3}', 'JSON'],
    ['yml', 'count: 3', 'YAML'],
    ['html', '<script>alert(3)</script>', 'HTML'],
    ['css', 'body { color: red; }', 'CSS'],
    ['c', 'int main() { return 3; }', 'C'],
    ['c++', 'int main() { return 3; }', 'C++'],
    ['sh', 'echo "text" # comment', 'Bash'],
  ])('highlights %s and labels its fence', (info, source, label) => {
    const output = renderMarkdown('~~~~' + info + '\n' + source + '\n~~~~')
    expect(output).toContain('<div class="code-language">' + label + '</div>')
    expect(output).toMatch(/<span class="tok-/)
    expect(output).not.toContain('<script>')
  })

  it('keeps unknown, large, unterminated and malicious code inert', () => {
    const raw = '<img src="https://example.test/x"> [[Заметка]]'
    const unknown = renderMarkdown('```unknown\n' + raw)
    expect(unknown).toContain('&lt;img')
    expect(unknown).not.toContain('<img')
    expect(unknown).not.toContain('data-target=')
    expect(unknown).not.toContain('tok-')
    expect(renderMarkdown('```java\n' + 'x'.repeat(65_537) + '\n```')).not.toContain('tok-')
    expect(renderMarkdown('```\n  plain\n\n```')).toContain('<code>  plain\n\n</code>')
  })
})
