import { Monitor, Smartphone, Tablet } from 'lucide-react'
import { type ReactNode, useLayoutEffect, useRef, useState, useSyncExternalStore } from 'react'
import { IconButton } from '@/components/ui/IconButton'
import { MenuRow, Popover } from '@/components/ui/Popover'

const VIEWPORTS = {
  full: { label: 'Full width', icon: Monitor, size: null },
  tablet: { label: 'Tablet', icon: Tablet, size: [820, 1180] },
  phone: { label: 'Phone', icon: Smartphone, size: [390, 844] },
} as const

type Viewport = keyof typeof VIEWPORTS

const STORAGE_KEY = 'jaz.preview.viewport'
// Every mounted panel follows one choice, also the ones kept alive off screen.
const listeners = new Set<() => void>()
let chosen: Viewport | undefined

function read(): Viewport {
  if (!chosen) {
    const stored = window.localStorage.getItem(STORAGE_KEY)
    chosen = stored === 'phone' || stored === 'tablet' ? stored : 'full'
  }
  return chosen
}

function choose(next: Viewport) {
  chosen = next
  window.localStorage.setItem(STORAGE_KEY, next)
  listeners.forEach((listener) => listener())
}

function subscribe(listener: () => void) {
  listeners.add(listener)
  return () => void listeners.delete(listener)
}

const useViewport = () => useSyncExternalStore(subscribe, read, () => 'full' as const)

export function PreviewViewportMenu() {
  const viewport = useViewport()
  const [open, setOpen] = useState(false)
  const { label, icon: Icon } = VIEWPORTS[viewport]
  return (
    <Popover
      open={open}
      onClose={() => setOpen(false)}
      placement="below"
      align="end"
      trigger={
        <IconButton
          size="sm"
          className="pointer-coarse:size-10"
          aria-label={`Preview size: ${label}`}
          title="Preview size"
          aria-haspopup="menu"
          aria-expanded={open}
          onClick={() => setOpen((value) => !value)}
        >
          <Icon size={15} />
        </IconButton>
      }
    >
      <div role="menu" aria-label="Preview size" ref={(menu) => menu?.querySelector<HTMLElement>('[aria-checked="true"]')?.focus()}>
        {(Object.keys(VIEWPORTS) as Viewport[]).map((key) => {
          const { label, size } = VIEWPORTS[key]
          return (
            <MenuRow
              key={key}
              role="menuitemradio"
              selected={key === viewport}
              trailing={size ? <span className="text-[11px] text-ink-3">{size.join(' × ')}</span> : null}
              onClick={() => {
                choose(key)
                setOpen(false)
              }}
            >
              {label}
            </MenuRow>
          )
        })}
      </div>
    </Popover>
  )
}

// Gives the page a real viewport of the chosen size and scales it down to fit.
// The same elements render for every size, so changing it never reloads the page.
export function PreviewViewportFrame({ children }: { children: ReactNode }) {
  const size = VIEWPORTS[useViewport()].size
  const box = useRef<HTMLDivElement>(null)
  const [room, setRoom] = useState({ width: 0, height: 0 })
  useLayoutEffect(() => {
    const observer = new ResizeObserver(([entry]) => setRoom(entry.contentRect))
    observer.observe(box.current!)
    return () => observer.disconnect()
  }, [])
  let style = { left: 0, top: 0, width: '100%' as number | string, height: '100%' as number | string, transform: 'none', boxShadow: 'none' }
  if (size) {
    const [width, height] = size
    const scale = room.width && room.height ? Math.min(1, room.width / width, room.height / height) : 1
    style = {
      left: Math.max(0, (room.width - width * scale) / 2),
      top: Math.max(0, (room.height - height * scale) / 2),
      width,
      height,
      transform: `scale(${scale})`,
      boxShadow: '0 0 0 1px var(--color-border)',
    }
  }
  return (
    <div ref={box} style={{ position: 'relative', flex: 1, minHeight: 0, width: '100%', height: '100%', overflow: 'hidden' }}>
      <div style={{ position: 'absolute', transformOrigin: '0 0', ...style }}>{children}</div>
    </div>
  )
}
