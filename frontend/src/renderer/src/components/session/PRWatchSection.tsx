import type { Session } from '@/lib/api/types'

// The switch that lets this thread wake when its pull request needs work.
export function PRWatchSection({ session }: { session: Session }) {
  void session
  return null
}
