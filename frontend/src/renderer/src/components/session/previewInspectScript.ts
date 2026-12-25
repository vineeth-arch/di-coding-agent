import type { InspectDescriptor } from '@/lib/api/designInspect'

export const INSPECT_PREFIX = '__DI_INSPECT__'
export const INSPECT_LIMITS = { tag: 32, id: 100, classes: 20, className: 100, text: 200, dataSource: 500 } as const

export type InspectMessage = { kind: 'pick'; descriptor: InspectDescriptor } | { kind: 'cancel' }

function str(value: unknown): string {
  return typeof value === 'string' ? value : ''
}

export function clampDescriptor(raw: unknown): InspectDescriptor {
  const r = (raw && typeof raw === 'object' ? raw : {}) as Record<string, unknown>
  const classes = (Array.isArray(r.classes) ? r.classes : [])
    .filter((c): c is string => typeof c === 'string' && c.length > 0)
    .slice(0, INSPECT_LIMITS.classes)
    .map((c) => c.slice(0, INSPECT_LIMITS.className))
  const out: InspectDescriptor = {
    tag: str(r.tag).toLowerCase().slice(0, INSPECT_LIMITS.tag),
    id: str(r.id).slice(0, INSPECT_LIMITS.id),
    classes,
    text: str(r.text).replace(/\s+/g, ' ').trim().slice(0, INSPECT_LIMITS.text),
  }
  const ds = str(r.dataSource).slice(0, INSPECT_LIMITS.dataSource)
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

/** Parses a webview console message; returns null unless it carries this session's nonce. */
export function parseInspectMessage(message: string, nonce: string): InspectMessage | null {
  const head = `${INSPECT_PREFIX}${nonce}:`
  if (!nonce || typeof message !== 'string' || !message.startsWith(head)) return null
  try {
    const body = JSON.parse(message.slice(head.length)) as { cancel?: boolean; descriptor?: unknown }
    if (body?.cancel) return { kind: 'cancel' }
    if (body?.descriptor) return { kind: 'pick', descriptor: clampDescriptor(body.descriptor) }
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

export const INSPECT_STOP_SCRIPT = 'window.__diInspectStop && window.__diInspectStop()'

/** Script injected with webview.executeJavaScript. Reports via console.log; host re-clamps everything. */
export function buildInspectScript(nonce: string): string {
  return `(() => {
  if (window.__diInspectStop) window.__diInspectStop();
  const HEAD = ${JSON.stringify(`${INSPECT_PREFIX}${nonce}:`)};
  const L = ${JSON.stringify(INSPECT_LIMITS)};
  const outline = document.createElement('div');
  outline.setAttribute('data-di-inspect-ui', 'true');
  outline.style.cssText = 'position:fixed;z-index:2147483647;pointer-events:none;outline:2px solid #3b82f6;background:rgba(59,130,246,.12);display:none';
  document.documentElement.appendChild(outline);
  const prevCursor = document.documentElement.style.cursor;
  document.documentElement.style.cursor = 'crosshair';
  const send = (obj) => console.log(HEAD + JSON.stringify(obj));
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
    id: (el.id || '').slice(0, L.id),
    classes: Array.from(el.classList || []).slice(0, L.classes).map((c) => c.slice(0, L.className)),
    text: (el.textContent || '').replace(/\\s+/g, ' ').trim().slice(0, L.text),
    dataSource: String(dataSource(el) || '').slice(0, L.dataSource),
  });
  const ours = (el) => !el || (el.closest && el.closest('[data-di-inspect-ui]'));
  const onMove = (e) => {
    const el = e.target;
    if (ours(el) || !el.getBoundingClientRect) return;
    const r = el.getBoundingClientRect();
    outline.style.display = 'block';
    outline.style.left = r.left + 'px'; outline.style.top = r.top + 'px';
    outline.style.width = r.width + 'px'; outline.style.height = r.height + 'px';
  };
  const swallow = (e) => { e.preventDefault(); e.stopPropagation(); e.stopImmediatePropagation(); };
  const onClick = (e) => {
    if (ours(e.target)) return;
    swallow(e);
    send({ descriptor: describe(e.target) });
  };
  const onKey = (e) => {
    if (e.key === 'Escape') { swallow(e); stop(); send({ cancel: true }); }
  };
  const blockers = ['mousedown', 'mouseup', 'pointerdown', 'pointerup', 'auxclick', 'submit'];
  function stop() {
    document.removeEventListener('mousemove', onMove, true);
    document.removeEventListener('click', onClick, true);
    document.removeEventListener('keydown', onKey, true);
    blockers.forEach((t) => document.removeEventListener(t, swallow, true));
    outline.remove();
    document.documentElement.style.cursor = prevCursor;
    delete window.__diInspectStop;
  }
  document.addEventListener('mousemove', onMove, true);
  document.addEventListener('click', onClick, true);
  document.addEventListener('keydown', onKey, true);
  blockers.forEach((t) => document.addEventListener(t, swallow, true));
  window.__diInspectStop = stop;
  return true;
})()`
}

/** Finds the project whose local folder holds `path` (exact or ancestor); longest folder wins. */
export function projectIdForPath(
  projects: readonly { id: string; local_folders?: readonly { path: string }[] }[] | undefined,
  path: string | undefined,
): string | undefined {
  if (!projects || !path) return undefined
  const norm = (p: string) => p.replace(/[\\/]+$/, '')
  const target = norm(path)
  let best: { id: string; len: number } | undefined
  for (const project of projects) {
    for (const folder of project.local_folders ?? []) {
      const root = norm(folder.path)
      if (!root) continue
      if ((target === root || target.startsWith(`${root}/`) || target.startsWith(`${root}\\`)) && (!best || root.length > best.len)) {
        best = { id: project.id, len: root.length }
      }
    }
  }
  return best?.id
}
