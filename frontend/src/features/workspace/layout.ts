import { computed, reactive, ref, watch, type Ref } from 'vue'
import type { Document, Tab, Documents } from './documents'

export interface HistoryEntry {
  viewKey: string
  docKey: string
  fileId: string
  path: string
  mode: Tab['mode']
  cursor: number
  selectionAnchor: number
  previewScroll: number
  editorScroll: number
  fragment?: string
  line?: number
}

export interface Area {
  id: string
  viewKeys: string[]
  activeKey: string
  size: number
  history?: HistoryEntry[]
  historyIndex?: number
}

export interface TabGroup {
  id: string
  areaId: string
  name: string
  collapsed: boolean
}

export function createLayout(tabs: Ref<Tab[]>, error: Ref<string>, documentOf: Documents['documentOf'], recordHistory: (tab: Tab) => void) {
  const areas = reactive<Area[]>([{ id: 'main', viewKeys: [], activeKey: '', size: 1 }])
  const groups = reactive<Record<string, TabGroup>>({})
  const focusedAreaId = ref('main')
  const activeKey = ref('')
  const focusedArea = computed(() => areas.find(area => area.id === focusedAreaId.value) ?? areas[0])
  const current = computed(() => tabs.value.find(tab => tab.key === activeKey.value) ??
    tabs.value.find(tab => tab.key === focusedArea.value?.activeKey))
  function areaById(id: string): Area | undefined {
    return areas.find(area => area.id === id)
  }

  function ensureArea(id?: string): Area {
    const found = id ? areaById(id) : focusedArea.value
    if (found) return found
    const created: Area = { id: id || crypto.randomUUID(), viewKeys: [], activeKey: '', size: 1 }
    areas.push(created)
    return created
  }

  function addView(document: Document, options: { mode?: Tab['mode']; activate?: boolean; areaId?: string } = {}): Tab {
    const key = crypto.randomUUID()
    const documentProxy = document
    const area = ensureArea(options.areaId)
    const view = {
      key,
      docKey: documentProxy.key,
      areaId: area.id,
      mode: options.mode ?? 'read',
      previewScroll: 0,
      editorScroll: 0,
      cursor: documentProxy.state.selection.main.head,
      selectionAnchor: documentProxy.state.selection.main.anchor,
      pendingCell: undefined,
    } as Tab
    area.viewKeys.push(key)
    area.activeKey = key
    const fields: (keyof Tab)[] = [
      'path', 'fileId', 'base', 'editSeq', 'dirty', 'saving', 'missing', 'uncertain', 'external',
      'disk', 'error', 'draftError',
    ]
    for (const field of fields) {
      Object.defineProperty(view, field, {
        enumerable: true,
        configurable: true,
        get: () => documentProxy[field as keyof Document],
        set: (value: unknown) => { (documentProxy as unknown as Record<string, unknown>)[field] = value },
      })
    }
    tabs.value.push(view)
    if (options.activate !== false) {
      focusedAreaId.value = area.id
      activeKey.value = key
    }
    return tabs.value[tabs.value.length - 1]
  }

  function areaGroups(areaId: string): TabGroup[] {
    return Object.values(groups).filter(group => group.areaId === areaId)
  }

  function groupNameTaken(areaId: string, name: string, exceptId = ''): boolean {
    const key = name.trim().toLocaleLowerCase('ru-RU')
    return areaGroups(areaId).some(group => group.id !== exceptId &&
      group.name.toLocaleLowerCase('ru-RU') === key)
  }

  function createGroup(areaId: string, name: string): TabGroup | undefined {
    const area = areaById(areaId)
    const trimmed = name.trim()
    if (!area || !trimmed) {
      if (!trimmed) error.value = 'Укажите имя группы вкладок.'
      return undefined
    }
    if (trimmed.length > 80) {
      error.value = 'Имя группы вкладок слишком длинное.'
      return undefined
    }
    if (groupNameTaken(areaId, trimmed)) {
      error.value = 'Группа вкладок с таким именем уже существует.'
      return undefined
    }
    const group: TabGroup = { id: 'group-' + crypto.randomUUID(), areaId, name: trimmed, collapsed: false }
    groups[group.id] = group
    error.value = ''
    return group
  }

  function renameGroup(groupId: string, name: string): boolean {
    const group = groups[groupId]
    const trimmed = name.trim()
    if (!group) return false
    if (!trimmed || trimmed.length > 80) {
      error.value = 'Укажите имя группы вкладок.'
      return false
    }
    if (groupNameTaken(group.areaId, trimmed, groupId)) {
      error.value = 'Группа вкладок с таким именем уже существует.'
      return false
    }
    group.name = trimmed
    error.value = ''
    return true
  }

  function collapseGroup(groupId: string, collapsed: boolean) {
    const group = groups[groupId]
    if (!group) return
    group.collapsed = collapsed
    if (!collapsed) return
    const area = areaById(group.areaId)
    if (!area) return
    const active = tabs.value.find(view => view.key === area.activeKey)
    if (!active || active.groupId !== groupId) return
    const visible = area.viewKeys
      .map(key => tabs.value.find(view => view.key === key))
      .find(view => view && (!view.groupId || !groups[view.groupId]?.collapsed))
    if (visible) {
      area.activeKey = visible.key
      if (focusedAreaId.value === area.id) activeKey.value = visible.key
    }
  }

  function dissolveGroup(groupId: string) {
    const group = groups[groupId]
    if (!group) return
    for (const view of tabs.value) {
      if (view.groupId === groupId) view.groupId = undefined
    }
    delete groups[groupId]
  }

  function moveTabToGroup(viewKey: string, groupId?: string): boolean {
    const view = tabs.value.find(tab => tab.key === viewKey)
    if (!view) return false
    if (!groupId) {
      view.groupId = undefined
      return true
    }
    const group = groups[groupId]
    if (!group || group.areaId !== view.areaId) return false
    view.groupId = group.id
    return true
  }

  function moveTabBy(viewKey: string, delta: number): boolean {
    const view = tabs.value.find(tab => tab.key === viewKey)
    const area = view?.areaId ? areaById(view.areaId) : undefined
    if (!view || !area || !Number.isFinite(delta)) return false
    const from = area.viewKeys.indexOf(viewKey)
    if (from < 0) return false
    const to = Math.max(0, Math.min(area.viewKeys.length - 1, from + Math.trunc(delta)))
    if (to === from) return false
    area.viewKeys.splice(from, 1)
    area.viewKeys.splice(to, 0, viewKey)
    return true
  }

  function focusArea(areaId: string) {
    const area = areaById(areaId)
    if (!area) return
    focusedAreaId.value = area.id
    activeKey.value = area.activeKey && tabs.value.some(tab => tab.key === area.activeKey)
      ? area.activeKey
      : area.viewKeys.find(key => tabs.value.some(tab => tab.key === key)) ?? ''
  }

  function activateTab(tab: Tab) {
    const area = tab.areaId ? areaById(tab.areaId) : undefined
    if (area) {
      area.activeKey = tab.key
      focusedAreaId.value = area.id
    }
    activeKey.value = tab.key
    recordHistory(tab)
  }

  function openAreaWithView(source?: Tab, options: { mode?: Tab['mode']; activate?: boolean } = {}): Area {
    const area: Area = { id: crypto.randomUUID(), viewKeys: [], activeKey: '', size: 1 }
    areas.push(area)
    for (const existing of areas) existing.size = 1
    if (source) {
      const document = documentOf(source)
      if (document) addView(document, { mode: options.mode ?? source.mode, activate: options.activate !== false, areaId: area.id })
    } else {
      focusArea(area.id)
    }
    if (options.activate !== false) focusedAreaId.value = area.id
    return area
  }

  function closeArea(areaId: string): boolean {
    if (areas.length <= 1) return false
    const index = areas.findIndex(area => area.id === areaId)
    if (index < 0) return false
    const closing = areas[index]!
    const target = areas[index > 0 ? index - 1 : index + 1]
    if (!target) return false
    for (const key of closing.viewKeys) {
      const view = tabs.value.find(tab => tab.key === key)
      if (!view) continue
      target.viewKeys.push(key)
      view.areaId = target.id
      if (view.groupId) {
        const group = groups[view.groupId]
        if (group && group.areaId === closing.id) {
          const existing = areaGroups(target.id).find(candidate => candidate.name === group.name)
          if (existing) view.groupId = existing.id
          else group.areaId = target.id
        }
      }
      if (!target.activeKey) target.activeKey = key
    }
    for (const group of areaGroups(closing.id)) delete groups[group.id]
    areas.splice(index, 1)
    if (focusedAreaId.value === areaId) focusArea(target.id)
    else if (activeKey.value && !tabs.value.some(tab => tab.key === activeKey.value)) focusArea(target.id)
    return true
  }

  function moveTab(viewKey: string, targetAreaId: string, index?: number): boolean {
    const view = tabs.value.find(tab => tab.key === viewKey)
    const target = areaById(targetAreaId)
    if (!view || !target) return false
    const source = view.areaId ? areaById(view.areaId) : undefined
    if (source) {
      const position = source.viewKeys.indexOf(viewKey)
      if (position >= 0) source.viewKeys.splice(position, 1)
      if (source.activeKey === viewKey) source.activeKey = source.viewKeys[Math.max(0, position - 1)] ?? ''
      if (source.id === target.id) {
        const insert = Math.max(0, Math.min(index ?? target.viewKeys.length, target.viewKeys.length))
        target.viewKeys.splice(insert, 0, viewKey)
        target.activeKey = viewKey
        activateTab(view)
        return true
      }
      if (!source.viewKeys.length && areas.length > 1) {
        const areaIndex = areas.findIndex(area => area.id === source.id)
        if (areaIndex >= 0) areas.splice(areaIndex, 1)
      }
    }
    const insert = Math.max(0, Math.min(index ?? target.viewKeys.length, target.viewKeys.length))
    target.viewKeys.splice(insert, 0, viewKey)
    view.areaId = target.id
    if (view.groupId) {
      const group = groups[view.groupId]
      if (group) {
        const existing = areaGroups(target.id).find(candidate => candidate.name === group.name)
        const remaining = source ? source.viewKeys.some(key => tabs.value.find(tab => tab.key === key)?.groupId === group.id) : false
        if (existing) view.groupId = existing.id
        else if (!remaining) group.areaId = target.id
        else view.groupId = undefined
      } else {
        view.groupId = undefined
      }
    }
    target.activeKey = viewKey
    activateTab(view)
    return true
  }

  function resizeArea(areaId: string, size: number) {
    const area = areaById(areaId)
    if (!area) return
    area.size = Math.max(0.25, Math.min(4, Number.isFinite(size) ? size : 1))
  }

  watch(activeKey, key => {
    if (!key) return
    const view = tabs.value.find(tab => tab.key === key)
    if (!view) return
    const area = view.areaId ? areaById(view.areaId) : undefined
    if (area) {
      area.activeKey = key
      if (focusedAreaId.value !== area.id) focusedAreaId.value = area.id
    }
  }, { flush: 'sync' })

  watch(focusedAreaId, id => {
    const area = areaById(id)
    if (!area) return
    const key = area.activeKey && tabs.value.some(tab => tab.key === area.activeKey)
      ? area.activeKey
      : area.viewKeys.find(candidate => tabs.value.some(tab => tab.key === candidate)) ?? ''
    if (activeKey.value !== key) activeKey.value = key
  }, { flush: 'sync' })

  return {
    areas, groups, focusedAreaId, activeKey, focusedArea, current, areaById, addView, areaGroups, groupNameTaken,
    createGroup, renameGroup, collapseGroup, dissolveGroup, moveTabToGroup, moveTabBy, focusArea, activateTab,
    openAreaWithView, closeArea, moveTab, resizeArea,
  }
}
