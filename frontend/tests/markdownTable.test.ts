import { EditorState } from '@codemirror/state'
import { describe, expect, it } from 'vitest'
import { liveBlocks, liveProperties } from '../src/features/editor/liveBlocks'
import { liveMarkdown } from '../src/features/editor/livePreview'
import { changeTable, editTableCell, insertTable, type TableCommand } from '../src/features/editor/markdownTable'

const source = '| Вход | Проверка | Снимки |\n| :--- | :---: | ---: |\n| A · 3 | Принять 3 | `a\\|b` |\n| B · 5 |  | **Текст** 🌿 |'

function state(text: string, anchor = text.length) {
  return EditorState.create({ doc: text, selection: { anchor }, extensions: [liveMarkdown, liveProperties, liveBlocks] })
}

function table(text: string) {
  const result = state(text).field(liveBlocks).tables[0]
  expect(result).toBeDefined()
  return result
}

describe('Markdown table edits', () => {
  it('reads source spans and preserves empty cells, alignment and escapes', () => {
    const result = table(source)
    expect(result.alignment).toEqual(['left', 'center', 'right'])
    expect(result.rows.map(row => row.map(cell => cell.raw))).toEqual([
      ['Вход', 'Проверка', 'Снимки'], ['A · 3', 'Принять 3', '`a\\|b`'], ['B · 5', '', '**Текст** 🌿'],
    ])
    expect(table('a | b\n--- | ---\nx | y').rows).toHaveLength(2)
    expect(table('| a | b |\n| --- | --- |').rows).toHaveLength(1)
  })

  it('replaces only the selected cell and escapes literal pipes', () => {
    const text = '# До\n\n' + source + '\n\nПосле'
    const input = table(text)
    const edit = editTableCell(input, 2, 1, 'Новый | текст')!
    const next = text.slice(0, edit.from) + edit.insert + text.slice(edit.to)
    expect(next).toBe(text.replace('| B · 5 |  |', '| B · 5 | Новый \\| текст |'))
    expect(table(next).rows[2][1].raw).toBe('Новый \\| текст')
    expect(editTableCell(input, 1, 0, 'a\nb')).toBeUndefined()
    expect(editTableCell(input, 20, 1, 'a')).toBeUndefined()
  })

  it.each<TableCommand>(['row-before', 'row-after', 'row-up', 'row-copy', 'row-delete', 'column-before', 'column-after',
    'column-left', 'column-right', 'column-copy', 'column-delete', 'align-left', 'align-center', 'align-right', 'align-none'])(
  'produces a valid table for %s', command => {
    const original = table(source)
    const result = changeTable(original, command, 2, 1)
    expect(result).toBeDefined()
    const parsed = table(result!.insert || original.source)
    expect(parsed.rows.every(row => row.length === parsed.alignment.length)).toBe(true)
  })

  it('moves complete columns and rows, and prevents deleting the last column', () => {
    const moved = table(changeTable(table(source), 'column-left', 1, 2)!.insert)
    expect(moved.alignment).toEqual(['left', 'right', 'center'])
    expect(moved.rows[1].map(cell => cell.raw)).toEqual(['A · 3', '`a\\|b`', 'Принять 3'])
    const down = table(changeTable(table(source), 'row-down', 1, 0)!.insert)
    expect(down.rows[1][0].raw).toBe('B · 5')
    const header = table('| a |\n| --- |')
    expect(changeTable(header, 'column-delete', 0, 0)).toBeUndefined()
    const added = table(changeTable(header, 'row-after', 0, 0)!.insert)
    expect(added.rows).toHaveLength(2)
    expect(table(changeTable(added, 'row-delete', 1, 0)!.insert).rows).toHaveLength(1)
  })

  it('exposes irregular, nested and incomplete tables in source', () => {
    for (const text of [
      '| a | b |\n| --- | --- |\n| x |', '| a | b |\n| --- | --- |\n| x | y | z |',
      '> | a | b |\n> | --- | --- |\n> | x | y |', '```md\n' + source + '\n```',
      '---\n' + source + '\n---\n# Note', '| a | b |\n| --- |',
    ]) expect(state(text).field(liveBlocks).tables).toEqual([])
  })

  it('inserts a separate table after a block without rewriting the existing text', () => {
    const text = '# Учёт\n\n```java\nint x = 1;\n```\n\nКонец'
    const initial = state(text, text.indexOf('int'))
    const edit = insertTable(initial)!
    const next = initial.update({ changes: edit }).state
    expect(next.doc.toString().replace(edit.insert, '')).toBe(text)
    expect(next.field(liveBlocks).tables[0].from).toBe(edit.tableFrom)
    expect(table(next.doc.toString()).rows).toHaveLength(2)
  })

  it.each(['', '# Учёт', '---\ntitle: Учёт\n---\n\nТекст', '- One\n- Two', source])('inserts safely in %s', text => {
    const initial = state(text, 0)
    const edit = insertTable(initial, initial.field(liveProperties)?.to ?? 0)!
    const next = initial.update({ changes: edit }).state
    expect(next.doc.toString().slice(0, edit.from) + next.doc.toString().slice(edit.from + edit.insert.length)).toBe(text)
    expect(next.field(liveBlocks).tables.some(table => table.from === edit.tableFrom)).toBe(true)
  })

  it('does not normalize unchanged alignment or edit a different equal table', () => {
    const body = 'a | b\n--- | ---\nx | y'
    const text = body + '\n\nРаздел\n\n' + body
    const tables = state(text).field(liveBlocks).tables
    const same = changeTable(tables[0], 'align-none', 0, 0)!
    expect(same.insert).toBe('')
    expect(same.from).toBe(same.to)
    const change = editTableCell(tables[1], 1, 0, 'changed')!
    const next = state(text).update({ changes: change }).state
    expect(next.doc.toString().startsWith(body + '\n\nРаздел\n\n')).toBe(true)
    expect(next.field(liveBlocks).tables[1].rows[1][0].raw).toBe('changed')
  })
})
