// The least DOM react-dom needs to mount and update a tree under bun:test, so a
// test can count what an update draws. Nothing is laid out or painted.
class Node {
  constructor(nodeType, nodeName, ownerDocument) {
    Object.assign(this, { nodeType, nodeName, tagName: nodeName, ownerDocument, childNodes: [], parentNode: null })
  }
  get firstChild() { return this.childNodes[0] ?? null }
  get lastChild() { return this.childNodes.at(-1) ?? null }
  get nextSibling() { return this.parentNode?.childNodes[this.parentNode.childNodes.indexOf(this) + 1] ?? null }
  appendChild(child) { return this.insertBefore(child, null) }
  insertBefore(child, before) {
    child.parentNode?.removeChild(child)
    this.childNodes.splice(before ? this.childNodes.indexOf(before) : this.childNodes.length, 0, child)
    child.parentNode = this
    return child
  }
  removeChild(child) {
    this.childNodes.splice(this.childNodes.indexOf(child), 1)
    child.parentNode = null
    return child
  }
  get textContent() { return this.nodeType === 3 ? this.nodeValue : this.childNodes.map((child) => child.textContent).join('') }
  set textContent(value) {
    this.childNodes = []
    if (value) this.appendChild(this.ownerDocument.createTextNode(value))
  }
  addEventListener() {}
  removeEventListener() {}
}

class Element extends Node {
  constructor(name, ownerDocument, namespaceURI = 'http://www.w3.org/1999/xhtml') {
    super(1, name.toUpperCase(), ownerDocument)
    this.namespaceURI = namespaceURI
    this.attributes = {}
    this.style = { setProperty(key, value) { this[key] = value }, removeProperty(key) { delete this[key] } }
  }
  setAttribute(name, value) { this.attributes[name] = String(value) }
  setAttributeNS(_, name, value) { this.setAttribute(name, value) }
  getAttribute(name) { return this.attributes[name] ?? null }
  removeAttribute(name) { delete this.attributes[name] }
  querySelectorAll() { return [] }
}

export function installDom() {
  const document = new Node(9, '#document', null)
  document.createElement = (name) => new Element(name, document)
  document.createElementNS = (namespace, name) => new Element(name, document, namespace)
  document.createTextNode = (value) => Object.assign(new Node(3, '#text', document), { nodeValue: value })
  document.createComment = (value) => Object.assign(new Node(8, '#comment', document), { nodeValue: value })
  document.documentElement = Object.assign(document.createElement('html'), { classList: { contains: () => true, toggle() {} } })
  document.compatMode = 'CSS1Compat'
  globalThis.document = document
  globalThis.window = {
    document,
    addEventListener() {},
    removeEventListener() {},
    matchMedia: () => ({ matches: true, addEventListener() {}, removeEventListener() {} }),
    HTMLIFrameElement: class {},
  }
  return document
}
