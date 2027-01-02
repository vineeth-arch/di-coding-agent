const KEY = 'dicoding.chunkReload'
let reloading = false

// Reloads for a page chunk that would not load, at most once per window session.
export function reloadOnce(): boolean {
  if (reloading) return true
  try {
    if (sessionStorage.getItem(KEY)) return false
    sessionStorage.setItem(KEY, '1')
  } catch {
    return false
  }
  reloading = true
  window.location.reload()
  return true
}
