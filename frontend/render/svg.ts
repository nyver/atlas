const ns = 'http://www.w3.org/2000/svg'
const elements = new Set(`svg g defs symbol use clipPath mask marker pattern linearGradient radialGradient stop
  path rect circle ellipse line polyline polygon text tspan title desc`.split(/\s+/))
const attributes = new Set(`id class style viewBox preserveAspectRatio x y dx dy width height cx cy r rx ry fx fy fr x1 x2 y1 y2
  d points transform gradientUnits gradientTransform spreadMethod offset patternUnits patternContentUnits patternTransform
  markerWidth markerHeight markerUnits refX refY orient maskUnits maskContentUnits clipPathUnits textLength lengthAdjust href
  role aria-label aria-labelledby aria-describedby`.split(/\s+/))
const properties = new Set(`color fill fill-opacity fill-rule stroke stroke-opacity stroke-width stroke-linecap stroke-linejoin
  stroke-dasharray stroke-dashoffset stroke-miterlimit opacity stop-color stop-opacity clip-path clip-rule mask marker-start marker-mid
  marker-end font-family font-size font-style font-weight text-anchor dominant-baseline alignment-baseline letter-spacing
  paint-order shape-rendering display visibility vector-effect`.split(/\s+/))
const local = /^#[\w:.-]+$/u
const localUrl = /^url\((?:"|')?#[\w:.-]+(?:"|')?\)$/iu
const literal = /^[\w\s,%#.+()/-]+$/u
const dimension = /^([+-]?(?:\d+(?:\.\d*)?|\.\d+)(?:e[+-]?\d+)?)(px|cm|mm|q|in|pt|pc)?$/iu
const pixels: Record<string, number> = { px: 1, in: 96, cm: 96 / 2.54, mm: 96 / 25.4, q: 96 / 101.6, pt: 96 / 72, pc: 16 }

export class SvgFailure extends Error {
  constructor(readonly code: 'svg' | 'limit') { super(code) }
}

function safeValue(raw: string): boolean {
  const value = raw.trim()
  return localUrl.test(value) || (literal.test(value) && !/\b(?:url|var|attr|image|expression)\s*\(/iu.test(value))
}

function cssDeclarations(style: CSSStyleDeclaration): string {
  return Array.from(style).filter(name => properties.has(name) && safeValue(style.getPropertyValue(name)))
    .map(name => `${name}:${style.getPropertyValue(name)}`).join(';')
}

function cleanStyles(css: string): string {
  const sheet = new CSSStyleSheet()
  sheet.replaceSync(css)
  return Array.from(sheet.cssRules).filter((rule): rule is CSSStyleRule => rule instanceof CSSStyleRule)
    .map(rule => `${rule.selectorText}{${cssDeclarations(rule.style)}}`).join('\n')
}

function geometry(root: Element, scale: number) {
  const box = root.getAttribute('viewBox')?.trim().split(/[\s,]+/u).map(Number)
  const w = root.getAttribute('width')?.trim().match(dimension)
  const h = root.getAttribute('height')?.trim().match(dimension)
  const width = Math.ceil((w ? Number(w[1]) * pixels[w[2]?.toLowerCase() ?? 'px'] : (box?.[2] ?? 300)) * scale)
  const height = Math.ceil((h ? Number(h[1]) * pixels[h[2]?.toLowerCase() ?? 'px'] : (box?.[3] ?? 150)) * scale)
  if (!Number.isSafeInteger(width) || !Number.isSafeInteger(height) || width < 1 || height < 1 ||
    width > 8192 || height > 8192 || width * height > 16_000_000) throw new SvgFailure('limit')
  return { width, height }
}

export async function rasterize(source: string, scale: number): Promise<string> {
  if (/<\s*!\s*(?:DOCTYPE|ENTITY)/iu.test(source)) throw new SvgFailure('svg')
  const root = new DOMParser().parseFromString(source, 'image/svg+xml').documentElement
  if (root.namespaceURI !== ns || root.localName !== 'svg' || root.querySelector('parsererror')) throw new SvgFailure('svg')
  const { width, height } = geometry(root, scale)
  const nodes = [root, ...root.querySelectorAll('*')]
  if (nodes.length > 12000) throw new SvgFailure('limit')
  const scratch = document.createElement('span')
  for (const element of nodes) {
    if (element.namespaceURI === ns && element.localName === 'style') {
      element.textContent = cleanStyles(element.textContent ?? '')
      for (const attr of Array.from(element.attributes)) element.removeAttributeNode(attr)
      continue
    }
    if (element.namespaceURI !== ns || !elements.has(element.localName)) {
      element.remove()
      continue
    }
    for (const attr of Array.from(element.attributes)) {
      const { name, value } = attr
      if (name === 'style') {
        scratch.style.cssText = value
        attr.value = cssDeclarations(scratch.style)
      } else if (name === 'href' || name === 'xlink:href') {
        if (!local.test(value)) element.removeAttributeNode(attr)
      } else if (!attributes.has(name) && !(properties.has(name) && safeValue(value))) {
        element.removeAttributeNode(attr)
      }
    }
  }
  if (!root.hasAttribute('viewBox') && scale !== 1) root.setAttribute('viewBox', `0 0 ${width / scale} ${height / scale}`)
  root.setAttribute('width', String(width))
  root.setAttribute('height', String(height))
  const url = URL.createObjectURL(new Blob([new XMLSerializer().serializeToString(root)], { type: 'image/svg+xml' }))
  try {
    const image = new Image()
    image.src = url
    await image.decode()
    const canvas = document.createElement('canvas')
    canvas.width = width
    canvas.height = height
    const context = canvas.getContext('2d')
    if (!context) throw new SvgFailure('svg')
    context.drawImage(image, 0, 0, width, height)
    const png = canvas.toDataURL('image/png').split(',')[1]
    if (!png || png.length > Math.ceil((16 << 20) / 3) * 4) throw new SvgFailure('limit')
    return png
  } finally {
    URL.revokeObjectURL(url)
  }
}
