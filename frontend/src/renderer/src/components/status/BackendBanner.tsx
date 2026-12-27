import { LoaderCircle } from 'lucide-react'
import { AnimatePresence, motion, useReducedMotion } from 'motion/react'
import { Button } from '@/components/ui/Button'
import { isLocalBackendUrl } from '@/lib/api/client'
import type { ConnectionState } from '@/lib/connection'

export function BackendBanner({ connection: { status, url, backend }, onRetry, onOpenLogs }: {
  connection: Pick<ConnectionState, 'status' | 'url' | 'backend'>
  onRetry: () => void
  onOpenLogs?: () => void
}) {
  const reduced = useReducedMotion()
  const state = isLocalBackendUrl(url) ? backend?.state : undefined
  const failed = state === 'failed'
  const show = failed || status === 'reconnecting' || (status === 'connected' && state === 'restarting')
  return (
    <div className="pointer-events-none fixed inset-x-0 top-[60px] z-50 flex justify-center px-3">
      <AnimatePresence>
        {show && (
          <motion.div
            role={failed ? 'alert' : 'status'}
            initial={reduced ? false : { opacity: 0, y: -8 }}
            animate={{ opacity: 1, y: 0 }}
            exit={reduced ? { opacity: 0 } : { opacity: 0, y: -8 }}
            transition={{ duration: reduced ? 0 : 0.2, ease: 'easeOut' }}
            className={`pointer-events-auto flex max-w-[560px] items-center gap-2 bg-surface-2 px-3 py-1.5 text-[12px] text-ink-2 ring-1 ring-border ${failed ? 'flex-wrap justify-center rounded-card' : 'rounded-full'}`}
          >
            {failed ? (
              <>
                <span className="min-w-0 text-pretty select-text">
                  <span className="text-danger">Design Insaeit Agent’s background service is not running.</span> {backend?.reason}
                </span>
                <Button size="sm" variant="soft" onClick={onRetry}>Retry</Button>
                {onOpenLogs ? <Button size="sm" onClick={onOpenLogs}>Open logs</Button> : null}
              </>
            ) : (
              <>
                <LoaderCircle size={12} aria-hidden className="animate-spin motion-reduce:animate-none" />
                Reconnecting…
              </>
            )}
          </motion.div>
        )}
      </AnimatePresence>
    </div>
  )
}
