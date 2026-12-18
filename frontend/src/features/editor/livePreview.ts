import { Prec, type Extension } from '@codemirror/state'
import { markdown, markdownLanguage } from '@codemirror/lang-markdown'
import { syntaxTree } from '@codemirror/language'
import { Decoration, EditorView, ViewPlugin, keymap, type ViewUpdate } from '@codemirror/view'
import { readWikiLink } from '../preview/markdown'
import { liveBlocks, liveProperties } from './liveBlocks'
import { liveFormatting, liveLinkAt } from './liveFormatting'
import { resolveCodeLanguage } from './codeLanguages'

export const liveMarkdown = markdown({
  base: markdownLanguage,
  codeLanguages: resolveCodeLanguage,
  extensions: {
    defineNodes: ['AtlasWikiLink', 'AtlasWikiEmbed'],
    parseInline: [{
      name: 'AtlasWiki',
      before: 'Link',
      parse(cx, ch, pos) {
        const embed = ch === 33
        const start = pos + (embed ? 3 : 2)
        if ((ch !== 91 && !embed) || cx.slice(pos, start) !== (embed ? '![[' : '[[')) return -1
        const candidate = cx.slice(start, Math.min(cx.end, start + 2050))
        const end = candidate.indexOf(']]')
        if (end < 0 || !readWikiLink(candidate.slice(0, end))) return -1
        const to = start + end + 2
        return cx.addElement(cx.elt(embed ? 'AtlasWikiEmbed' : 'AtlasWikiLink', pos, to))
      },
    }],
  },
})

const formatting = ViewPlugin.fromClass(class {
  decorations

  constructor(view: EditorView) {
    this.decorations = this.read(view)
  }

  update(update: ViewUpdate) {
    if (update.docChanged || update.selectionSet || update.viewportChanged || syntaxTree(update.startState) !== syntaxTree(update.state)) {
      this.decorations = this.read(update.view)
    }
  }

  read(view: EditorView) {
    return Decoration.set(liveFormatting(view.state, view.visibleRanges), true)
  }
}, { decorations: plugin => plugin.decorations })

function followLink(view: EditorView, at: number) {
  const link = liveLinkAt(view.state, at)
  if (!link || view.composing) return false
  view.dom.dispatchEvent(new CustomEvent('atlas-live-link', { detail: link, bubbles: true }))
  return true
}

export const livePreview: Extension = [
  liveMarkdown, liveProperties, liveBlocks, formatting,
  EditorView.editorAttributes.of({ class: 'live-preview' }),
  Prec.high(EditorView.contentAttributes.of({ 'aria-label': 'Живой предпросмотр заметки' })),
  Prec.high(keymap.of([{ key: 'Ctrl-Enter', run: view => followLink(view, view.state.selection.main.head) }])),
  EditorView.domEventHandlers({
    mousedown(event, view) {
      if (!event.ctrlKey || event.button !== 0 || event.shiftKey || event.altKey || event.metaKey) return false
      const at = view.posAtCoords(event)
      return at != null && followLink(view, at)
    },
  }),
]
