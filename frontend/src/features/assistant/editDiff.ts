export interface DiffLine {
  kind: 'header' | 'hunk' | 'add' | 'del' | 'ctx'
  text: string
}

export function diffLines(diff: string): DiffLine[] {
  const lines: DiffLine[] = []
  for (const line of diff.split('\n')) {
    if (line === '') continue
    if (line.startsWith('--- ') || line.startsWith('+++ ')) lines.push({ kind: 'header', text: line })
    else if (line.startsWith('@@')) lines.push({ kind: 'hunk', text: line })
    else if (line.startsWith('+')) lines.push({ kind: 'add', text: line })
    else if (line.startsWith('-')) lines.push({ kind: 'del', text: line })
    else lines.push({ kind: 'ctx', text: line })
  }
  return lines
}
