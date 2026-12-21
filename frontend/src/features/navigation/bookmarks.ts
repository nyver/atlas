import { ref } from 'vue'
import { defineStore } from 'pinia'
import { bindings, call, explanation, type app, type vault } from '../../bridge'

export const useBookmarks = defineStore('bookmarks', () => {
  const sessionId = ref('')
  const empty = () => ({ revision: '', bookmarks: [] }) as unknown as vault.BookmarkCatalog
  const catalog = ref<vault.BookmarkCatalog>(empty())
  const loading = ref(false)
  const error = ref('')

  function reset() {
    sessionId.value = ''
    catalog.value = empty()
    loading.value = false
    error.value = ''
  }

  async function bind(id: string) {
    sessionId.value = id
    catalog.value = empty()
    error.value = ''
    if (!id) return
    await load()
  }

  async function load() {
    const id = sessionId.value
    if (!id) return
    loading.value = true
    error.value = ''
    try {
      const result = await call(() => bindings.Bookmarks({ sessionId: id }))
      if (sessionId.value !== id) return
      catalog.value = result ?? empty()
    } catch (reason) {
      if (sessionId.value === id) error.value = explanation(reason)
    } finally {
      if (sessionId.value === id) loading.value = false
    }
  }

  async function add(fileId: string, kind: 'line' | 'heading', line: number): Promise<boolean> {
    const id = sessionId.value
    if (!id) return false
    error.value = ''
    try {
      const result = await call(() => bindings.AddBookmark({
        sessionId: id, fileId, kind, line, expectedRevision: catalog.value.revision,
      } as unknown as app.BookmarkAddRequest))
      if (sessionId.value !== id) return false
      catalog.value = result
      return true
    } catch (reason) {
      if (sessionId.value === id) error.value = explanation(reason)
      return false
    }
  }

  async function remove(bookmarkId: string): Promise<boolean> {
    const id = sessionId.value
    if (!id) return false
    error.value = ''
    try {
      const result = await call(() => bindings.RemoveBookmark({
        sessionId: id, id: bookmarkId, expectedRevision: catalog.value.revision,
      } as unknown as app.BookmarkRemoveRequest))
      if (sessionId.value !== id) return false
      catalog.value = result
      return true
    } catch (reason) {
      if (sessionId.value === id) error.value = explanation(reason)
      return false
    }
  }

  async function rebind(bookmarkId: string, fileId: string, kind: 'line' | 'heading', line: number): Promise<boolean> {
    const id = sessionId.value
    if (!id) return false
    error.value = ''
    try {
      const result = await call(() => bindings.RebindBookmark({
        sessionId: id, id: bookmarkId, fileId, kind, line, expectedRevision: catalog.value.revision,
      } as unknown as app.BookmarkRebindRequest))
      if (sessionId.value !== id) return false
      catalog.value = result
      return true
    } catch (reason) {
      if (sessionId.value === id) error.value = explanation(reason)
      return false
    }
  }

  return { sessionId, catalog, loading, error, reset, bind, load, add, remove, rebind }
})
