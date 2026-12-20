import { ref } from 'vue'
import { defineStore } from 'pinia'
import { bindings, BridgeError, call, explanation, type app } from '../../bridge'

function record(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null
}

function isSavedSearch(value: unknown): value is app.SavedSearchView {
  return record(value) && typeof value.id === 'string' && typeof value.name === 'string' &&
    typeof value.query === 'string' && typeof value.namesOnly === 'boolean' &&
    (value.exactTag === undefined || typeof value.exactTag === 'string') &&
    (value.scopePath === undefined || typeof value.scopePath === 'string') &&
    (value.scopeId === undefined || typeof value.scopeId === 'string') &&
    typeof value.scopeAvailable === 'boolean'
}

function isNavigationView(value: unknown): value is app.NavigationView {
  return record(value) && typeof value.revision === 'string' &&
    Array.isArray(value.searches) && value.searches.every(isSavedSearch) &&
    Array.isArray(value.favorites) && value.favorites.every(item => typeof item === 'string')
}

export interface SaveSearchPayload {
  id: string
  name: string
  query: string
  namesOnly: boolean
  exactTag: string
  scopeId: string
  scopePath: string
}

export const useNavigation = defineStore('navigation', () => {
  const sessionId = ref('')
  const revision = ref('')
  const searches = ref<app.SavedSearchView[]>([])
  const favorites = ref<string[]>([])
  const loaded = ref(false)
  const loading = ref(false)
  const error = ref('')
  let stamp = 0

  function clear() {
    stamp++
    sessionId.value = ''
    revision.value = ''
    searches.value = []
    favorites.value = []
    loaded.value = false
    loading.value = false
    error.value = ''
  }

  function bind(id: string) {
    if (sessionId.value === id) return
    clear()
    sessionId.value = id
    if (id) void load()
  }

  function apply(id: string, view: app.NavigationView) {
    if (sessionId.value !== id || !isNavigationView(view)) return
    revision.value = view.revision
    searches.value = view.searches
    favorites.value = view.favorites
    loaded.value = true
    error.value = ''
  }

  async function load(): Promise<void> {
    const id = sessionId.value
    if (!id) return
    const current = ++stamp
    loading.value = true
    error.value = ''
    try {
      const response: unknown = await call(() => bindings.NavigationSettings({ sessionId: id }))
      if (current !== stamp || sessionId.value !== id) return
      if (!isNavigationView(response)) {
        throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение вернуло неполные настройки поиска.', true)
      }
      apply(id, response)
    } catch (reason) {
      if (current !== stamp || sessionId.value !== id) return
      if (reason instanceof BridgeError && reason.code === 'BRIDGE_UNAVAILABLE' && !loaded.value) {
        searches.value = []
        favorites.value = []
        return
      }
      error.value = explanation(reason)
    } finally {
      if (current === stamp) loading.value = false
    }
  }

  async function recover(id: string): Promise<void> {
    try {
      const response: unknown = await call(() => bindings.NavigationSettings({ sessionId: id }))
      if (sessionId.value === id && isNavigationView(response)) apply(id, response)
    } catch {
      // Keep the original failure and user input visible; a retry remains possible.
    }
  }

  async function saveSearch(payload: SaveSearchPayload): Promise<void> {
    const id = sessionId.value
    if (!id) return
    try {
      const response: unknown = await call(() => bindings.SaveNamedSearch({
        sessionId: id, revision: revision.value, ...payload,
      }))
      if (sessionId.value !== id) return
      if (!isNavigationView(response)) {
        throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило сохранение поиска.', true)
      }
      apply(id, response)
    } catch (reason) {
      if (sessionId.value === id) {
        error.value = explanation(reason)
        if (reason instanceof BridgeError &&
          (reason.code === 'REVISION_CONFLICT' || reason.code === 'BRIDGE_UNAVAILABLE' || reason.code === 'SEARCH_NOT_FOUND')) {
          await recover(id)
        }
      }
      throw reason
    }
  }

  async function deleteSearch(searchId: string): Promise<void> {
    const id = sessionId.value
    if (!id) return
    try {
      const response: unknown = await call(() => bindings.DeleteNamedSearch({
        sessionId: id, revision: revision.value, id: searchId,
      }))
      if (sessionId.value !== id) return
      if (!isNavigationView(response)) {
        throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило удаление поиска.', true)
      }
      apply(id, response)
    } catch (reason) {
      if (sessionId.value === id) {
        error.value = explanation(reason)
        if (reason instanceof BridgeError &&
          (reason.code === 'REVISION_CONFLICT' || reason.code === 'BRIDGE_UNAVAILABLE' || reason.code === 'SEARCH_NOT_FOUND')) {
          await recover(id)
        }
      }
      throw reason
    }
  }

  async function setFavorite(target: { fileId?: string; path?: string }, favorite: boolean): Promise<void> {
    const id = sessionId.value
    if (!id) return
    try {
      const response: unknown = await call(() => bindings.SetFavorite({
        sessionId: id, revision: revision.value, fileId: target.fileId ?? '', path: target.path ?? '', favorite,
      }))
      if (sessionId.value !== id) return
      if (!isNavigationView(response)) {
        throw new BridgeError('BRIDGE_UNAVAILABLE', 'Приложение не подтвердило отметку избранного.', true)
      }
      apply(id, response)
    } catch (reason) {
      if (sessionId.value === id) {
        error.value = explanation(reason)
        if (reason instanceof BridgeError &&
          (reason.code === 'REVISION_CONFLICT' || reason.code === 'BRIDGE_UNAVAILABLE')) {
          await recover(id)
        }
      }
      throw reason
    }
  }

  function isFavorite(path: string): boolean {
    const key = path.toLowerCase()
    return favorites.value.some(item => item.toLowerCase() === key)
  }

  return {
    sessionId, revision, searches, favorites, loaded, loading, error,
    clear, bind, load, saveSearch, deleteSearch, setFavorite, isFavorite,
  }
})
