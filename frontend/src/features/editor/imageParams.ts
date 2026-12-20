export const IMAGE_MARKER_PREFIX = '<!--atlas-image '
export const MAX_IMAGE_WIDTH = 1200

export interface ImageParams {
  width?: number
  caption?: string
}

export interface ImageOccurrence {
  start: number
  end: number
  linkStart: number
  linkEnd: number
  markerStart: number
  markerEnd: number
  wiki: boolean
  linkRaw: string
  markerRaw: string
  targetRaw: string
  labelRaw: string
  legacyWikiWidth: boolean
  width: number
  caption: string
}

function isImageTarget(target: string): boolean {
  const value = target.split('#')[0].trim()
  if (!value || value.startsWith('/') || /^[a-z][a-z0-9+.-]*:/i.test(value)) return false
  return /\.(?:png|jpe?g|gif|webp|svg)$/i.test(value)
}

export function parseImageMarker(text: string, at: number): { width?: number; caption?: string; end: number } | undefined {
  if (!text.startsWith(IMAGE_MARKER_PREFIX, at)) return undefined
  const close = text.indexOf('-->', at + IMAGE_MARKER_PREFIX.length)
  if (close < 0) return undefined
  const raw = text.slice(at + IMAGE_MARKER_PREFIX.length, close)
  if (!raw || raw.includes('-->')) return undefined
  let parsed: unknown
  try {
    parsed = JSON.parse(raw)
  } catch {
    return undefined
  }
  if (typeof parsed !== 'object' || parsed === null || Array.isArray(parsed)) return undefined
  const record = parsed as Record<string, unknown>
  if (Object.keys(record).some(key => key !== 'width' && key !== 'caption')) return undefined
  let width: number | undefined
  let caption: string | undefined
  if (record.width !== undefined) {
    if (typeof record.width !== 'number' || !Number.isSafeInteger(record.width) ||
      record.width < 1 || record.width > MAX_IMAGE_WIDTH) return undefined
    width = record.width
  }
  if (record.caption !== undefined) {
    if (typeof record.caption !== 'string') return undefined
    caption = record.caption
  }
  return { width, caption, end: close + 3 }
}

function escapeMarkerJson(value: string) {
  return value.replace(/[<>\-&]/g, character => '\\u' + character.charCodeAt(0).toString(16).padStart(4, '0'))
}

export function encodeImageMarker(params: ImageParams): string {
  const width = params.width && params.width > 0 ? params.width : undefined
  const caption = params.caption ?? ''
  if (!width && !caption) return ''
  const parts: string[] = []
  if (width) parts.push('"width":' + width)
  if (caption) parts.push('"caption":' + escapeMarkerJson(JSON.stringify(caption)))
  return IMAGE_MARKER_PREFIX + '{' + parts.join(',') + '}-->'
}

function escaped(text: string, at: number) {
  let slashes = 0
  for (let index = at - 1; index >= 0 && text[index] === '\\'; index--) slashes++
  return slashes % 2 === 1
}

function scanLine(line: string, offset: number, output: ImageOccurrence[]) {
  let index = 0
  while (index < line.length) {
    const character = line[index]
    if (character === '`') {
      let run = 0
      while (line[index + run] === '`') run++
      const close = line.indexOf('`'.repeat(run), index + run)
      index = close >= 0 ? close + run : line.length
      continue
    }
    if (line.startsWith('<!--', index)) {
      const close = line.indexOf('-->', index + 4)
      index = close >= 0 ? close + 3 : line.length
      continue
    }
    if (line.startsWith('![[', index) && !escaped(line, index)) {
      const close = line.indexOf(']]', index + 3)
      if (close > index + 3 && close - (index + 3) <= 2048) {
        const content = line.slice(index + 3, close)
        if (!content.includes('\n') && !content.includes('[') && !content.includes(']')) {
          const pipe = content.indexOf('|')
          const targetRaw = pipe >= 0 ? content.slice(0, pipe) : content
          const labelRaw = pipe >= 0 ? content.slice(pipe + 1) : ''
          const target = targetRaw.trim()
          if (target && isImageTarget(target)) {
            const linkStart = offset + index
            const linkEnd = offset + close + 2
            const marker = parseImageMarker(line, close + 2)
            const label = labelRaw.trim()
            const legacy = /^[1-9][0-9]{0,3}$/.test(label) && Number(label) <= MAX_IMAGE_WIDTH
            const width = marker?.width ?? (legacy ? Number(label) : 0)
            const markerEnd = marker ? offset + marker.end : linkEnd
            output.push({
              start: linkStart, end: markerEnd, linkStart, linkEnd,
              markerStart: marker ? linkEnd : -1, markerEnd: marker ? offset + marker.end : -1,
              wiki: true, linkRaw: line.slice(index, close + 2), markerRaw: marker ? line.slice(close + 2, marker.end) : '',
              targetRaw, labelRaw,
              legacyWikiWidth: legacy, width: width || 0, caption: marker?.caption ?? '',
            })
            index = marker ? marker.end : close + 2
            continue
          }
        }
      }
    }
    if (line.startsWith('![', index) && !escaped(line, index)) {
      const labelEnd = findBracketEnd(line, index + 2)
      if (labelEnd > 0 && line[labelEnd + 1] === '(') {
        const destinationEnd = findDestinationEnd(line, labelEnd + 2)
        if (destinationEnd > 0) {
          const inner = line.slice(labelEnd + 2, destinationEnd).trim()
          const targetRaw = inner.startsWith('<') && inner.endsWith('>') ? inner.slice(1, -1) : inner.split(/\s+/u)[0] ?? ''
          const labelRaw = line.slice(index + 2, labelEnd)
          if (isImageTarget(targetRaw)) {
            const linkStart = offset + index
            const linkEnd = offset + destinationEnd + 1
            const marker = parseImageMarker(line, destinationEnd + 1)
            const markerEnd = marker ? offset + marker.end : linkEnd
            output.push({
              start: linkStart, end: markerEnd, linkStart, linkEnd,
              markerStart: marker ? linkEnd : -1, markerEnd: marker ? offset + marker.end : -1,
              wiki: false, linkRaw: line.slice(index, destinationEnd + 1),
              markerRaw: marker ? line.slice(destinationEnd + 1, marker.end) : '', targetRaw,
              labelRaw, legacyWikiWidth: false, width: marker?.width ?? 0, caption: marker?.caption ?? '',
            })
            index = marker ? marker.end : destinationEnd + 1
            continue
          }
        }
      }
    }
    index++
  }
}

