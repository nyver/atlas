import { describe, expect, it } from 'vitest'
import MarkdownIt from 'markdown-it'
import { renderAnswer } from '../src/features/assistant/answerMarkdown'

describe('Рендеринг ответа ассистента', () => {
  it('разворачивает markdown-ограждение с вложенной схемой mermaid', () => {
    const answer = [
      'Ниже — черновой каркас статьи.',
      '',
      '```markdown',
      '# Паттерн Saga',
      '',
      '## 1. Проблема',
      '',
      '```mermaid',
      'flowchart LR',
      '    O[Orchestrator] --> S1[Service A]',
      '```',
      '',
      '## 2. Определение Saga',
      '```',
      '',
      'После каркаса.',
    ].join('\n')
    const { html, diagrams } = renderAnswer(answer, [])
    expect(html).toContain('<h1>Паттерн Saga</h1>')
    expect(html).toContain('<h2>1. Проблема</h2>')
    expect(html).toContain('<h2>2. Определение Saga</h2>')
    expect(html).toContain('<p>После каркаса.</p>')
    expect(html).not.toContain('# Паттерн Saga</code>')
    expect(diagrams).toEqual([{ source: 'flowchart LR\n    O[Orchestrator] --> S1[Service A]\n' }])
    expect(html).toContain('data-diagram="0"')
    expect(html).not.toContain('language-mermaid')
  })

  it('сохраняет ограждения кода других языков', () => {
    const { html, diagrams } = renderAnswer('```go\nfmt.Println()\n```', [])
    expect(html).toContain('fmt.Println()')
    expect(html).toContain('<pre')
    expect(diagrams).toEqual([])
  })

  it('оставляет незакрытое markdown-ограждение как есть', () => {
    const { html } = renderAnswer('```markdown\n# Черновик', [])
    expect(html).toContain('<pre')
    expect(html).not.toContain('<h1>')
  })

  it('разворачивает несколько markdown-ограждений и учитывает md-синоним', () => {
    const answer = ['```md', '## Первый', '```', 'текст', '```markdown', '## Второй', '```'].join('\n')
    const { html } = renderAnswer(answer, [])
    expect(html).toContain('<h2>Первый</h2>')
    expect(html).toContain('<h2>Второй</h2>')
  })

  it('помечает подтверждённые и неподтверждённые ссылки внутри развёрнутого каркаса', () => {
    const answer = ['```markdown', 'Факт [S1] и домысел [S2].', '```'].join('\n')
    const { html } = renderAnswer(answer, ['S1'])
    expect(html).toContain('data-source="S1"')
    expect(html).toContain('unconfirmed-source')
  })

  it('копирует исходные строки каждой таблицы из развёрнутого ответа с CRLF', () => {
    const first = '| Критерий | Значение |\n| :--- | ---: |\n| **Учёт** [S1] | `a\\|b` [ссылка](https://outside.invalid/) |'
    const second = 'A | B\n:---: | ---\n1 | 2'
    const text = ['До', '', '```markdown', '# Заголовок', '', first, '', 'Между', '', second, '```', '', 'После'].join('\r\n')
    const { html, copyBlocks } = renderAnswer(text, ['S1'])
    expect(copyBlocks).toEqual([{ kind: 'table', markdown: first }, { kind: 'table', markdown: second }])
    expect(html.match(/data-copy-block="\d+"/gu)).toEqual(['data-copy-block="0"', 'data-copy-block="1"'])
    expect(html).toContain('data-source="S1"')
    expect(html).toContain('text-align:right')
  })

  it.each([
    '> | A | B |\n> | :--- | ---: |\n> | *а* | `b\\|c` |',
    '- | A | B |\n  | :--- | ---: |\n  | *а* | `b\\|c` |',
    '> - Пункт\n>\n>   | A | B |\n>   | :--- | ---: |\n>   | *а* | `b\\|c` |',
    '- Пункт\n\n  > | A | B |\n  > | :--- | ---: |\n  > | *а* | `b\\|c` |',
  ])('копирует самостоятельную таблицу из контейнера %s', text => {
    const expected = '| A | B |\n| :--- | ---: |\n| *а* | `b\\|c` |'
    const { copyBlocks } = renderAnswer(text, [])
    expect(copyBlocks).toEqual([{ kind: 'table', markdown: expected }])
    const parser = new MarkdownIt()
    const cells = (value: string) => parser.parse(value, {}).filter(token => token.type === 'inline' && token.level >= 3).map(token => token.content)
    expect(cells(copyBlocks[0].markdown)).toEqual(['A', 'B', '*а*', '`b|c`'])
  })

  it('сохраняет порядок и исходник таблиц и разных диаграмм', () => {
    const mermaid = '~~~MeRmAiD\nflowchart LR\n  A --> B\n~~~'
    const table = '| A | B |\n| --- | --- |\n| 1 | 2 |'
    const plantuml = '````plantuml\nAlice -> Bob\n```\n````'
    const puml = '```puml\nBob -> Alice\n```'
    const { html, diagrams, copyBlocks } = renderAnswer([mermaid, table, plantuml, puml].join('\n\n'), [])
    expect(copyBlocks).toEqual([
      { kind: 'diagram', markdown: mermaid }, { kind: 'table', markdown: table },
      { kind: 'diagram', markdown: plantuml }, { kind: 'diagram', markdown: puml },
    ])
    expect(diagrams).toEqual([{ source: 'flowchart LR\n  A --> B\n' }])
    expect(html).toContain('data-diagram="0"')
    expect(html).toContain('language-plantuml')
    expect(html.match(/data-copy-block="\d+"/gu)).toEqual(['data-copy-block="0"', 'data-copy-block="1"', 'data-copy-block="2"', 'data-copy-block="3"'])
  })

  it('копирует оборванную вложенную диаграмму с закрывающим ограждением', () => {
    const { copyBlocks } = renderAnswer('> ```mermaid\n> sequenceDiagram\n>   A->>B: Привет', [])
    expect(copyBlocks).toEqual([{ kind: 'diagram', markdown: '```mermaid\nsequenceDiagram\n  A->>B: Привет\n```' }])
  })

  it('не создаёт действия у кода и подложной разметки', () => {
    const text = ['<button data-copy-block="0">Подмена</button>', '', '[ссылка](https://outside.invalid/)', '',
      '![ресурс](https://outside.invalid/image.png)', '', '````go', '| A | B |', '| --- | --- |', '```mermaid', 'A --> B', '```', '````'].join('\n')
    const { html, copyBlocks } = renderAnswer(text, [])
    expect(copyBlocks).toEqual([])
    expect(html).not.toContain('<button')
    expect(html).not.toContain('<a ')
    expect(html).not.toContain('<img')
    expect(html).toContain('&lt;button')
    expect(html).toContain('language-go')
    expect(html).toContain('```mermaid')
  })

  it('сохраняет вложенный пример Markdown внутри обычного ограждения', () => {
    const example = '````text\n```md\n| A | B |\n| --- | --- |\n```\n````'
    const { html, copyBlocks } = renderAnswer(example, [])
    expect(copyBlocks).toEqual([])
    expect(html).toContain('```md\n| A | B |\n| --- | --- |\n```')
  })
})
