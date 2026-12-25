import { useEffect, useState } from 'react'
import { Button } from '@/components/ui/Button'
import { fetchSpendAlerts } from '@/lib/api/dicoding'
import { SPEND_POLL_MS, loadSeen, pendingNotices, saveSeen } from './spendNotifier'

// Mounted once at the app root: polls spend alerts while the window is visible
// and shows one desktop notification per period and state. It never asks for
// permission (the Spend tab has an "Enable spend alerts" control) and is silent on errors.
export function SpendAlertWatcher() {
  useEffect(() => {
    if (typeof Notification === 'undefined') return
    let stopped = false
    const poll = async () => {
      if (document.visibilityState !== 'visible' || Notification.permission !== 'granted') return
      try {
        const alerts = await fetchSpendAlerts()
        if (stopped) return
        const seen = loadSeen(sessionStorage)
        for (const n of pendingNotices(alerts, seen)) {
          try {
            new Notification(n.title, { body: n.body })
            seen.add(n.key)
            saveSeen(sessionStorage, seen)
          } catch {
            /* one failed notification must not block the next */
          }
        }
      } catch {
        /* no notification on errors */
      }
    }
    const onVisible = () => void poll()
    document.addEventListener('visibilitychange', onVisible)
    void poll()
    const timer = setInterval(() => void poll(), SPEND_POLL_MS)
    return () => {
      stopped = true
      clearInterval(timer)
      document.removeEventListener('visibilitychange', onVisible)
    }
  }, [])
  return null
}

// Explicit opt-in: the permission prompt only appears from this click.
export function EnableSpendAlerts() {
  const [perm, setPerm] = useState<NotificationPermission | 'unsupported'>(typeof Notification === 'undefined' ? 'unsupported' : Notification.permission)
  if (perm === 'unsupported') return null
  if (perm === 'granted') return <p className="text-[12px] text-ink-2">Desktop spend alerts are on.</p>
  if (perm === 'denied') return <p className="text-[12px] text-ink-2">Desktop notifications are blocked for this app in system settings.</p>
  return (
    <Button size="sm" variant="soft" onClick={() => { void Notification.requestPermission().then(setPerm).catch(() => undefined) }}>
      Enable spend alerts
    </Button>
  )
}
