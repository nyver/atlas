export type DiffFileStatus = 'added' | 'modified' | 'deleted' | 'renamed' | 'copied'

export interface DiffLine {
  kind: 'add' | 'del' | 'context' | 'meta'
  oldLine: number | null
  newLine: number | null
  text: string
}

export interface DiffHunk {
  header: string
  oldStart: number
  oldCount: number
  newStart: number
  newCount: number
  lines: DiffLine[]
}

export interface DiffFile {
  key: string
  path: string
  oldPath: string
  status: DiffFileStatus
  similarity: number | null
  additions: number
  deletions: number
  binary: boolean
  hunks: DiffHunk[]
}

export interface ParsedDiff {
  files: DiffFile[]
  raw: boolean
}

function stripPrefix(value: string, prefix: string): string {
  return value.startsWith(prefix) ? value.slice(prefix.length) : value
}

function parseGitPath(raw: string, prefix: 'a/' | 'b/' | ''): string {
  let value = raw.trim()
  if (value === '/dev/null') return ''
  if (value.startsWith('"') && value.endsWith('"')) {
    try {
      value = JSON.parse(value) as string
    } catch {
      // Keep the raw quoted value as a fallback path.
    }
  }
  value = value.replace(/\\/g, '/')
  if (prefix) value = stripPrefix(value, prefix)
  return value
}

function parseDiffGitPaths(rest: string): { oldPath: string; path: string } {
  if (rest.startsWith('a/')) {
    const separator = rest.indexOf(' b/')
    if (separator >= 0) {
      return {
        oldPath: parseGitPath(rest.slice(0, separator), 'a/'),
        path: parseGitPath(rest.slice(separator + 1), 'b/'),
      }
    }
  }
  const fields = rest.split(' ')
  if (fields.length >= 2) {
    return {
      oldPath: parseGitPath(fields[0] ?? '', 'a/'),
      path: parseGitPath(fields.slice(1).join(' '), 'b/'),
    }
  }
  return { oldPath: rest, path: rest }
}

function parseHunkHeader(line: string): { oldStart: number; oldCount: number; newStart: number; newCount: number } | null {
  const match = /^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@/.exec(line)
  if (!match) return null
  const oldStart = Number(match[1])
  const oldCount = match[2] === undefined ? 1 : Number(match[2])
  const newStart = Number(match[3])
  const newCount = match[4] === undefined ? 1 : Number(match[4])
  return { oldStart, oldCount, newStart, newCount }
}

export function parseUnifiedDiff(input: string): ParsedDiff {
  const normalized = input.replace(/\r\n/g, '\n')
  if (!normalized.split('\n').some(line => line.startsWith('diff --git '))) {
    return { files: [], raw: true }
  }
  const lines = normalized.split('\n')
  const files: DiffFile[] = []
  let file: DiffFile | null = null
  let hunk: DiffHunk | null = null
  let oldLine = 0
  let newLine = 0

  const finishFile = () => {
    if (!file) return
    if (file.path === '' && file.oldPath !== '') file.path = file.oldPath
    if (file.oldPath === '' && file.path !== '') file.oldPath = file.path
    files.push(file)
    file = null
    hunk = null
  }

  for (let index = 0; index < lines.length; index++) {
    const line = lines[index] ?? ''
    if (line.startsWith('diff --git ')) {
      finishFile()
      const paths = parseDiffGitPaths(line.slice('diff --git '.length))
      file = {
        key: String(files.length),
        path: paths.path,
        oldPath: paths.oldPath,
        status: 'modified',
        similarity: null,
        additions: 0,
        deletions: 0,
        binary: false,
        hunks: [],
      }
      continue
    }
    if (!file) continue
    if (hunk) {
      if (line.startsWith('@@')) {
        const header = parseHunkHeader(line)
        if (header) {
          hunk = { header: line, ...header, lines: [] }
          file.hunks.push(hunk)
          oldLine = header.oldStart
          newLine = header.newStart
          continue
        }
      }
      if (line.startsWith('+') || line.startsWith('-') || line.startsWith(' ') || line.startsWith('\\')) {
        if (line.startsWith('+')) {
          hunk.lines.push({ kind: 'add', oldLine: null, newLine, text: line.slice(1) })
          newLine++
          file.additions++
        } else if (line.startsWith('-')) {
          hunk.lines.push({ kind: 'del', oldLine, newLine: null, text: line.slice(1) })
          oldLine++
          file.deletions++
        } else if (line.startsWith(' ')) {
          hunk.lines.push({ kind: 'context', oldLine, newLine, text: line.slice(1) })
          oldLine++
          newLine++
        } else {
          hunk.lines.push({ kind: 'meta', oldLine: null, newLine: null, text: line })
        }
        continue
      }
      if (line === '') {
        hunk = null
        continue
      }
      // A non-hunk line ends the current hunk and may be another file header.
      hunk = null
    }
    if (line.startsWith('new file mode ')) {
      file.status = 'added'
      continue
    }
    if (line.startsWith('deleted file mode ')) {
      file.status = 'deleted'
      continue
    }
    if (line.startsWith('similarity index ')) {
      const value = Number.parseInt(line.slice('similarity index '.length), 10)
      if (Number.isFinite(value)) file.similarity = value
      continue
    }
    if (line.startsWith('rename from ')) {
      file.status = 'renamed'
      file.oldPath = parseGitPath(line.slice('rename from '.length), '')
      continue
    }
    if (line.startsWith('rename to ')) {
      file.status = 'renamed'
      file.path = parseGitPath(line.slice('rename to '.length), '')
      continue
    }
    if (line.startsWith('copy from ')) {
      file.status = 'copied'
      file.oldPath = parseGitPath(line.slice('copy from '.length), '')
      continue
    }
    if (line.startsWith('copy to ')) {
      file.status = 'copied'
      file.path = parseGitPath(line.slice('copy to '.length), '')
      continue
    }
    if (line.startsWith('--- ')) {
      const oldPath = parseGitPath(line.slice('--- '.length), 'a/')
      if (oldPath === '') file.status = 'added'
      else file.oldPath = oldPath
      continue
    }
    if (line.startsWith('+++ ')) {
      const newPath = parseGitPath(line.slice('+++ '.length), 'b/')
      if (newPath === '') file.status = 'deleted'
      else file.path = newPath
      continue
    }
    if ((line.startsWith('Binary files ') && line.endsWith(' differ')) || line === 'GIT binary patch') {
      file.binary = true
      continue
    }
    if (line.startsWith('@@')) {
      const header = parseHunkHeader(line)
      if (header) {
        hunk = { header: line, ...header, lines: [] }
        file.hunks.push(hunk)
        oldLine = header.oldStart
        newLine = header.newStart
      }
    }
  }
  finishFile()
  if (files.length === 0) return { files: [], raw: true }
  files.forEach((entry, index) => { entry.key = `${index}:${entry.oldPath}->${entry.path}` })
  return { files, raw: false }
}
