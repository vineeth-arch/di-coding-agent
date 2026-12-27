import { appendFileSync, mkdirSync, renameSync, statSync } from 'node:fs'
import { dirname } from 'node:path'

const MAX_BYTES = 5 * 1024 * 1024
const FILES = 5

export function redact(text: string): string {
  return text
    .replace(/((?:key|token|secret|password)=["']?)[^\s&"']+/gi, '$1***')
    .replace(/((?:key|token|secret|password)"\s*:\s*")[^"]+/gi, '$1***')
    .replace(/(Bearer\s+)[\w.~+/=-]+/gi, '$1***')
    .replace(/\b(sk-|gh[a-z]_|github_pat_)[\w-]{8,}/g, '$1***')
    .replace(/(\b[a-z][\w+.-]*:\/\/)[^\s/"']+@/gi, '$1***@')
}

export function appendLog(file: string, text: string, maxBytes = MAX_BYTES): void {
  const clean = redact(text)
  mkdirSync(dirname(file), { recursive: true })
  let size = 0
  try {
    size = statSync(file).size
  } catch {
    // first write
  }
  if (size && size + Buffer.byteLength(clean) > maxBytes) {
    for (let i = FILES - 1; i > 0; i--) {
      try {
        renameSync(i === 1 ? file : `${file}.${i - 1}`, `${file}.${i}`)
      } catch {
        // not that many files yet
      }
    }
  }
  appendFileSync(file, clean, { mode: 0o600 })
}
