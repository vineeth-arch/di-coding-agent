import { execFile } from 'node:child_process'
import { access } from 'node:fs/promises'
import { promisify } from 'node:util'
import { BrowserPasswordStore, type BrowserPassword } from '@main/browserPasswordStore'
import type { BitwardenImportInput, BitwardenStatus, BrowserImportCount } from '@shared/browserProfile'

const execFileAsync = promisify(execFile)
const BW_CANDIDATES = ['/opt/homebrew/bin/bw', '/usr/local/bin/bw', 'bw']

type BitwardenJSONItem = {
  type?: number
  login?: {
    username?: string | null
    password?: string | null
    uris?: Array<{ uri?: string | null }> | null
  } | null
}

async function findBitwardenCLI(): Promise<string | null> {
  for (const candidate of BW_CANDIDATES) {
    if (candidate.startsWith('/')) {
      try {
        await access(candidate)
        return candidate
      } catch {
        continue
      }
    }
    try {
      const { stdout } = await execFileAsync('which', [candidate], { timeout: 3000 })
      const resolved = stdout.trim()
      if (resolved) return resolved
    } catch {
      continue
    }
  }
  return null
}

async function runBW(bin: string, args: string[], env?: Record<string, string>): Promise<string> {
  const { stdout } = await execFileAsync(bin, args, {
    timeout: 20000,
    maxBuffer: 32 * 1024 * 1024,
    env: env ? { ...process.env, ...env } : process.env,
  })
  return stdout
}

export async function getBitwardenStatus(): Promise<BitwardenStatus> {
  const bin = await findBitwardenCLI()
  if (!bin) {
    return { installed: false, status: 'unavailable' }
  }
  try {
    const raw = await runBW(bin, ['status'])
    const parsed = JSON.parse(raw) as { status?: string; userEmail?: string }
    const status = parsed.status === 'unlocked' || parsed.status === 'locked' || parsed.status === 'unauthenticated'
      ? parsed.status
      : 'unavailable'
    return { installed: true, status, email: parsed.userEmail || undefined }
  } catch {
    return { installed: true, status: 'unavailable' }
  }
}

export function parseBitwardenJSON(raw: string): { records: BrowserPassword[]; failed: number } {
  const parsed = JSON.parse(raw) as BitwardenJSONItem[] | { items?: BitwardenJSONItem[] }
  const items = Array.isArray(parsed) ? parsed : Array.isArray(parsed?.items) ? parsed.items : []
  const records: BrowserPassword[] = []
  let failed = 0
  for (const item of items) {
    if (item?.type !== undefined && item.type !== 1) continue
    const password = item?.login?.password ?? ''
    const username = (item?.login?.username ?? '').trim()
    const uris = item?.login?.uris ?? []
    if (!password || password.length > 4096 || username.length > 1024) {
      if (uris.length) failed += 1
      continue
    }
    for (const entry of uris) {
      const rawURI = entry?.uri?.trim()
      if (!rawURI) continue
      try {
        const url = new URL(rawURI.includes('://') ? rawURI : `https://${rawURI}`)
        if (url.protocol !== 'https:') {
          failed += 1
          continue
        }
        records.push({ origin: url.origin, username, password })
      } catch {
        failed += 1
      }
    }
  }
  return { records, failed }
}

export function parseBitwardenCSV(raw: string): { records: BrowserPassword[]; failed: number } {
  const rows = parseCSVRows(raw)
  if (rows.length < 2) return { records: [], failed: 0 }
  const header = rows[0].map((col) => col.trim().toLowerCase())
  const idx = {
    type: header.indexOf('type'),
    uri: header.indexOf('login_uri'),
    username: header.indexOf('login_username'),
    password: header.indexOf('login_password'),
  }
  if (idx.uri < 0 || idx.password < 0) {
    throw new Error('CSV is missing Bitwarden login_uri or login_password columns.')
  }
  const records: BrowserPassword[] = []
  let failed = 0
  for (const row of rows.slice(1)) {
    const kind = idx.type >= 0 ? row[idx.type]?.trim().toLowerCase() : 'login'
    if (kind && kind !== 'login') continue
    const password = row[idx.password] ?? ''
    const username = (idx.username >= 0 ? row[idx.username] ?? '' : '').trim()
    const rawURI = (row[idx.uri] ?? '').trim()
    if (!rawURI || !password || password.length > 4096 || username.length > 1024) {
      if (rawURI) failed += 1
      continue
    }
    try {
      const url = new URL(rawURI.includes('://') ? rawURI : `https://${rawURI}`)
      if (url.protocol !== 'https:') {
        failed += 1
        continue
      }
      records.push({ origin: url.origin, username, password })
    } catch {
      failed += 1
    }
  }
  return { records, failed }
}

function parseCSVRows(text: string): string[][] {
  const rows: string[][] = []
  let row: string[] = []
  let field = ''
  let inQuotes = false
  for (let i = 0; i < text.length; i++) {
    const ch = text[i]
    if (inQuotes) {
      if (ch === '"' && text[i + 1] === '"') {
        field += '"'
        i++
      } else if (ch === '"') {
        inQuotes = false
      } else {
        field += ch
      }
      continue
    }
    if (ch === '"') {
      inQuotes = true
    } else if (ch === ',') {
      row.push(field)
      field = ''
    } else if (ch === '\n' || ch === '\r') {
      if (ch === '\r' && text[i + 1] === '\n') i++
      row.push(field)
      if (row.some((cell) => cell.length > 0)) rows.push(row)
      row = []
      field = ''
    } else {
      field += ch
    }
  }
  if (field.length > 0 || row.length > 0) {
    row.push(field)
    if (row.some((cell) => cell.length > 0)) rows.push(row)
  }
  return rows
}

export async function importBitwardenLogins(
  input: BitwardenImportInput,
  store: BrowserPasswordStore,
): Promise<BrowserImportCount> {
  if (input.fileContent !== undefined) {
    const parsed = input.fileType === 'csv'
      ? parseBitwardenCSV(input.fileContent)
      : parseBitwardenJSON(input.fileContent)
    const imported = parsed.records.length ? store.import(parsed.records) : 0
    return { imported, failed: parsed.failed, skipped: parsed.records.length - imported }
  }
  const bin = await findBitwardenCLI()
  if (!bin) {
    throw new Error('Bitwarden CLI (bw) is not installed. Import a Bitwarden .json or .csv export file instead.')
  }
  const env: Record<string, string> = {}
  if (input.masterPassword) {
    const session = (await runBW(bin, ['unlock', '--raw', '--passwordenv', 'BW_MASTER_PASS'], { BW_MASTER_PASS: input.masterPassword })).trim()
    if (!session) {
      throw new Error('Could not unlock Bitwarden vault. Check your master password.')
    }
    env.BW_SESSION = session
  }
  const raw = await runBW(bin, ['list', 'items'], env)
  const parsed = parseBitwardenJSON(raw)
  const imported = parsed.records.length ? store.import(parsed.records) : 0
  return { imported, failed: parsed.failed, skipped: parsed.records.length - imported }
}
