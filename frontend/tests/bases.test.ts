import { describe, expect, it } from 'vitest'
import { EditorSelection, EditorState } from '@codemirror/state'
import { markdownDocument, markdownQueries, renderMarkdown } from '../src/features/preview/markdown'
import { liveBlocks, liveProperties } from '../src/features/editor/liveBlocks'
import { liveMarkdown } from '../src/features/editor/livePreview'
import { addMonth, canEditCell, editableKind, formatGroupLabel, formatTotalLabel, monthDays, monthLabel, validateCellValue, valueText } from '../src/features/bases/format'
import { formatQueryBlock } from '../src/features/bases/block'

function documentState(doc: string, anchor = doc.length) {
  return EditorState.create({ doc, selection: { anchor }, extensions: [liveMarkdown, liveProperties, liveBlocks] })
}

describe('Atlas Bases Markdown block recognition', () => {
  it('reserves inert placeholders for completed standalone blocks after YAML', () => {
    const note = [
      '---', 'title: Registry', 'type: note', '---', '# Registry', '',
      '```atlas-query', 'FROM "Systems/FCD"', 'SELECT name', '```', '',
      '```atlas-query', 'FROM "."', 'WHERE status = "production"', 'SELECT name, rps', '```', '',
      '<img src="https://example.test/x">',
    ].join('\n')
    const result = markdownDocument(note)
    expect(result.queries).toHaveLength(2)
    expect(result.queries[0]).toMatchObject({
      source: 'FROM "Systems/FCD"\nSELECT name\n',
      firstLine: 8,
      startLine: 6,
      endLine: 10,
    })
    expect(result.queries[0].blockText).toBe('```atlas-query\nFROM "Systems/FCD"\nSELECT name\n```')
    expect(result.queries[1].firstLine).toBe(13)
    expect(result.queries[1].source).toContain('WHERE status = "production"')
    expect(result.html.match(/query-placeholder/g)).toHaveLength(2)
    expect(result.html).not.toContain('FROM "Systems/FCD"')
    expect(result.html).not.toContain('<img')
  })

  it('never executes examples inside code, comments, nested containers or unclosed fences', () => {
    const note = [
      '````markdown',
      '```atlas-query',
      'FROM "Example"',
      'SELECT name',
      '```',
      '````',
      '',
      '<!--',
      '```atlas-query',
      'FROM "Commented"',
      'SELECT name',
      '```',
      '-->',
      '',
      '> ```atlas-query',
      '> FROM "Quoted"',
      '> SELECT name',
      '> ```',
      '',
      '- item',
      '  ```atlas-query',
      '  FROM "List"',
      '  SELECT name',
      '  ```',
      '',
      '```atlas-query',
      'FROM "Unclosed"',
      'SELECT name',
    ].join('\n')
    const result = markdownDocument(note)
    expect(result.queries).toEqual([])
    expect(result.html).not.toContain('query-placeholder')
    expect(result.html).not.toContain('data-atlas-query')
    expect(result.html).toContain('&lt;')
  })

  it('treats an explicit closing fence and literal HTML in query values as data', () => {
    const note = '```atlas-query\nFROM "."\nSELECT ["<img src=x onerror=alert(1)>"]\n```\n'
    const queries = markdownQueries(note)
    expect(queries).toHaveLength(1)
    expect(queries[0].source).toContain('<img src=x onerror=alert(1)>')
    const html = renderMarkdown(note)
    expect(html).toContain('query-placeholder')
    expect(html).not.toContain('<img')
  })
})

