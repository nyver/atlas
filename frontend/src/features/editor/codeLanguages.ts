import { cssLanguage } from '@codemirror/lang-css'
import { cppLanguage } from '@codemirror/lang-cpp'
import { goLanguage } from '@codemirror/lang-go'
import { htmlLanguage } from '@codemirror/lang-html'
import { javaLanguage } from '@codemirror/lang-java'
import { javascriptLanguage, typescriptLanguage } from '@codemirror/lang-javascript'
import { jsonLanguage } from '@codemirror/lang-json'
import { pythonLanguage } from '@codemirror/lang-python'
import { StandardSQL } from '@codemirror/lang-sql'
import { yamlLanguage } from '@codemirror/lang-yaml'
import { StreamLanguage, type Language } from '@codemirror/language'
import { shell } from '@codemirror/legacy-modes/mode/shell'

const languages = new Map<string, { label: string; language: Language }>()

function register(label: string, language: Language, ...aliases: string[]) {
  for (const alias of aliases) languages.set(alias, { label, language })
}

register('Java', javaLanguage, 'java')
register('JavaScript', javascriptLanguage, 'js', 'javascript')
register('TypeScript', typescriptLanguage, 'ts', 'typescript')
register('Python', pythonLanguage, 'py', 'python')
register('Go', goLanguage, 'go', 'golang')
register('SQL', StandardSQL.language, 'sql')
register('JSON', jsonLanguage, 'json')
register('YAML', yamlLanguage, 'yaml', 'yml')
register('HTML', htmlLanguage, 'html')
register('CSS', cssLanguage, 'css')
register('C', cppLanguage, 'c')
register('C++', cppLanguage, 'cpp', 'c++')
register('Bash', StreamLanguage.define(shell), 'bash', 'sh', 'shell')

export function codeLanguage(info: string) {
  const identifier = info.trim().split(/\s+/u)[0]
  const entry = languages.get(identifier.toLowerCase())
  return { label: entry?.label ?? identifier, language: entry?.language ?? null }
}

export function resolveCodeLanguage(info: string) {
  return codeLanguage(info).language
}
