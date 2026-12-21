import { StateField, type EditorState, type Range } from '@codemirror/state'
import { syntaxTree } from '@codemirror/language'
import { Decoration, EditorView, WidgetType, type DecorationSet } from '@codemirror/view'
import { markdownDiagrams, markdownLinkTarget, markdownQueries, type QueryPreview } from '../preview/markdown'
import type { DiagramEngine } from '../preview/formats'
import { readLiveProperties } from './liveProperties'
import { readTable, type MarkdownTable } from './markdownTable'

export type LiveDiagram = { from: number; to: number; firstLine: number; source: string; engine: DiagramEngine }
export type LiveQuery = QueryPreview

// The DOM belongs to the view. EditorState keeps only immutable block descriptors.
export const diagramTargets = new WeakMap<HTMLElement, LiveDiagram>()
export const tableTargets = new WeakMap<HTMLElement, MarkdownTable>()
export const queryTargets = new WeakMap<HTMLElement, LiveQuery>()

class QueryWidget extends WidgetType {
  constructor(readonly block: LiveQuery) { super() }

  eq(other: QueryWidget) {
    return this.block.from === other.block.from && this.block.to === other.block.to &&
      this.block.firstLine === other.block.firstLine && this.block.source === other.block.source &&
      this.block.blockText === other.block.blockText
  }

  toDOM(view: EditorView) {
    const holder = view.dom.ownerDocument.createElement('div')
    holder.className = 'live-query'
    queryTargets.set(holder, this.block)
    return holder
  }

  destroy(dom: HTMLElement) { queryTargets.delete(dom) }

  ignoreEvent(event: Event) { return event.type !== 'mousedown' || (event as MouseEvent).shiftKey }
}

class DiagramWidget extends WidgetType {
  constructor(readonly block: LiveDiagram) { super() }

  eq(other: DiagramWidget) {
    return this.block.from === other.block.from && this.block.to === other.block.to &&
      this.block.firstLine === other.block.firstLine && this.block.source === other.block.source && this.block.engine === other.block.engine
  }

  toDOM(view: EditorView) {
    const holder = view.dom.ownerDocument.createElement('div')
    holder.className = `live-diagram live-${this.block.engine}`
    diagramTargets.set(holder, this.block)
    return holder
  }

  destroy(dom: HTMLElement) { diagramTargets.delete(dom) }

  ignoreEvent(event: Event) { return event.type !== 'mousedown' || !(event as MouseEvent).shiftKey }
}

export function referenceKey(label: string) {
  return label.trim().replace(/\s+/gu, ' ').toLowerCase()
}

function readBlocks(state: EditorState) {
  const tables: MarkdownTable[] = []
  const diagrams: LiveDiagram[] = []
  const queries: LiveQuery[] = []
  let fences: Map<number, ReturnType<typeof markdownDiagrams>[number]> | undefined
  let queryFences: Map<number, QueryPreview> | undefined
  const references = new Map<string, string>()
  const properties = state.field(liveProperties)
  syntaxTree(state).iterate({
    enter(ref) {
      if (ref.name !== 'Document' && properties?.closed && ref.to <= properties.to) return false
      switch (ref.name) {
        case 'Document': case 'Blockquote': case 'BulletList': case 'OrderedList': case 'ListItem':
          return
        case 'Table': {
          const table = readTable(ref.node, state)
          if (table) tables.push(table)
          break
        }
        case 'FencedCode': {
          const info = ref.node.getChild('CodeInfo')
          if (!info || ref.node.getChildren('CodeMark').length !== 2) break
          const language = state.sliceDoc(info.from, info.to).trim().split(/\s+/u)[0].toLowerCase()
          const firstLine = state.doc.lineAt(ref.from).number + 1
          if (language === 'atlas-query') {
            queryFences ??= new Map(markdownQueries(state.doc.toString()).map(query => [query.firstLine, query]))
            const query = queryFences.get(firstLine)
            if (query) {
              queries.push({
                ...query,
                from: state.doc.lineAt(ref.from).from,
                to: state.doc.lineAt(ref.to).to,
              })
            }
            break
          }
          if (!/^(?:mermaid|plantuml|puml)$/u.test(language)) break
          // Use the same Markdown fence extraction as reading mode, including
          // indentation and container prefixes in nested quotes and lists.
          fences ??= new Map(markdownDiagrams(state.doc.toString()).map(diagram => [diagram.firstLine, diagram]))
          const diagram = fences.get(firstLine)
          if (diagram?.source.trim()) diagrams.push({
            from: state.doc.lineAt(ref.from).from, to: state.doc.lineAt(ref.to).to, ...diagram,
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
  return { tables, references, diagrams, queries }
}

function goTo(view: EditorView, from: number) {
  view.dispatch({ selection: { anchor: from } })
  view.focus()
}

class TableWidget extends WidgetType {
  constructor(readonly table: MarkdownTable) { super() }

  eq(other: TableWidget) {
    return this.table.from === other.table.from && this.table.to === other.table.to && this.table.source === other.table.source
  }

  toDOM(view: EditorView) {
    const doc = view.dom.ownerDocument
    const holder = doc.createElement('div')
    holder.className = 'live-table'
    tableTargets.set(holder, this.table)
    return holder
  }

  destroy(dom: HTMLElement) { tableTargets.delete(dom) }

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

function blockDecorations(state: EditorState, tables: MarkdownTable[], diagrams: LiveDiagram[], queries: LiveQuery[]): DecorationSet {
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
    const tableActive = selection.some(range => range.from <= table.to && range.to >= table.from &&
      !(range.empty && ((range.from === 0 && table.from === 0) || (range.to === state.doc.length && table.to === state.doc.length))))
    if ((properties?.closed && table.from < properties.to) || tableActive) continue
    ranges.push(Decoration.replace({
      widget: new TableWidget(table), block: true, inclusive: false,
    }).range(table.from, table.to))
  }
  for (const block of diagrams) {
    if ((properties?.closed && block.from < properties.to) || active(block.from, block.to)) continue
    ranges.push(Decoration.replace({
      widget: new DiagramWidget(block), block: true, inclusive: false,
    }).range(block.from, block.to))
  }
  for (const block of queries) {
    if ((properties?.closed && block.from < properties.to) || active(block.from, block.to)) continue
    ranges.push(Decoration.replace({
      widget: new QueryWidget(block), block: true, inclusive: false,
    }).range(block.from, block.to))
  }
  return Decoration.set(ranges, true)
}

function blocks(state: EditorState) {
  const data = readBlocks(state)
  return { ...data, decorations: blockDecorations(state, data.tables, data.diagrams, data.queries) }
}

export const liveBlocks = StateField.define({
  create: blocks,
  update(value, transaction) {
    if (syntaxTree(transaction.startState) !== syntaxTree(transaction.state) || transaction.docChanged) return blocks(transaction.state)
    if (transaction.selection) return { ...value, decorations: blockDecorations(transaction.state, value.tables, value.diagrams, value.queries) }
    return value
  },
  provide: field => EditorView.decorations.from(field, value => value.decorations),
})
