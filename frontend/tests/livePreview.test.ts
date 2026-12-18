import { EditorSelection, EditorState, Text } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import { liveBlocks, liveProperties } from '../src/features/editor/liveBlocks'
import { liveFormatting, liveLinkAt } from '../src/features/editor/liveFormatting'
import { liveMarkdown } from '../src/features/editor/livePreview'
import { readLiveProperties } from '../src/features/editor/liveProperties'
import { markdownDocument } from '../src/features/preview/markdown'
import { classHighlighter, highlightTree } from '@lezer/highlight'
import { syntaxTree } from '@codemirror/language'
import { makeEditorState } from '../src/features/editor/editorState'

function documentState(doc: string, anchor = doc.length) {
  return EditorState.create({ doc, selection: { anchor }, extensions: [liveMarkdown, liveProperties, liveBlocks] })
}

describe('Live Markdown formatting', () => {
  it('replaces a closed Mermaid sequence diagram only outside the selection', () => {
    const doc = '# Учёт\n\n```mermaid\nsequenceDiagram\n  participant A as Учёт\n  A->>B: Операция\n```\n\nКонец'
    const state = documentState(doc)
    expect(state.field(liveBlocks).decorations.size).toBe(1)
    const editing = state.update({ selection: { anchor: doc.indexOf('sequenceDiagram') } }).state
    expect(editing.field(liveBlocks).decorations.size).toBe(0)
    expect(editing.doc.toString()).toBe(doc)
  })

  it('extracts diagram bodies and source lines consistently with reading mode', () => {
    for (const fence of [
      '```mermaid\nflowchart LR\n  A --> B\n```',
      '~~~MERMAID extra\nflowchart LR\n  A --> B\n~~~',
      '> ```mermaid\n> flowchart LR\n>   A --> B\n> ```',
      '- item\n  ```mermaid\n  flowchart LR\n    A --> B\n  ```',
      '  ```mermaid\n  flowchart LR\n    A --> B\n  ```',
      '```puml\nA -> B\n```',
      '~~~PLANTUML extra\nAlice -> Bob\n~~~',
      '> ```plantuml\n> Alice -> Bob\n> ```',
      '- item\n  ```puml\n  Alice -> Bob\n  ```',
    ]) {
      const doc = '---\ntitle: Учёт\n---\n\n' + fence + '\n\nКонец'
      const blocks = documentState(doc).field(liveBlocks).diagrams
      expect(blocks.map(({ engine, source, firstLine }) => ({ engine, source, firstLine })))
        .toEqual(markdownDocument(doc).diagrams)
      expect(blocks).toHaveLength(1)
    }
    for (const fence of [
      '```mermaid\nflowchart LR', '```mermaid\n\n```',
      '```puml\nA -> B', '```plantuml\n\n```', '```js\nA -> B\n```',
      '````md\n```mermaid\nA -> B\n```\n````',
    ]) {
      expect(documentState('Начало\n\n' + fence).field(liveBlocks).diagrams).toEqual([])
    }
  })

  it('reveals every touched Mermaid block while preserving the original document', () => {
    const fence = '```mermaid\nflowchart LR\nA --> B\n```'
    const doc = 'Начало\n\n' + fence + '\n\n```puml\nAlice -> Bob\n```\n\nКонец'
    const state = documentState(doc)
    const [first, second] = state.field(liveBlocks).diagrams
    expect(state.field(liveBlocks).decorations.size).toBe(2)
    for (const anchor of [first.from, first.to, second.from, second.to]) {
      expect(state.update({ selection: { anchor } }).state.field(liveBlocks).decorations.size).toBe(1)
    }
    const selected = state.update({ selection: EditorSelection.range(first.from, second.to) }).state
    expect(selected.field(liveBlocks).decorations.size).toBe(0)
    const multiple = EditorState.create({
      doc, extensions: [liveMarkdown, liveProperties, liveBlocks, EditorState.allowMultipleSelections.of(true)],
      selection: EditorSelection.create([EditorSelection.cursor(first.from), EditorSelection.cursor(second.to)]),
    })
    expect(multiple.field(liveBlocks).decorations.size).toBe(0)
    const collapsed = selected.update({ selection: { anchor: doc.length } }).state
    expect(collapsed.field(liveBlocks).decorations.size).toBe(2)
    expect(collapsed.doc).toBe(state.doc)
  })

  it('updates the engine when the language of a closed diagram changes', () => {
    const doc = 'Начало\n\n```mermaid\nAlice -> Bob\n```\n\nКонец'
    const state = documentState(doc)
    const from = doc.indexOf('mermaid')
    const change = state.update({ changes: { from, to: from + 'mermaid'.length, insert: 'puml' } }).state
    expect(change.field(liveBlocks).diagrams[0]).toMatchObject({ engine: 'plantuml', source: 'Alice -> Bob\n' })
    expect(change.field(liveBlocks).decorations.size).toBe(1)
  })

  it('only hides parsed markers off the current line', () => {
    const doc = '# Заголовок **жирный**\n\n> [!note] Пример\n> *курсив* и `code`\n\n\\*буквально* и **незакрыто\n\nВвод 🌿'
    const state = documentState(doc)
    const hidden = (current: EditorState) => liveFormatting(current, [{ from: 0, to: current.doc.length }])
      .filter(range => range.value.spec.inclusive === false)
      .map(range => current.sliceDoc(range.from, range.to))
    expect(hidden(state)).toEqual(expect.arrayContaining(['# ', '**', '> ', '[!note] ', '*', '`']))
    expect(hidden(state)).not.toContain('\\*')
    expect(hidden(state).filter(value => value === '**')).toHaveLength(2)
    expect(hidden(state.update({ selection: { anchor: 5 } }).state)).not.toContain('**')
  })

  it('recognizes links and ignores embeds, code, escaped syntax and HTML comments', () => {
    const doc = [
      '[[Заметка#раздел|Подпись]] [Markdown](./Note.md) [Локальная][ref] [Внешняя](https://example.test)',
      '', '![картинка](local.png) ![[Фото.png]] `[[Код]]` \\[[Экранирована]] <!-- [[Комментарий]] -->',
      '', '[ref]: ./Other.md', '',
    ].join('\n')
    const state = documentState(doc)
    expect(liveLinkAt(state, doc.indexOf('Подпись'))).toEqual({ target: 'Заметка#раздел', wiki: true })
    expect(liveLinkAt(state, doc.indexOf('Markdown'))).toEqual({ target: './Note.md', wiki: false })
    expect(liveLinkAt(state, doc.indexOf('Локальная'))).toEqual({ target: './Other.md', wiki: false })
    for (const token of ['Внешняя', 'картинка', 'Фото.png', 'Код', 'Экранирована', 'Комментарий']) {
      expect(liveLinkAt(state, doc.indexOf(token) + 1)).toBeUndefined()
    }
  })

  it('limits table widgets and reveals a table when the selection touches it', () => {
    const rows = '| a | b |\n| --- | --- |\n| c | d |'
    const doc = rows + '\n\nОбычный текст'
    const state = documentState(doc)
    expect(state.field(liveBlocks).decorations.size).toBe(1)
    const selected = state.update({ selection: { anchor: state.doc.length, head: 5 } }).state
    expect(selected.field(liveBlocks).decorations.size).toBe(0)
    expect(documentState(rows + '\n' + '| c | d |\n'.repeat(110) + '\nВвод').field(liveBlocks).decorations.size).toBe(0)
  })

  it('highlights mounted language trees and reveals both code fences on entry', () => {
    const doc = '# Учёт\n\n```Java extra\npublic void main() {\n  int value = 3;\n}\n```\n\nКонец'
    const source = makeEditorState(doc, false)
    const live = documentState(doc)
    for (const state of [source, live]) {
      const code: string[] = []
      highlightTree(syntaxTree(state), classHighlighter, (from, to, classes) => {
        if (classes.includes('tok-keyword')) code.push(state.sliceDoc(from, to))
      })
      expect(code).toContain('public')
    }
    const ranges = (state: EditorState) => liveFormatting(state, [{ from: 0, to: state.doc.length }])
      .filter(range => range.value.spec.inclusive === false)
      .map(range => state.sliceDoc(range.from, range.to))
    expect(ranges(live)).toContain('```Java extra')
    expect(ranges(live)).toContain('```')
    const editing = live.update({ selection: { anchor: doc.indexOf('public') } }).state
    expect(ranges(editing)).not.toContain('```Java extra')
    expect(ranges(editing)).not.toContain('```')
  })

  it.each([
    ['Java', 'public void main() {}'], ['js', 'const value = "x";'], ['TS extra', 'const value: number = 3;'],
    ['py', 'def f():\n    return 3'], ['golang', 'package main\nvar value = 3'], ['SQL', 'SELECT 3 FROM example'],
    ['json', '{"number": 3}'], ['yml', 'count: 3'], ['html', '<script>alert(3)</script>'], ['css', 'body { color: red; }'],
    ['c', 'int main() { return 3; }'], ['c++', 'int main() { return 3; }'], ['sh', 'echo "text" # comment'],
  ])('highlights body tokens in both editors for %s', (info, body) => {
    const opening = '~~~~' + info + '\n'
    const doc = opening + body + '\n~~~~'
    for (const state of [makeEditorState(doc, false), documentState(doc)]) {
      let tokens = 0
      highlightTree(syntaxTree(state), classHighlighter, (from, to) => {
        if (from >= opening.length && to <= opening.length + body.length) tokens++
      })
      expect(tokens).toBeGreaterThan(0)
    }
  })

  it('updates the mounted grammar when the code language changes', () => {
    const doc = '```unknown\ndef f():\n    return 3\n```'
    const state = documentState(doc)
    const next = state.update({ changes: { from: 3, to: 10, insert: 'python' } }).state
    const tokens: string[] = []
    highlightTree(syntaxTree(next), classHighlighter, (from, to, classes) => {
      if (classes.includes('tok-keyword')) tokens.push(next.sliceDoc(from, to))
    })
    expect(tokens).toEqual(expect.arrayContaining(['def', 'return']))
  })
})

