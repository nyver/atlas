import type { EditorState } from '@codemirror/state'
import { ensureSyntaxTree, syntaxTree } from '@codemirror/language'
import { markdownLanguage } from '@codemirror/lang-markdown'
import MarkdownIt from 'markdown-it'

type SyntaxNode = ReturnType<typeof syntaxTree>['topNode']
export type Alignment = '' | 'left' | 'center' | 'right'
export type TableCell = { from: number; to: number; raw: string }
export type MarkdownTable = {
  from: number; to: number; source: string; rows: TableCell[][]; alignment: Alignment[]
}
export type TablePosition = { row: number; column: number }
export type PendingTableCell = TablePosition & { table: MarkdownTable; value: string; error?: string; composing: boolean }
export type TableCommand = 'row-before' | 'row-after' | 'row-up' | 'row-down' | 'row-copy' | 'row-delete' |
  'column-before' | 'column-after' | 'column-left' | 'column-right' | 'column-copy' | 'column-delete' |
  'align-left' | 'align-center' | 'align-right' | 'align-none'
export type TableEdit = { from: number; to: number; insert: string; position: TablePosition }

const markdown = new MarkdownIt({ html: false, linkify: false })

function splitRow(text: string, offset: number): TableCell[] | undefined {
  const start = text.search(/\S/u)
  if (start < 0) return
  const end = text.trimEnd().length
  const delimiters: number[] = []
  let backslashes = 0
  for (let i = start; i < end; i++) {
    if (text[i] === '|') {
      // The two Markdown parsers disagree on a pipe after an even run of backslashes.
      if (backslashes > 0 && backslashes % 2 === 0) return
      if (!backslashes) delimiters.push(i)
    }
    backslashes = text[i] === '\\' ? backslashes + 1 : 0
  }
  if (!delimiters.length) return
  const boundaries = [start - 1, ...delimiters, end]
  if (delimiters[0] === start) boundaries.shift()
  if (delimiters.at(-1) === end - 1) boundaries.pop()
  const cells: TableCell[] = []
  for (let i = 1; i < boundaries.length; i++) {
    const from = boundaries[i - 1] + 1
    const to = boundaries[i]
    cells.push({ from: offset + from, to: offset + to, raw: text.slice(from, to).trim() })
  }
  return cells
}

export function tableCellText(raw: string) { return raw.replace(/\\\|/gu, '|') }

function readTableSource(source: string, from = 0): MarkdownTable | undefined {
  const lines = source.split('\n')
  if (source.length > 16_384 || lines.length >= 100 || lines.length < 2) return
  let offset = from
  const rows: TableCell[][] = []
  let alignment: Alignment[] = []
  for (let i = 0; i < lines.length; i++) {
    const line = lines[i]
    const cells = splitRow(line, offset)
    if (!cells?.length) return
    offset += line.length + 1
    if (i === 1) {
      if (!cells.every(cell => /^:?-+:?$/u.test(cell.raw))) return
      alignment = cells.map(({ raw }) => raw.endsWith(':') ? raw.startsWith(':') ? 'center' : 'right' : raw.startsWith(':') ? 'left' : '')
    } else rows.push(cells)
  }
  if (!alignment.length || !rows.every(row => row.length === alignment.length)) return
  if (rows.length * alignment.length > 2_000) return
  const tree = markdownLanguage.parser.parse(source).topNode
  if (tree.firstChild?.name !== 'Table' || tree.firstChild.nextSibling || tree.firstChild.to !== source.length) return
  const tokens = markdown.parse(source, {})
  if (tokens[0]?.type !== 'table_open' || tokens[0].map?.[1] !== lines.length || tokens.at(-1)?.type !== 'table_close') return
  const content = tokens.filter(token => token.type === 'inline').map(token => token.content)
  const expected = rows.flatMap(row => row.map(cell => tableCellText(cell.raw)))
  if (content.length !== expected.length || content.some((cell, index) => cell !== expected[index])) return
  return { from, to: from + source.length, source, rows, alignment }
}

export function readTable(node: SyntaxNode, state: EditorState) {
  if (node.parent?.name !== 'Document') return
  const from = state.doc.lineAt(node.from).from
  const to = state.doc.lineAt(node.to).to
  return readTableSource(state.sliceDoc(from, to), from)
}

function encodeCell(value: string) {
  if (/[\r\n]/u.test(value)) return
  // Keep existing Markdown escapes. Escape new literal pipes before serializing.
  return value.trim().replace(/(?<!\\)\|/gu, '\\|')
}

function validPosition(table: MarkdownTable, row: number, column: number) {
  return Number.isInteger(row) && Number.isInteger(column) && row >= 0 && row < table.rows.length && column >= 0 && column < table.alignment.length
}

