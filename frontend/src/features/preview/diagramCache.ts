export type PreviewPicture = { url: string; width: number; height: number }

// Live editor widgets may disappear when scrolled out of the viewport.
// Keep their pictures for the lifetime of the editor, with an LRU memory budget.
export class DiagramPreviewCache {
  private readonly pictures = new Map<string, PreviewPicture>()
  private bytes = 0

  constructor(private readonly limit = 64 * 1024 * 1024) {}

  get(key: string) {
    const picture = this.pictures.get(key)
    if (picture) {
      this.pictures.delete(key)
      this.pictures.set(key, picture)
    }
    return picture
  }

  set(key: string, picture: PreviewPicture) {
    const previous = this.pictures.get(key)
    if (previous) {
      this.bytes -= this.size(key, previous)
      this.pictures.delete(key)
    }
    const bytes = this.size(key, picture)
    if (bytes > this.limit) return
    this.pictures.set(key, picture)
    this.bytes += bytes
    for (const [oldest, cached] of this.pictures) {
      if (this.bytes <= this.limit) break
      this.bytes -= this.size(oldest, cached)
      this.pictures.delete(oldest)
    }
  }

  private size(key: string, picture: PreviewPicture) {
    // Account for UTF-16 strings, including the diagram source in the key.
    return 2 * (key.length + picture.url.length)
  }
}
