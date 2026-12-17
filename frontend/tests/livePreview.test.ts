import { EditorState, Text } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import { liveBlocks, liveProperties } from '../src/features/editor/liveBlocks'
import { liveFormatting, liveLinkAt } from '../src/features/editor/liveFormatting'
import { liveMarkdown } from '../src/features/editor/livePreview'
import { readLiveProperties } from '../src/features/editor/liveProperties'

function documentState(doc: string, anchor = doc.length) {
  return EditorState.create({ doc, selection: { anchor }, extensions: [liveMarkdown, liveProperties, liveBlocks] })
}

describe('Live Markdown formatting', () => {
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
