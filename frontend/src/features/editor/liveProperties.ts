import type { Text } from '@codemirror/state'
import { isAlias, isMap, isPair, isScalar, isSeq, parseDocument, visit } from 'yaml'

const yamlLimit = 64 * 1024
type Property = { key: string; value: string }
type Properties = { to: number; entries: Property[]; issue?: string; closed?: boolean }

export function readLiveProperties(doc: Text): Properties | undefined {
  const first = doc.line(1)
  if (!/^---[ \t]*$/.test(first.text)) return

  const limit = Math.min(doc.length, first.to + yamlLimit + 6)
  const candidate = doc.sliceString(first.to, limit)
  const match = /\n---[ \t]*(?=\n|$)/.exec(candidate)
  const source = match ? candidate.slice(1, Math.max(1, match.index)) : ''
  if (!match || (match.index + match[0].length === candidate.length && limit < doc.length) ||
      new TextEncoder().encode(source).length + (source ? 1 : 0) > yamlLimit) {
    return { to: limit, entries: [], issue: 'Заголовок YAML не закрыт или превышает 64 КиБ.' }
  }
  const to = first.to + match.index + match[0].length
  const invalid = { to, entries: [], closed: true, issue: 'Ошибка или неподдерживаемая конструкция в заголовке YAML.' }
  let parsed
  try {
    parsed = parseDocument(source, { schema: 'core', merge: false, customTags: [] })
  } catch {
    return invalid
  }
  if (parsed.errors.length || parsed.warnings.length) return invalid
  if (!parsed.contents) return { to, entries: [], closed: true }
  if (!isMap(parsed.contents)) return invalid

  let unsupported = false
  visit(parsed, {
    Node(_key, node, path) {
      if (path.length > 16 || isAlias(node) || (node.tag && !node.tag.startsWith('tag:yaml.org,2002:'))) {
        unsupported = true
        return visit.BREAK
      }
    },
    Pair(_key, pair) {
      if (isScalar(pair.key) && pair.key.value === '<<') {
        unsupported = true
        return visit.BREAK
      }
    },
  })
  if (unsupported) return invalid

  const entries: Property[] = []
  for (const pair of parsed.contents.items) {
    if (!isPair(pair) || !isScalar(pair.key) || typeof pair.key.value !== 'string') continue
    const scalarText = (node: unknown) => isScalar(node) && node.value != null ? String(node.source ?? node.value) : ''
    const value = pair.value
    if (isSeq(value) && value.items.every(isScalar)) {
      entries.push({ key: pair.key.value, value: value.items.map(scalarText).join(', ') })
    } else if (isScalar(value) || value == null) {
      entries.push({ key: pair.key.value, value: scalarText(value) })
    } else {
      entries.push({ key: pair.key.value, value: 'См. YAML' })
    }
  }
  return { to, entries, closed: true }
}
