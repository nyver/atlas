export const defaultCommitTemplate = '{date} {time}'

function pad(value: number): string {
  return String(value).padStart(2, '0')
}

function baseName(value: string): string {
  const clean = value.replace(/\\/g, '/')
  const at = clean.lastIndexOf('/')
  return at < 0 ? clean : clean.slice(at + 1)
}

function renderDefault(at: Date): string {
  const date = `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}`
  const time = `${pad(at.getHours())}:${pad(at.getMinutes())}:${pad(at.getSeconds())}`
  return `${date} ${time}`
}

// formatCommitMessage mirrors the Go auto-commit template expansion so manual
// commit messages use the same date/time/file/path macros and escaping rules.
export function formatCommitMessage(template: string, at: Date = new Date(), path = ''): string {
  const source = template
  const fallback = () => renderDefault(at)
  if (!source.trim()) return fallback()
  const normalizedPath = path.replace(/\\/g, '/')
  let output = ''
  let rest = source
  while (rest.length > 0) {
    const atIndex = rest.search(/[{}]/)
    if (atIndex < 0) {
      output += rest
      break
    }
    output += rest.slice(0, atIndex)
    rest = rest.slice(atIndex)
    if (rest.startsWith('{{') || rest.startsWith('}}')) {
      output += rest[0]
      rest = rest.slice(2)
      continue
    }
    if (rest[0] !== '{') return fallback()
    const close = rest.indexOf('}')
    if (close < 0) return fallback()
    const macro = rest.slice(1, close)
    rest = rest.slice(close + 1)
    switch (macro) {
      case 'date':
        output += `${at.getFullYear()}-${pad(at.getMonth() + 1)}-${pad(at.getDate())}`
        break
      case 'time':
        output += `${pad(at.getHours())}:${pad(at.getMinutes())}:${pad(at.getSeconds())}`
        break
      case 'file':
        output += normalizedPath ? baseName(normalizedPath) : ''
        break
      case 'path':
        output += normalizedPath
        break
      default:
        return fallback()
    }
  }
  return output.trim() ? output : fallback()
}
