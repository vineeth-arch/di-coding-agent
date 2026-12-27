import { useState, type ReactNode } from 'react'
import { Button } from '@/components/ui/Button'
import { Modal } from '@/components/ui/Modal'
import type { FoundSecret } from './secrets'

type Choice = 'send' | 'remove' | 'cancel'

/** Asks before text holding a key is sent: resolves true only for "Send anyway". */
export function useSecretGuard(): { confirm: (found: FoundSecret[], remove: () => void) => Promise<boolean>; dialog: ReactNode } {
  const [asking, setAsking] = useState<{ found: FoundSecret[]; choose: (choice: Choice) => void } | null>(null)
  const confirm = (found: FoundSecret[], remove: () => void) => new Promise<boolean>((resolve) => {
    setAsking({
      found,
      choose: (choice) => {
        setAsking(null)
        if (choice === 'remove') remove()
        resolve(choice === 'send')
      },
    })
  })
  // Mounted only while asking: a closed modal still needs a document to portal into.
  const dialog = asking && (
    <Modal
      open
      onClose={() => asking.choose('cancel')}
      size="sm"
      title="This looks like it contains a secret"
      description="Anything you send reaches the model and stays in the thread."
      footer={(
        <>
          <Button onClick={() => asking.choose('cancel')}>Cancel</Button>
          <span className="flex gap-2">
            <Button variant="danger" onClick={() => asking.choose('send')}>Send anyway</Button>
            <Button variant="primary" onClick={() => asking.choose('remove')}>Remove it</Button>
          </span>
        </>
      )}
    >
      <ul className="flex flex-col gap-1.5 text-[13px]">
        {asking.found.map((secret) => (
          <li key={secret.start} className="flex flex-wrap items-baseline justify-between gap-x-3">
            <span className="text-ink">{secret.kind}</span>
            <code className="font-mono text-[12px] break-all text-ink-3">{secret.masked}</code>
          </li>
        ))}
      </ul>
    </Modal>
  )
  return { confirm, dialog }
}
