// The backend boundary of the repo draft test: every call is recorded, and a
// draft request stays open until the scenario answers it.
export const calls: unknown[][] = []
export let answer: { resolve: (value: unknown) => void; reject: (error: Error) => void }

export function post(path: string, body: unknown, signal: AbortSignal) {
  calls.push(['post', path, body])
  return new Promise((resolve, reject) => {
    answer = { resolve, reject }
    signal.addEventListener('abort', () => {
      calls.push(['aborted'])
      reject(new Error('aborted'))
    })
  })
}

const info = { git: true, branch: 'feature/x', default_branch: 'main', web_url: 'https://github.com/o/r', dirty: true }
export const sessionRepoQuery = () => ({ queryKey: ['repo'], queryFn: async () => info })
export async function commitSessionRepo(_id: string, message?: string) {
  calls.push(['commit', message ?? null])
  return { ...info, dirty: false }
}
export async function pushSessionRepoBranch() {
  calls.push(['push'])
  return { ...info, dirty: false, has_upstream: true }
}
export const mergeSessionRepo = commitSessionRepo
export const mergeFromMainSessionRepo = commitSessionRepo
export const restoreSessionWorktree = commitSessionRepo