export function editTableCell(table: MarkdownTable, row: number, column: number, value: string): TableEdit | undefined {
  if (!validPosition(table, row, column)) return
  const raw = encodeCell(value)
  if (raw === undefined) return
  const cell = table.rows[row][column]
  const position = { row, column }
  if (raw === cell.raw) return { from: cell.from, to: cell.from, insert: '', position }
  const insert = ` ${raw} `
  const source = table.source.slice(0, cell.from - table.from) + insert + table.source.slice(cell.to - table.from)
  const parsed = readTableSource(source)
  if (!parsed || parsed.rows.length !== table.rows.length || parsed.alignment.length !== table.alignment.length ||
      parsed.rows[row][column].raw !== raw || parsed.rows.some((cells, r) => cells.some((candidate, c) =>
        (r !== row || c !== column) && candidate.raw !== table.rows[r][c].raw))) return
  return { from: cell.from, to: cell.to, insert, position }
}

const separator: Record<Alignment, string> = { '': '---', left: ':---', center: ':---:', right: '---:' }
function serialize(rows: string[][], alignment: Alignment[]) {
  const line = (values: string[]) => '| ' + values.join(' | ') + ' |'
  return [line(rows[0]), line(alignment.map(value => separator[value])), ...rows.slice(1).map(line)].join('\n')
}

function move<T>(values: T[], from: number, to: number) {
  const [value] = values.splice(from, 1)
  values.splice(to, 0, value)
}

export function tableCommandAllowed(table: MarkdownTable, command: TableCommand, row: number, column: number) {
  if (!validPosition(table, row, column)) return false
  switch (command) {
    case 'row-before': case 'row-copy': case 'row-delete': return row > 0
    case 'row-up': return row > 1
    case 'row-down': return row > 0 && row < table.rows.length - 1
    case 'column-left': return column > 0
    case 'column-right': return column < table.alignment.length - 1
    case 'column-delete': return table.alignment.length > 1
    default: return true
  }
}

export function changeTable(table: MarkdownTable, command: TableCommand, row: number, column: number): TableEdit | undefined {
  if (!tableCommandAllowed(table, command, row, column)) return
  const rows = table.rows.map(cells => cells.map(cell => cell.raw))
  const alignment = [...table.alignment]
  const emptyRow = () => alignment.map(() => '')
  switch (command) {
    case 'row-before': rows.splice(row, 0, emptyRow()); break
    case 'row-after': rows.splice(++row, 0, emptyRow()); break
    case 'row-up': move(rows, row, row - 1); row--; break
    case 'row-down': move(rows, row, row + 1); row++; break
    case 'row-copy': rows.splice(row + 1, 0, [...rows[row]]); row++; break
    case 'row-delete': rows.splice(row, 1); row = Math.min(row, rows.length - 1); break
    case 'column-before':
      rows.forEach(cells => cells.splice(column, 0, '')); alignment.splice(column, 0, ''); break
    case 'column-after':
      column++; rows.forEach(cells => cells.splice(column, 0, '')); alignment.splice(column, 0, ''); break
    case 'column-left':
      rows.forEach(cells => move(cells, column, column - 1)); move(alignment, column, column - 1); column--; break
    case 'column-right':
      rows.forEach(cells => move(cells, column, column + 1)); move(alignment, column, column + 1); column++; break
    case 'column-copy':
      rows.forEach(cells => cells.splice(column + 1, 0, cells[column])); alignment.splice(column + 1, 0, alignment[column]); column++; break
    case 'column-delete':
      rows.forEach(cells => cells.splice(column, 1)); alignment.splice(column, 1); column = Math.min(column, alignment.length - 1); break
    case 'align-left': alignment[column] = 'left'; break
    case 'align-center': alignment[column] = 'center'; break
    case 'align-right': alignment[column] = 'right'; break
    case 'align-none': alignment[column] = ''; break
  }
  if (alignment.length === table.alignment.length && alignment.every((value, index) => value === table.alignment[index]) &&
      rows.length === table.rows.length && rows.every((cells, r) => cells.every((value, c) => value === table.rows[r][c].raw))) {
    return { from: table.from, to: table.from, insert: '', position: { row, column } }
  }
  const insert = serialize(rows, alignment)
  const parsed = readTableSource(insert)
  if (!parsed || parsed.rows.length !== rows.length || parsed.alignment.length !== alignment.length ||
      parsed.rows.some((cells, r) => cells.some((cell, c) => cell.raw !== rows[r][c])) ||
      parsed.alignment.some((value, index) => value !== alignment[index])) return
  return { from: table.from, to: table.to, insert, position: { row, column } }
}

export function insertTable(state: EditorState, propertiesEnd = 0) {
  const tree = ensureSyntaxTree(state, state.doc.length, 100)
  if (!tree) return
  const at = Math.max(propertiesEnd, state.selection.main.to)
  let position = state.doc.lineAt(at).to
  for (let block = tree.topNode.firstChild; block; block = block.nextSibling) {
    if (block.from <= at && block.to >= at) {
      position = state.doc.lineAt(block.to).to
      break
    }
  }
  const prefix = position === 0 ? '' : '\n\n'
  const source = serialize([['', ''], ['', '']], ['', ''])
  const insert = prefix + source + '\n\n'
  return { from: position, to: position, insert, tableFrom: position + prefix.length }
}
