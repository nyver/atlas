export type VisualEngine = 'image' | 'svg' | 'mermaid' | 'plantuml'
export type DiagramEngine = 'mermaid' | 'plantuml'

export function isMarkdown(path: string) {
  return /\.m(?:d|arkdown)$/i.test(path)
}

export function visualEngine(path: string): VisualEngine | undefined {
  if (/\.svg$/i.test(path)) return 'svg'
  if (/\.(?:png|jpe?g|gif|webp)$/i.test(path)) return 'image'
  if (/\.(?:mmd|mermaid)$/i.test(path)) return 'mermaid'
  if (/\.(?:puml|plantuml)$/i.test(path)) return 'plantuml'
}

export function diagramEngine(path: string): DiagramEngine | undefined {
  const engine = visualEngine(path)
  return engine === 'mermaid' || engine === 'plantuml' ? engine : undefined
}
