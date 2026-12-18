import { StateField, type EditorState, type Range } from '@codemirror/state'
import { syntaxTree } from '@codemirror/language'
import { Decoration, EditorView, WidgetType, type DecorationSet } from '@codemirror/view'
import { markdownDocument, markdownLinkTarget } from '../preview/markdown'
import { readLiveProperties } from './liveProperties'

type SyntaxNode = ReturnType<typeof syntaxTree>['topNode']
type Cell = { at: number; text: string }
type Table = { from: number; to: number; rows: Cell[][] }
export type LiveMermaid = { from: number; to: number; firstLine: number; source: string }

// The DOM belongs to the view. EditorState keeps only immutable block descriptors.
export const mermaidTargets = new WeakMap<HTMLElement, LiveMermaid>()

class MermaidWidget extends WidgetType {
  constructor(readonly block: LiveMermaid) { super() }

  eq(other: MermaidWidget) {
    return this.block.from === other.block.from && this.block.to === other.block.to &&
      this.block.firstLine === other.block.firstLine && this.block.source === other.block.source
  }

  toDOM(view: EditorView) {
    const holder = view.dom.ownerDocument.createElement('div')
    holder.className = 'live-mermaid'
    mermaidTargets.set(holder, this.block)
    return holder
  }

  destroy(dom: HTMLElement) { mermaidTargets.delete(dom) }

  ignoreEvent(event: Event) { return event.type !== 'mousedown' || !(event as MouseEvent).shiftKey }
}

export function referenceKey(label: string) {
  return label.trim().replace(/\s+/gu, ' ').toLowerCase()
}

function readTable(node: SyntaxNode, state: EditorState): Table {
  const rows: Cell[][] = []
  for (let row = node.firstChild; row; row = row.nextSibling) {
    if (row.name !== 'TableHeader' && row.name !== 'TableRow') continue
    rows.push(row.getChildren('TableCell').map(cell => ({
      at: cell.from - node.from,
      text: state.sliceDoc(cell.from, cell.to).replace(/\\\|/g, '|'),
    })))
  }
  return { from: node.from, to: node.to, rows }
}

function readBlocks(state: EditorState) {
  const tables: Table[] = []
  const mermaid: LiveMermaid[] = []
  let diagrams: Map<number, string> | undefined
  const references = new Map<string, string>()
  const properties = state.field(liveProperties)
  syntaxTree(state).iterate({
    enter(ref) {
      if (ref.name !== 'Document' && properties?.closed && ref.to <= properties.to) return false
      switch (ref.name) {
        case 'Document': case 'Blockquote': case 'BulletList': case 'OrderedList': case 'ListItem':
          return
        case 'Table':
          if (ref.to - ref.from <= 16_384 && state.doc.lineAt(ref.to).number - state.doc.lineAt(ref.from).number < 100) {
            tables.push(readTable(ref.node, state))
          }
          break
        case 'FencedCode': {
          const info = ref.node.getChild('CodeInfo')
          if (!info || !/^mermaid(?:\s|$)/iu.test(state.sliceDoc(info.from, info.to)) ||
              ref.node.getChildren('CodeMark').length !== 2) break
          const firstLine = state.doc.lineAt(ref.from).number + 1
          // Use the same Markdown fence extraction as reading mode, including
          // indentation and container prefixes in nested quotes and lists.
          diagrams ??= new Map(markdownDocument(state.doc.toString()).diagrams
            .filter(diagram => diagram.engine === 'mermaid')
            .map(diagram => [diagram.firstLine, diagram.source]))
          const source = diagrams.get(firstLine)
          if (source?.trim()) mermaid.push({
            from: state.doc.lineAt(ref.from).from, to: state.doc.lineAt(ref.to).to, firstLine, source,
          })
          break
        }
        case 'LinkReference': {
          const label = ref.node.getChild('LinkLabel')
          const url = ref.node.getChild('URL')
          if (label && url) {
            const key = referenceKey(state.sliceDoc(label.from + 1, label.to - 1))
            if (!references.has(key)) references.set(key, markdownLinkTarget(state.sliceDoc(url.from, url.to).replace(/^<(.*)>$/u, '$1')))
          }
          break
        }
      }
      return false
    },
  })
  return { tables, references, mermaid }
}

function goTo(view: EditorView, from: number) {
  view.dispatch({ selection: { anchor: from } })
  view.focus()
}

class TableWidget extends WidgetType {
  constructor(readonly table: Table) { super() }

  eq(other: TableWidget) { return this.table === other.table }

