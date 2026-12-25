import { useEffect } from 'react'
import { fetchSpendAlerts } from '@/lib/api/dicoding'
import { SPEND_POLL_MS, loadSeen, pendingNotices, saveSeen } from './spendNotifier'

// Mounted once at the app root: polls spend alerts while the window is visible
// and shows one desktop notification per period and state. Errors are silent.
export function SpendAlertWatcher() {
  useEffect(() => {
    if (typeof Notification === 'undefined') return
    let stopped = false
    const poll = async () => {
      if (document.visibilityState !== 'visible') return
      try {
        const alerts = await fetchSpendAlerts()
        if (stopped) return
        const seen = loadSeen(sessionStorage)
        const due = pendingNotices(alerts, seen)
        if (due.length === 0) return
        if (Notification.permission === 'default') await Notification.requestPermission()
        if (stopped || Notification.permission !== 'granted') return
        for (const n of due) {
          new Notification(n.title, { body: n.body })
          seen.add(n.key)
        }
        saveSeen(sessionStorage, seen)
      } catch {
        /* no notification on errors */
      }
    }
    void poll()
    const timer = setInterval(() => void poll(), SPEND_POLL_MS)
    return () => {
      stopped = true
      clearInterval(timer)
    }
  }, [])
  return null
}
