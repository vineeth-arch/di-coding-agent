import type { InspectDescriptor } from '@/lib/api/designInspect'

export const INSPECT_PREFIX = '__DI_INSPECT__'
export const INSPECT_LIMITS = { tag: 32, id: 100, classes: 20, className: 100, text: 200, dataSource: 500 } as const
export const INSPECT_MAX_MESSAGE = 4096
export const INSPECT_MIN_PICK_MS = 150

export type InspectMessage = { kind: 'pick'; descriptor: InspectDescriptor } | { kind: 'cancel' }

function str(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  if (!value || typeof value !== 'object' || Array.isArray(value)) return false
  const proto = Object.getPrototypeOf(value)
  return proto === Object.prototype || proto === null
}

const DATA_SOURCE_RE = /^(?:[A-Za-z]:(?=\/))?[\w./@+-]+(:\d+){1,2}$/

/** Accepts only `[/ or C:]path/file.ext:line[:col]` (React gives absolute paths; the backend confines them to the project root); anything else is dropped so the backend falls back to search. */
export function sanitizeDataSource(value: unknown): string {
  const ds = str(value).slice(0, INSPECT_LIMITS.dataSource)
  if (!ds || ds.includes('\0') || !DATA_SOURCE_RE.test(ds) || ds.startsWith('//')) return ''
  const file = ds.replace(/(:\d+){1,2}$/, '')
  if (file.split('/').some((seg) => seg === '..')) return ''
  return ds
}

export function clampDescriptor(raw: unknown): InspectDescriptor {
  const r = isPlainObject(raw) ? raw : {}
  const classes = (Array.isArray(r.classes) ? r.classes.slice(0, INSPECT_LIMITS.classes) : [])
    .filter((c): c is string => typeof c === 'string' && c.length > 0)
    .map((c) => c.slice(0, INSPECT_LIMITS.className))
  const out: InspectDescriptor = {
    tag: str(r.tag).toLowerCase().slice(0, INSPECT_LIMITS.tag),
    id: str(r.id).slice(0, INSPECT_LIMITS.id),
    classes,
    text: str(r.text).replace(/\s+/g, ' ').trim().slice(0, INSPECT_LIMITS.text),
  }
  const ds = sanitizeDataSource(r.dataSource)
  if (ds) out.dataSource = ds
  return out
}

/** Turns React's fiber `_debugSource` into the `file:line[:col]` form the backend expects. */
export function parseDebugSource(src: unknown): string | undefined {
  if (!src || typeof src !== 'object') return undefined
  const s = src as Record<string, unknown>
  const file = str(s.fileName)
  const line = typeof s.lineNumber === 'number' ? Math.trunc(s.lineNumber) : 0
  if (!file || line < 1) return undefined
  const col = typeof s.columnNumber === 'number' ? Math.trunc(s.columnNumber) : 0
  return col > 0 ? `${file}:${line}:${col}` : `${file}:${line}`
}

/** Parses a webview console message; returns null unless it carries this session's nonce. The page is hostile. */
export function parseInspectMessage(message: string, nonce: string): InspectMessage | null {
  const head = `${INSPECT_PREFIX}${nonce}:`
  if (!nonce || typeof message !== 'string' || message.length > INSPECT_MAX_MESSAGE || !message.startsWith(head)) return null
  try {
    const body: unknown = JSON.parse(message.slice(head.length))
    if (!isPlainObject(body)) return null
    if (body.cancel === true) return { kind: 'cancel' }
    if (isPlainObject(body.descriptor)) return { kind: 'pick', descriptor: clampDescriptor(body.descriptor) }
  } catch {
    // not ours
  }
  return null
}

export function newInspectNonce(): string {
  const bytes = new Uint8Array(8)
  crypto.getRandomValues(bytes)
  return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('')
}

// The stop handle lives in a non-enumerable Symbol.for slot on <html>, never on window.
const STOP_KEY = 'di.inspect.stop'

export const INSPECT_STOP_SCRIPT = `(() => {
  const el = document.documentElement;
  const stop = el && el[Symbol.for(${JSON.stringify(STOP_KEY)})];
  if (typeof stop === 'function') { try { stop(); } catch (e) {} }
})()`

