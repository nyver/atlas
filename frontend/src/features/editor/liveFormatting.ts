import { syntaxTree } from '@codemirror/language'
import type { EditorState, Range } from '@codemirror/state'
import { Decoration, WidgetType } from '@codemirror/view'
import { isInternalLink, markdownLinkTarget, readWikiLink } from '../preview/markdown'
import { liveBlocks, liveProperties, referenceKey } from './liveBlocks'
import { codeLanguage } from './codeLanguages'

type SyntaxNode = ReturnType<typeof syntaxTree>['topNode']
export type LiveLink = { target: string; wiki: boolean }
type LinkRange = LiveLink & { from: number; to: number }
type VisibleRange = { from: number; to: number }

const inlineClasses: Record<string, string> = {
  Emphasis: 'live-emphasis', StrongEmphasis: 'live-strong', Strikethrough: 'live-strike', InlineCode: 'live-inline-code',
}
const hiddenMark = Decoration.replace({ inclusive: false })
const markNames = new Set(['EmphasisMark', 'StrikethroughMark', 'CodeMark'])

class Marker extends WidgetType {
  constructor(readonly text: string) { super() }

  eq(other: Marker) { return this.text === other.text }

  toDOM(view: import('@codemirror/view').EditorView) {
    const element = view.dom.ownerDocument.createElement('span')
    element.textContent = this.text
    return element
  }

  ignoreEvent() { return false }
}

class CodeLabel extends WidgetType {
  constructor(readonly label: string) { super() }

  eq(other: CodeLabel) { return this.label === other.label }

  toDOM(view: import('@codemirror/view').EditorView) {
    const label = view.dom.ownerDocument.createElement('span')
    label.className = 'live-code-language'
    label.textContent = this.label
    return label
  }

  ignoreEvent() { return false }
}

function linkRange(state: EditorState, node: SyntaxNode): LinkRange | undefined {
  if ((!node.parent || node.parent.name === 'Image') || node.to - node.from > 4096) return
  if (node.name === 'AtlasWikiLink') {
    const link = readWikiLink(state.sliceDoc(node.from + 2, node.to - 2))
    if (!link) return
    const contents = state.sliceDoc(node.from + 2, node.to - 2)
    const pipe = contents.indexOf('|')
    const offset = link.label ? pipe + 1 : 0
    const from = node.from + 2 + offset + contents.slice(offset).search(/\S/u)
    return { target: link.target, wiki: true, from, to: from + (link.label || link.target).length }
  }
  if (node.name !== 'Link' && node.name !== 'Autolink') return
  const marks = node.getChildren('LinkMark')
  if (marks.length < 2) return
  const from = marks[0].to
  const to = marks[1].from
  if (from >= to) return
  const url = node.getChild('URL')
  if (url) {
    const target = markdownLinkTarget(state.sliceDoc(url.from, url.to).replace(/^<(.*)>$/u, '$1'))
    return { target, wiki: false, from, to }
  }
  const reference = node.getChild('LinkLabel')
  const label = reference && reference.to - reference.from > 2
    ? state.sliceDoc(reference.from + 1, reference.to - 1) : state.sliceDoc(from, to)
  const target = state.field(liveBlocks, false)?.references.get(referenceKey(label))
  if (target !== undefined) return { target, wiki: false, from, to }
}

function insideProperties(state: EditorState, at: number) {
  const properties = state.field(liveProperties, false)
  return Boolean(properties?.closed && at <= properties.to)
}

export function liveLinkAt(state: EditorState, at: number): LiveLink | undefined {
  if (insideProperties(state, at)) return
  for (const side of [-1, 1] as const) {
    let node: SyntaxNode | null = syntaxTree(state).resolveInner(at, side)
    while (node) {
      const link = linkRange(state, node)
      if (link && isInternalLink(link.target)) return { target: link.target, wiki: link.wiki }
      if (node.name === 'Image' || node.name === 'AtlasWikiEmbed') break
      node = node.parent
    }
  }
}