function findBracketEnd(line: string, from: number): number {
  for (let index = from; index < line.length; index++) {
    if (line[index] === '\\') {
      index++
      continue
    }
    if (line[index] === ']') return index
    if (line[index] === '[' || line[index] === '\n') return -1
  }
  return -1
}

function findDestinationEnd(line: string, from: number): number {
  let depth = 0
  let angle = false
  let quote = ''
  for (let index = from; index < line.length; index++) {
    const character = line[index]
    if (character === '\\') {
      index++
      continue
    }
    if (quote) {
      if (character === quote) quote = ''
      continue
    }
    if (angle) {
      if (character === '>') angle = false
      continue
    }
    if (character === '<' && depth === 0) {
      angle = true
      continue
    }
    if (character === '"' || character === "'") {
      quote = character
      continue
    }
    if (character === '(') depth++
    else if (character === ')') {
      if (depth === 0) return index
      depth--
    }
  }
  return -1
}

export function scanImageOccurrences(text: string): ImageOccurrence[] {
  const output: ImageOccurrence[] = []
  const lines = text.split('\n')
  let offset = 0
  let fenceCharacter = ''
  let fenceLength = 0
  for (const rawLine of lines) {
    const line = rawLine.endsWith('\r') ? rawLine.slice(0, -1) : rawLine
    const fence = line.match(/^ {0,3}(`{3,}|~{3,})/)
    if (fence) {
      const marker = fence[1]
      if (!fenceCharacter) {
        fenceCharacter = marker[0]
        fenceLength = marker.length
      } else if (marker[0] === fenceCharacter && marker.length >= fenceLength && line.trim() === marker) {
        fenceCharacter = ''
        fenceLength = 0
      }
      offset += rawLine.length + 1
      continue
    }
    if (!fenceCharacter) scanLine(line, offset, output)
    offset += rawLine.length + 1
  }
  return output
}

export function occurrenceAt(text: string, from: number, to = from): ImageOccurrence | undefined {
  const start = Math.min(from, to)
  const end = Math.max(from, to)
  const occurrences = scanImageOccurrences(text)
  return occurrences.find(occurrence => (start >= occurrence.start && start <= occurrence.end) ||
    (end > occurrence.start && start < occurrence.end) ||
    (start <= occurrence.linkStart && end >= occurrence.linkEnd)) ??
    occurrences.find(occurrence => occurrence.start >= start && occurrence.end <= end)
}

export function normalizeImageParams(params: ImageParams): { width: number; caption: string } {
  const width = params.width === undefined || params.width === 0 ? 0 : params.width
  if (width !== 0 && (!Number.isSafeInteger(width) || width < 1 || width > MAX_IMAGE_WIDTH)) {
    throw new Error('Ширина должна быть целым числом от 1 до 1200.')
  }
  return { width, caption: params.caption ?? '' }
}

export function formatImageOccurrence(occurrence: ImageOccurrence, params: ImageParams): string {
  const normalized = normalizeImageParams(params)
  let link = occurrence.linkRaw
  if (occurrence.wiki && occurrence.legacyWikiWidth) {
    const inner = link.slice(3, -2)
    const pipe = inner.indexOf('|')
    const target = pipe >= 0 ? inner.slice(0, pipe) : inner
    link = normalized.width ? '![[' + target + '|' + normalized.width + ']]' : '![[' + target + ']]'
  }
  const markerWidth = occurrence.wiki && occurrence.legacyWikiWidth ? undefined : normalized.width || undefined
  const marker = encodeImageMarker({ width: markerWidth, caption: normalized.caption })
  return link + marker
}

export function applyImageParams(text: string, occurrence: ImageOccurrence, params: ImageParams): {
  start: number; end: number; replacement: string
} {
  if (occurrence.start < 0 || occurrence.end > text.length ||
    occurrence.linkStart < 0 || occurrence.linkEnd > text.length ||
    text.slice(occurrence.linkStart, occurrence.linkEnd) !== occurrence.linkRaw) {
    throw new Error('Исходная вставка изображения изменилась. Закройте форму и повторите выбор.')
  }
  if (text.slice(occurrence.start, occurrence.end) !== occurrence.linkRaw + occurrence.markerRaw) {
    throw new Error('Исходная вставка изображения изменилась. Закройте форму и повторите выбор.')
  }
  const replacement = formatImageOccurrence(occurrence, params)
  return { start: occurrence.start, end: occurrence.end, replacement }
}