/** Script injected with webview.executeJavaScript. Reports via console.log; the host re-validates everything. */
export function buildInspectScript(nonce: string): string {
  return `(() => {
  const KEY = Symbol.for(${JSON.stringify(STOP_KEY)});
  const root = document.documentElement;
  const prior = root[KEY];
  if (typeof prior === 'function') { try { prior(); } catch (e) {} }
  const log = console.log.bind(console);
  const stringify = JSON.stringify.bind(JSON);
  const HEAD = ${JSON.stringify(`${INSPECT_PREFIX}${nonce}:`)};
  const L = ${JSON.stringify(INSPECT_LIMITS)};
  const outline = document.createElement('div');
  outline.setAttribute('data-di-inspect-ui', 'true');
  outline.style.cssText = 'position:fixed;z-index:2147483647;pointer-events:none;outline:2px solid #3b82f6;background:rgba(59,130,246,.12);display:none';
  root.appendChild(outline);
  const prevCursor = root.style.cursor;
  root.style.cursor = 'crosshair';
  const send = (obj) => log(HEAD + stringify(obj));
  const fiberSource = (el) => {
    const key = Object.keys(el).find((k) => k.startsWith('__reactFiber$'));
    let f = key ? el[key] : null;
    for (let i = 0; f && i < 30; i++, f = f.return) {
      const s = f._debugSource;
      if (s && s.fileName && s.lineNumber) {
        return s.fileName + ':' + s.lineNumber + (s.columnNumber ? ':' + s.columnNumber : '');
      }
    }
    return '';
  };
  const dataSource = (el) => {
    for (let n = el, i = 0; n && n.getAttribute && i < 10; n = n.parentElement, i++) {
      const ds = n.getAttribute('data-source');
      if (ds) return ds;
      const p = n.getAttribute('data-inspector-relative-path');
      const l = n.getAttribute('data-inspector-line');
      if (p && l) return p + ':' + l;
    }
    return fiberSource(el);
  };
  const describe = (el) => ({
    tag: el.tagName.toLowerCase().slice(0, L.tag),
    id: String(el.id || '').slice(0, L.id),
    classes: Array.from(el.classList || []).slice(0, L.classes).map((c) => String(c).slice(0, L.className)),
    text: (el.textContent || '').replace(/\\s+/g, ' ').trim().slice(0, L.text),
    dataSource: String(dataSource(el) || '').slice(0, L.dataSource),
  });
  const ours = (el) => !el || (el.closest && el.closest('[data-di-inspect-ui]'));
  const show = (el) => {
    if (ours(el) || !el.getBoundingClientRect) return;
    const r = el.getBoundingClientRect();
    outline.style.display = 'block';
    outline.style.left = r.left + 'px'; outline.style.top = r.top + 'px';
    outline.style.width = r.width + 'px'; outline.style.height = r.height + 'px';
  };
  const onMove = (e) => { if (e.isTrusted) show(e.target); };
  const onFocus = (e) => { if (e.isTrusted) show(e.target); };
  const swallow = (e) => {
    if (!e.isTrusted) return;
    e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation();
  };
  const onClick = (e) => {
    if (!e.isTrusted || ours(e.target)) return;
    swallow(e);
    send({ descriptor: describe(e.target) });
  };
  const onKey = (e) => {
    if (!e.isTrusted || e.key !== 'Escape') return;
    swallow(e); stop(); send({ cancel: true });
  };
  const blockers = ['mousedown', 'mouseup', 'pointerdown', 'pointerup', 'auxclick', 'submit'];
  function stop() {
    document.removeEventListener('mousemove', onMove, true);
    document.removeEventListener('focusin', onFocus, true);
    document.removeEventListener('click', onClick, true);
    document.removeEventListener('keydown', onKey, true);
    blockers.forEach((t) => document.removeEventListener(t, swallow, true));
    outline.remove();
    root.style.cursor = prevCursor;
    try { delete root[KEY]; } catch (e) {}
  }
  document.addEventListener('mousemove', onMove, true);
  document.addEventListener('focusin', onFocus, true);
  document.addEventListener('click', onClick, true);
  document.addEventListener('keydown', onKey, true);
  blockers.forEach((t) => document.addEventListener(t, swallow, true));
  Object.defineProperty(root, KEY, { value: stop, enumerable: false, configurable: true, writable: false });
  return true;
})()`
}

type FolderProject = { id: string; local_folders?: readonly { path: string }[] }

function normalizePath(path: string, caseInsensitive: boolean): string {
  const parts: string[] = []
  for (const seg of path.replace(/\\/g, '/').split('/')) {
    if (seg === '' || seg === '.') continue
    if (seg === '..') parts.pop()
    else parts.push(seg)
  }
  if (!parts.length) return ''
  const out = `${/^[\\/]/.test(path) ? '/' : ''}${parts.join('/')}`
  return caseInsensitive ? out.toLowerCase() : out
}

const defaultCaseInsensitive = () => typeof navigator !== 'undefined' && /Mac|Win/i.test(navigator.platform)

/**
 * Finds the project whose local folder holds the best-matching path (exact or ancestor).
 * The longest folder wins; equally long roots from different projects are ambiguous and return undefined.
 */
export function projectIdForPath(
  projects: readonly FolderProject[] | undefined,
  paths: string | undefined | readonly (string | undefined)[],
  caseInsensitive = defaultCaseInsensitive(),
): string | undefined {
  if (!projects) return undefined
  const targets = (Array.isArray(paths) ? paths : [paths])
    .filter((p): p is string => !!p)
    .map((p) => normalizePath(p, caseInsensitive))
  let bestLen = -1
  const ids = new Set<string>()
  for (const target of targets) {
    for (const project of projects) {
      for (const folder of project.local_folders ?? []) {
        const root = normalizePath(folder.path, caseInsensitive)
        if (!root || !(target === root || target.startsWith(`${root}/`))) continue
        if (root.length > bestLen) {
          bestLen = root.length
          ids.clear()
        }
        if (root.length === bestLen) ids.add(project.id)
      }
    }
  }
  return ids.size === 1 ? [...ids][0] : undefined
}