describe('Live YAML properties', () => {
  const parse = (value: string) => readLiveProperties(Text.of(value.split('\n')))

  it('preserves order and reads scalars while retaining nested values in source', () => {
    const value = '---\ncategory: Архитектурный паттерн\naliases: [DLQ, "Очередь"]\ncreated: 2026-12-16\ncount: 2\nactive: true\nconfig: { key: 1 }\n---\n# Текст'
    const result = parse(value)
    expect(result?.to).toBe(value.lastIndexOf('---') + 3)
    expect(result?.entries).toEqual([
      { key: 'category', value: 'Архитектурный паттерн' }, { key: 'aliases', value: 'DLQ, Очередь' },
      { key: 'created', value: '2026-12-16' }, { key: 'count', value: '2' },
      { key: 'active', value: 'true' }, { key: 'config', value: 'См. YAML' },
    ])
    const state = documentState(value)
    expect(state.field(liveBlocks).decorations.size).toBe(1)
    const next = state.update({ changes: { from: value.indexOf('DLQ'), to: value.indexOf('DLQ') + 3, insert: 'DLX' } }).state
    expect(next.field(liveProperties)?.entries[1]?.value).toBe('DLX, Очередь')
    expect(next.doc.line(9).text).toBe('# Текст')
  })

  it('keeps invalid, unclosed, aliased and oversized YAML editable', () => {
    for (const body of ['x: [1', 'x: &anchor text\ny: *anchor', 'x: {<<: { a: 1 }}', 'x: !secret text', 'x: ' + 'ы'.repeat(33_000)]) {
      expect(parse('---\n' + body + '\n---\n# Текст')?.issue).toBeTruthy()
    }
    expect(parse('---\nx: unclosed\n# Текст')?.issue).toBeTruthy()
    expect(parse('# Текст\n\n---')).toBeUndefined()
  })
})
