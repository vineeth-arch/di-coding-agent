// Just enough of a DOM for react-dom to mount a component and take events in
// tests; the repo ships no DOM library. Import it before react-dom.
type Listener = { type: string; run: (event: unknown) => void; capture: boolean }

class FakeNode {
  parentNode: FakeNode | null = null
  childNodes: FakeNode[] = []
  listeners: Listener[] = []
  nodeValue = ''
  nodeType: number
  ownerDocument: FakeDocument | null
  constructor(nodeType: number, ownerDocument: FakeDocument | null) {
    this.nodeType = nodeType
    this.ownerDocument = ownerDocument
  }
  get firstChild(): FakeNode | null { return this.childNodes[0] ?? null }
  get lastChild(): FakeNode | null { return this.childNodes.at(-1) ?? null }
  get nextSibling(): FakeNode | null {
    const siblings = this.parentNode?.childNodes ?? []
    return siblings[siblings.indexOf(this) + 1] ?? null
  }
  appendChild(child: FakeNode) { return this.insertBefore(child, null) }
  insertBefore(child: FakeNode, before: FakeNode | null) {
    child.parentNode?.removeChild(child)
    const at = before ? this.childNodes.indexOf(before) : this.childNodes.length
    this.childNodes.splice(at, 0, child)
    child.parentNode = this
    return child
  }
  removeChild(child: FakeNode) {
    this.childNodes.splice(this.childNodes.indexOf(child), 1)
    child.parentNode = null
    return child
  }
  addEventListener(type: string, run: Listener['run'], options?: boolean | { capture?: boolean }) {
    this.listeners.push({ type, run, capture: typeof options === 'boolean' ? options : Boolean(options?.capture) })
  }
  removeEventListener(type: string, run: Listener['run']) {
    this.listeners = this.listeners.filter((item) => item.type !== type || item.run !== run)
  }
  get textContent(): string {
    return this.nodeType === 1 || this.nodeType === 9 ? this.childNodes.map((child) => child.textContent).join('') : this.nodeType === 3 ? this.nodeValue : ''
  }
  set textContent(value: string) {
    this.childNodes = []
    if (value) this.appendChild(this.ownerDocument!.createTextNode(value))
  }
}

export class FakeElement extends FakeNode {
  attributes = new Map<string, string>()
  style: Record<string, unknown> = { setProperty() {}, removeProperty() {} }
  namespaceURI = 'http://www.w3.org/1999/xhtml'
  tagName: string
  private current = ''
  constructor(tag: string, document: FakeDocument) {
    super(1, document)
    this.tagName = tag.toUpperCase()
  }
  get nodeName() { return this.tagName }
  get value() { return this.current }
  set value(next: string) { this.current = String(next) }
  get tabIndex() { return Number(this.attributes.get('tabindex') ?? 0) }
  set tabIndex(next: number) { this.attributes.set('tabindex', String(next)) }
  setAttribute(name: string, value: unknown) { this.attributes.set(name.toLowerCase(), String(value)) }
  removeAttribute(name: string) { this.attributes.delete(name.toLowerCase()) }
  getAttribute(name: string) { return this.attributes.get(name.toLowerCase()) ?? null }
  hasAttribute(name: string) { return this.attributes.has(name.toLowerCase()) }
  all(): FakeElement[] {
    return this.childNodes.flatMap((child) => (child instanceof FakeElement ? [child, ...child.all()] : []))
  }
  // Only the `[name]` form.
  querySelectorAll(selector: string) {
    return this.all().filter((element) => element.hasAttribute(selector.slice(1, -1)))
  }
  focus() {
    const document = this.ownerDocument!
    if (document.activeElement === this) return
    document.activeElement = this
    fire(this, 'focusin')
  }
}

class FakeDocument extends FakeNode {
  oninput = null
  activeElement: FakeElement | null = null
  documentElement: FakeElement
  body: FakeElement
  constructor() {
    super(9, null)
    this.documentElement = new FakeElement('html', this)
    this.body = new FakeElement('body', this)
    this.appendChild(this.documentElement)
    this.documentElement.appendChild(this.body)
  }
  createElement(tag: string) { return new FakeElement(tag, this) }
  createElementNS(namespace: string, tag: string) { return Object.assign(new FakeElement(tag, this), { namespaceURI: namespace }) }
  createTextNode(value: string) { return Object.assign(new FakeNode(3, this), { nodeValue: value }) }
  createComment(value: string) { return Object.assign(new FakeNode(8, this), { nodeValue: value }) }
}

export function fire(target: FakeNode, type: string, init: Record<string, unknown> = {}) {
  let stopped = false
  const event = {
    type,
    target,
    currentTarget: target,
    bubbles: true,
    button: 0,
    defaultPrevented: false,
    timeStamp: 0,
    preventDefault() { event.defaultPrevented = true },
    stopPropagation() { stopped = true },
    ...init,
  }
  const path: FakeNode[] = []
  for (let node: FakeNode | null = target; node; node = node.parentNode) path.push(node)
  path.push(windowNode)
  for (const capture of [true, false]) {
    for (const node of capture ? [...path].reverse() : path) {
      if (stopped) return event
      for (const listener of node.listeners.filter((item) => item.type === type && item.capture === capture)) {
        event.currentTarget = node as FakeElement
        listener.run.call(node, event)
      }
    }
  }
  return event
}

const windowNode = new FakeNode(0, null)
const document = new FakeDocument()

Object.assign(globalThis, {
  document,
  window: Object.assign(globalThis, {
    addEventListener: windowNode.addEventListener.bind(windowNode),
    removeEventListener: windowNode.removeEventListener.bind(windowNode),
    HTMLIFrameElement: class {},
    getSelection: () => ({ anchorNode: null, anchorOffset: 0, focusNode: null, focusOffset: 0 }),
  }),
  IS_REACT_ACT_ENVIRONMENT: true,
})

export const fakeWindow = windowNode
export const fakeBody = document.body
