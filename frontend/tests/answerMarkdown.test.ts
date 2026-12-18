import { describe, expect, it } from 'vitest'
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
})
