import { describe, expect, it } from 'vitest'
import { APP_COMMANDS } from '../src/features/commands/catalog'
import {
  DIRECT_TOP_COMMANDS, DOCUMENT_MARKDOWN_ONLY_COMMANDS, DOCUMENT_MENU_SECTIONS, INSERT_MENU_COMMANDS,
  INSERT_MENU_SECTIONS, MODE_COMMANDS, OVERVIEW_MENU_SECTIONS, PROJECT_COMPACT_WORKSPACE_COMMANDS,
  allMenuSectionCommands, documentMenuSections, projectMenuSections, type MenuSectionDefinition,
} from '../src/features/commands/menus'

const knownIds = new Set(APP_COMMANDS.map(command => command.id))

function expectUnique(ids: readonly string[]) {
  expect(new Set(ids).size).toBe(ids.length)
}

function visibleCommands(options: { compactTopbar: boolean; compactDocument: boolean }) {
  const topDirect = [
    'app.palette', 'search.search', 'assistant.toggle',
    ...(options.compactTopbar ? [] : PROJECT_COMPACT_WORKSPACE_COMMANDS),
  ]
  const project = allMenuSectionCommands(projectMenuSections(options.compactTopbar))
  const overview = allMenuSectionCommands(OVERVIEW_MENU_SECTIONS)
  const insert = options.compactDocument ? [] : allMenuSectionCommands(INSERT_MENU_SECTIONS)
  const document = allMenuSectionCommands(documentMenuSections(options.compactDocument))
  const groups = {
    topDirect, project, overview, insert, document,
    modes: [...MODE_COMMANDS],
    save: ['document.save'],
  }
  return {
    ...groups,
    all: Object.values(groups).flat(),
  }
}

describe('Группы меню панелей', () => {
  it('ссылаются только на известные команды и не дублируют пункты', () => {
    const variants: [string, MenuSectionDefinition[]][] = [
      ['project', projectMenuSections(false)],
      ['project-compact', projectMenuSections(true)],
      ['overview', [...OVERVIEW_MENU_SECTIONS]],
      ['insert', [...INSERT_MENU_SECTIONS]],
      ['document', documentMenuSections(false)],
      ['document-compact', documentMenuSections(true)],
    ]
    for (const [name, sections] of variants) {
      const ids = allMenuSectionCommands(sections)
      expect(ids.length, name).toBeGreaterThan(0)
      expect(ids.filter(id => !knownIds.has(id)), name).toEqual([])
      expectUnique(ids)
    }
  })

  it('проверяет отсутствие дублирующихся видимых пунктов в каждом варианте панелей', () => {
    const wide = visibleCommands({ compactTopbar: false, compactDocument: false })
    const compact = visibleCommands({ compactTopbar: true, compactDocument: true })
    expectUnique(wide.all)
    expectUnique(compact.all)
    expect(wide.project).not.toContain('explorer.toggle')
    expect(wide.project).not.toContain('git.toggle')
    expect(compact.project).toEqual(expect.arrayContaining([...PROJECT_COMPACT_WORKSPACE_COMMANDS]))
    expect(wide.document).not.toEqual(expect.arrayContaining(['document.insertImage']))
    expect(compact.document).toEqual(expect.arrayContaining([...INSERT_MENU_COMMANDS]))
    expect(compact.insert).toEqual([])
  })

  it('сохраняет полный набор действий при уплотнении', () => {
    const wide = visibleCommands({ compactTopbar: false, compactDocument: false })
    const compact = visibleCommands({ compactTopbar: true, compactDocument: true })
    expect(new Set(compact.all)).toEqual(new Set(wide.all))
    const required = [
      ...DIRECT_TOP_COMMANDS,
      'template.open', 'daily.open', 'capture.open', 'workspaceSets.open', 'bookmarks.open',
      'attachments.toggle', 'refactor.commands', 'export.site', 'recovery.toggle',
      'autosave.settings', 'notes.settings', 'privacy.settings', 'attachment.settings', 'renderer.settings',
      'vault.choose', 'vault.close',
      'overview.graph', 'overview.tags', 'overview.collections', 'overview.problems',
      ...INSERT_MENU_COMMANDS,
      'document.noteLinks', 'document.noteGraph', 'document.favoriteToggle', 'assistant.askSelection',
      'writing.open', 'history.open', 'export.note', 'area.openBeside', 'document.openWindow', 'zen.toggle',
      ...MODE_COMMANDS, 'document.save',
    ]
    for (const id of required) {
      expect(wide.all, id).toContain(id)
      expect(compact.all, id).toContain(id)
    }
    expect(compact.all).toEqual(expect.arrayContaining([...PROJECT_COMPACT_WORKSPACE_COMMANDS]))
    expect([...DOCUMENT_MARKDOWN_ONLY_COMMANDS, ...DOCUMENT_MENU_SECTIONS.flatMap(section => [...section.commands])])
      .toContain('document.noteLinks')
  })
})