  toDOM(view: EditorView) {
    const doc = view.dom.ownerDocument
    const holder = doc.createElement('div')
    holder.className = 'live-table'
    const table = holder.appendChild(doc.createElement('table'))
    const header = table.createTHead()
    const body = table.createTBody()
    const width = this.table.rows[0]?.length ?? 0
    this.table.rows.forEach((row, index) => {
      const tr = (index === 0 ? header : body).insertRow()
      for (let i = 0; i < width; i++) {
        const cell = tr.appendChild(doc.createElement(index === 0 ? 'th' : 'td'))
        if (index === 0) cell.setAttribute('scope', 'col')
        cell.textContent = row[i]?.text ?? ''
        cell.addEventListener('mousedown', event => {
          if (event.button !== 0 || event.shiftKey) return
          event.preventDefault()
          goTo(view, view.posAtDOM(holder) + (row[i]?.at ?? row.at(-1)?.at ?? 0))
        })
      }
    })
    return holder
  }

  ignoreEvent(event: Event) { return event.type !== 'mousedown' || !(event as MouseEvent).shiftKey }
}

export const liveProperties = StateField.define({
  create: state => readLiveProperties(state.doc),
  update(value, transaction) {
    const watchTo = value?.to ?? transaction.startState.doc.line(1).to
    return transaction.docChanged && transaction.changes.touchesRange(0, watchTo)
      ? readLiveProperties(transaction.state.doc) : value
  },
})

class PropertiesWidget extends WidgetType {
  constructor(readonly properties: NonNullable<ReturnType<typeof readLiveProperties>>) { super() }

  eq(other: PropertiesWidget) { return this.properties === other.properties }

  toDOM(view: EditorView) {
    const doc = view.dom.ownerDocument
    const holder = doc.createElement('section')
    holder.className = 'live-properties'
    const title = holder.appendChild(doc.createElement('strong'))
    title.textContent = 'Свойства'
    const button = holder.appendChild(doc.createElement('button'))
    button.className = 'link-button'
    button.type = 'button'
    button.textContent = 'Править YAML'
    button.addEventListener('click', () => goTo(view, 0))
    const list = holder.appendChild(doc.createElement('dl'))
    for (const { key, value } of this.properties.entries) {
      list.appendChild(doc.createElement('dt')).textContent = key
      list.appendChild(doc.createElement('dd')).textContent = value
    }
    return holder
  }
}

class PropertiesIssue extends WidgetType {
  constructor(readonly message: string) { super() }

  eq(other: PropertiesIssue) { return this.message === other.message }

  toDOM(view: EditorView) {
    const message = view.dom.ownerDocument.createElement('div')
    message.className = 'live-properties-error'
    message.setAttribute('role', 'status')
    message.textContent = this.message
    return message
  }
}

function blockDecorations(state: EditorState, tables: Table[], mermaid: LiveMermaid[]): DecorationSet {
  const selection = state.selection.ranges
  const active = (from: number, to: number) => selection.some(range => range.from <= to && range.to >= from)
  const properties = state.field(liveProperties)
  const ranges: Range<Decoration>[] = []
  if (properties?.issue) {
    ranges.push(Decoration.widget({ widget: new PropertiesIssue(properties.issue), block: true, side: -1 }).range(0))
  } else if (properties && !active(0, properties.to)) {
    ranges.push(Decoration.replace({
      widget: new PropertiesWidget(properties), block: true, inclusive: false,
    }).range(0, properties.to))
  }
  for (const table of tables) {
    if ((properties?.closed && table.from < properties.to) || active(table.from, table.to)) continue
    ranges.push(Decoration.replace({
      widget: new TableWidget(table), block: true, inclusive: false,
    }).range(table.from, table.to))
  }
  for (const block of mermaid) {
    if ((properties?.closed && block.from < properties.to) || active(block.from, block.to)) continue
    ranges.push(Decoration.replace({
      widget: new MermaidWidget(block), block: true, inclusive: false,
    }).range(block.from, block.to))
  }
  return Decoration.set(ranges, true)
}

function blocks(state: EditorState) {
  const data = readBlocks(state)
  return { ...data, decorations: blockDecorations(state, data.tables, data.mermaid) }
}

export const liveBlocks = StateField.define({
  create: blocks,
  update(value, transaction) {
    if (syntaxTree(transaction.startState) !== syntaxTree(transaction.state) || transaction.docChanged) return blocks(transaction.state)
    if (transaction.selection) return { ...value, decorations: blockDecorations(transaction.state, value.tables, value.mermaid) }
    return value
  },
  provide: field => EditorView.decorations.from(field, value => value.decorations),
})
