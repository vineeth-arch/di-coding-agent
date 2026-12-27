import { createRoot } from 'react-dom/client'
import { PreviewViewportFrame, PreviewViewportMenu } from '@/components/session/PreviewViewport'

const page = '<style>body{margin:0}@media (max-width:500px){body::after{content:"phone"}}@media (min-width:700px) and (max-width:900px){body::after{content:"tablet"}}</style><body>'

function Panel() {
  return (
    <>
      <PreviewViewportMenu />
      <div style={{ width: 300, height: 500, display: 'flex', flexDirection: 'column' }}>
        <PreviewViewportFrame>
          <iframe srcDoc={page} style={{ width: '100%', height: '100%', border: 0 }} />
        </PreviewViewportFrame>
      </div>
    </>
  )
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 250))

function measure() {
  const frame = document.querySelector('iframe')!
  const view = frame.contentWindow!
  const box = frame.getBoundingClientRect()
  return {
    layout: [view.innerWidth, view.innerHeight],
    query: view.getComputedStyle(view.document.body, '::after').content.replaceAll('"', ''),
    shown: [Math.round(box.width), Math.round(box.height)],
  }
}

async function choose(label: string) {
  document.querySelector<HTMLButtonElement>('button[aria-haspopup="menu"]')!.click()
  await settle()
  const row = [...document.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]')].find((item) => item.textContent?.startsWith(label))!
  row.click()
  await settle()
}

Object.assign(window, {
  scenario: async () => {
    let root = createRoot(document.body.appendChild(document.createElement('div')))
    root.render(<Panel />)
    await settle()
    const frame = document.querySelector('iframe')
    const full = measure()
    await choose('Phone')
    const phone = measure()
    await choose('Tablet')
    const tablet = measure()
    const kept = document.querySelector('iframe') === frame
    root.unmount()
    root = createRoot(document.body.appendChild(document.createElement('div')))
    root.render(<Panel />)
    await settle()
    return { full, phone, tablet, kept, reopened: measure().layout, label: document.querySelector('button[aria-haspopup="menu"]')!.getAttribute('aria-label') }
  },
})