export function liveFormatting(state: EditorState, visible: readonly VisibleRange[]): Range<Decoration>[] {
  const ranges: Range<Decoration>[] = []
  const lines = new Map<number, Set<string>>()
  const seen = new Set<string>()
  const active = state.selection.ranges.map(range => ({
    from: state.doc.lineAt(range.from).from,
    to: state.doc.lineAt(range.to).to,
  }))
  const editing = (from: number, to: number) => active.some(line => line.from <= to && line.to >= from)
  const hide = (from: number, to: number, replacement?: string) => {
    if (to <= from || editing(from, to)) return
    const decoration = replacement ? Decoration.replace({ widget: new Marker(replacement), inclusive: false }) : hiddenMark
    ranges.push(decoration.range(from, to))
  }
  const style = (from: number, to: number, className: string) => {
    if (from < to && !editing(from, to)) ranges.push(Decoration.mark({ class: className }).range(from, to))
  }
  const styleLines = (from: number, to: number, className: string) => {
    for (const range of visible) {
      if (range.from > to || range.to < from) continue
      const end = state.doc.lineAt(Math.min(to, range.to)).number
      for (let number = state.doc.lineAt(Math.max(from, range.from)).number; number <= end; number++) {
        const start = state.doc.line(number).from
        let classes = lines.get(start)
        if (!classes) lines.set(start, classes = new Set())
        classes.add(className)
      }
    }
  }
  const afterSpace = (at: number) => /^[ \t]$/u.test(state.sliceDoc(at, at + 1)) ? at + 1 : at

  for (const visibleRange of visible) {
    syntaxTree(state).iterate({
      from: visibleRange.from, to: visibleRange.to,
      enter(ref) {
        const { name, from, to, node } = ref
        if (name === 'Document') return
        if (insideProperties(state, from) && insideProperties(state, to)) return false
        if (name === 'Table' || name === 'Image' || name === 'AtlasWikiEmbed' ||
          name === 'HTMLBlock' || name === 'CommentBlock' || name === 'LinkReference') return false
        const key = name + ':' + from + ':' + to
        if (seen.has(key)) return
        seen.add(key)

        const level = /^(ATX|Setext)Heading([1-6])$/u.exec(name)
        if (level && state.doc.lineAt(from).length <= 4096) {
          styleLines(from, from, 'live-heading live-h' + level[2])
          for (const marker of node.getChildren('HeaderMark')) {
            hide(marker.from, marker.from === from ? afterSpace(marker.to) : marker.to)
          }
        } else if (inlineClasses[name] && to - from <= 4096) {
          style(from, to, inlineClasses[name])
          for (let child = node.firstChild; child; child = child.nextSibling) {
            if (markNames.has(child.name)) hide(child.from, child.to)
          }
        } else if (name === 'ListMark' && to - from === 1) {
          hide(from, to, '•')
        } else if (name === 'TaskMarker') {
          hide(from, to, /x/i.test(state.sliceDoc(from, to)) ? '☑' : '☐')
        } else if (name === 'Blockquote') {
          styleLines(from, to, 'live-quote')
          const firstLine = state.doc.lineAt(from)
          const opening = /^>[ \t]*\[!([a-z][\w-]{0,40})\]([+-])?[ \t]*/iu.exec(state.sliceDoc(from, Math.min(firstLine.to, from + 100)))
          if (opening) {
            const titleStart = from + opening[0].length
            styleLines(from, to, 'live-callout')
            styleLines(from, from, 'live-callout-title')
            // QuoteMark supplies the initial ">" replacement.
            const marker = from + opening[0].indexOf('[')
            hide(marker, titleStart, titleStart === firstLine.to ? opening[1] : undefined)
          }
        } else if (name === 'QuoteMark') {
          hide(from, afterSpace(to))
        } else if (name === 'FencedCode' || name === 'CodeBlock') {
          const info = node.getChild('CodeInfo')
          if (info && /^(?:mermaid|plantuml|puml)(?:\s|$)/iu.test(state.sliceDoc(info.from, info.to))) return false
          styleLines(from, to, 'live-code-block')
          const marks = node.getChildren('CodeMark')
          if (marks.length === 2 && !editing(from, to)) {
            const openingEnd = state.doc.lineAt(marks[0].to).to
            const { label } = codeLanguage(info ? state.sliceDoc(info.from, info.to) : '')
            if (label) {
              ranges.push(Decoration.replace({ widget: new CodeLabel(label), inclusive: false }).range(marks[0].from, openingEnd))
            } else hide(marks[0].from, openingEnd)
            hide(marks[1].from, marks[1].to)
          }
          return false
        } else if (name === 'Link' || name === 'AtlasWikiLink' || name === 'Autolink') {
          const link = linkRange(state, node)
          if (link && state.doc.lineAt(from).number === state.doc.lineAt(to).number) {
            const local = isInternalLink(link.target)
            style(link.from, link.to, local ? 'live-document-link' : 'live-external-reference')
            hide(from, link.from)
            hide(link.to, to)
          }
        }
      },
    })
  }
  for (const [from, classes] of lines) {
    const activeClasses = editing(from, from) ? [...classes].filter(className => className === 'live-code-block') : [...classes]
    if (activeClasses.length) ranges.push(Decoration.line({ class: activeClasses.join(' ') }).range(from))
  }
  return ranges
}