describe('Live preview Atlas Bases widgets', () => {
  it('replaces a closed standalone query widget and reveals both fences when selection enters it', () => {
    const fence = '```atlas-query\nFROM "."\nSELECT name\n```'
    const second = '```atlas-query\nFROM "Other"\nSELECT rps\n```'
    const doc = '# Title\n\n' + fence + '\n\nMiddle\n\n' + second + '\n\nEnd'
    const state = documentState(doc)
    expect(state.field(liveBlocks).queries).toHaveLength(2)
    expect(state.field(liveBlocks).queries[0]).toMatchObject({
      source: 'FROM "."\nSELECT name\n',
      blockText: fence,
    })
    expect(state.field(liveBlocks).decorations.size).toBe(2)
    const insideFirst = state.update({ selection: { anchor: doc.indexOf('SELECT name') } }).state
    expect(insideFirst.field(liveBlocks).decorations.size).toBe(1)
    expect(insideFirst.doc.toString()).toBe(doc)
    const selectedBoth = state.update({ selection: EditorSelection.range(state.doc.line(2).from, state.doc.line(state.doc.lines - 1).to) }).state
    expect(selectedBoth.field(liveBlocks).decorations.size).toBe(0)
    const collapsed = selectedBoth.update({ selection: { anchor: doc.length } }).state
    expect(collapsed.field(liveBlocks).decorations.size).toBe(2)
  })

  it('does not treat atlas-query examples inside code or unclosed blocks as widgets', () => {
    const nested = '````md\n```atlas-query\nFROM "."\nSELECT name\n```\n````'
    expect(documentState(nested).field(liveBlocks).queries).toEqual([])
    const unclosed = 'Text\n\n```atlas-query\nFROM "."\nSELECT name'
    expect(documentState(unclosed).field(liveBlocks).queries).toEqual([])
    const commented = '<!--\n```atlas-query\nFROM "."\nSELECT name\n```\n-->'
    expect(documentState(commented).field(liveBlocks).queries).toEqual([])
  })
})

describe('Atlas Bases formatting helpers', () => {
  it('formats scalar, list, null and error values as text without HTML interpretation', () => {
    expect(valueText({ kind: 'string', text: '<b>x</b>' })).toBe('<b>x</b>')
    expect(valueText({ kind: 'null' })).toBe('')
    expect(valueText({ kind: 'list', items: [{ kind: 'string', text: 'api' }, { kind: 'number', text: '2' }] })).toBe('api, 2')
    expect(valueText({ kind: 'error', code: 'NOT_NUMBER', message: 'Не число' })).toBe('Не число')
    expect(formatGroupLabel({ kind: 'null' })).toBe('Без значения')
    expect(formatTotalLabel({ func: 'COUNT', star: true })).toBe('COUNT(*)')
    expect(formatTotalLabel({ func: 'SUM', key: 'rps' })).toBe('SUM(rps)')
    expect(formatQueryBlock('FROM "."\nSELECT name\n')).toBe('```atlas-query\nFROM "."\nSELECT name\n```')
  })

  it('computes calendar months without timezone shifts and leap-day grids', () => {
    expect(addMonth('2028-02', 1)).toBe('2028-03')
    expect(addMonth('2028-01', -1)).toBe('2027-12')
    expect(addMonth('2028-12', 1)).toBe('2029-01')
    expect(monthLabel('2028-02')).toBe('Февраль 2028')
    const days = monthDays('2028-02')
    expect(days).toHaveLength(29)
    expect(days[28].date).toBe('2028-02-29')
    expect(days[0].leading).toBe(1) // 1 February 2028 is Tuesday; Monday-first index 1
  })

  it('decides cell editability by column and scalar value kinds', () => {
    const row = { fileId: 'f1', path: 'a.md', title: 'a', revision: 'r1', values: [] }
    const column = { key: 'rps', label: 'RPS', computed: false, editable: true }
    expect(canEditCell(column, { kind: 'number', text: '1' }, row)).toBe(true)
    expect(canEditCell(column, { kind: 'null' }, row)).toBe(true)
    expect(canEditCell(column, { kind: 'list', items: [] }, row)).toBe(false)
    expect(canEditCell(column, { kind: 'error', code: 'NOT_NUMBER' }, row)).toBe(false)
    expect(canEditCell({ ...column, computed: true, editable: false }, { kind: 'string', text: 'x' }, row)).toBe(false)
    expect(canEditCell(column, { kind: 'string', text: 'x' }, { ...row, fileId: '' })).toBe(false)
    expect(editableKind({ kind: 'date', text: '2028-02-29' })).toBe('date')
    expect(editableKind(undefined)).toBe('string')
    expect(validateCellValue('number', '42000')).toBe('')
    expect(validateCellValue('number', '1.5')).toBe('')
    expect(validateCellValue('number', 'NaN')).toContain('число')
    expect(validateCellValue('boolean', 'TRUE')).toBe('')
    expect(validateCellValue('boolean', 'maybe')).toContain('true или false')
    expect(validateCellValue('date', '2028-02-29')).toBe('')
    expect(validateCellValue('date', '2027-02-29')).toContain('календарную дату')
    expect(validateCellValue('string', 'Команда: "А" #1')).toBe('')
  })
})
