// Spots credentials in text the person is about to send. Mirrors
// backend/internal/redact/redact.go, tightened so hashes, IDs, code and base64
// data stay quiet.

const START = '(?<![A-Za-z0-9_-])'
// Keys whose prefix could also occur inside a base64 run.
const BARE = '(?<![A-Za-z0-9+/_-])'
const HAS_DIGIT = '(?=[A-Za-z0-9_-]*\\d)'
// A named value counts only when it mixes letters and digits and is neither a
// UUID nor a hex hash.
const VALUE = String.raw`(?![0-9a-fA-F-]+(?![A-Za-z0-9_+/=~-]))(?=[A-Za-z_+/=~-]*\d)(?=[0-9_+/=~-]*[A-Za-z])([A-Za-z0-9_+/=~-]{12,})(?![A-Za-z0-9_+/=~.(-])`

const PATTERNS: [kind: string, source: string][] = [
  ['Private key', String.raw`-----BEGIN [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----(?:[\s\S]*?-----END [A-Z0-9 ]*PRIVATE KEY(?: BLOCK)?-----|[\s\S]*)`],
  ['JWT', `${START}eyJ[A-Za-z0-9_-]{8,}\\.eyJ[A-Za-z0-9_-]{4,}\\.[A-Za-z0-9_-]{8,}`],
  ['API key', `${START}sk-${HAS_DIGIT}[A-Za-z0-9_-]{20,}`],
  ['API key', `${START}[sr]k_(?:live|test)_[A-Za-z0-9]{16,}`],
  ['GitHub token', `${START}(?:gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,})`],
  ['Slack token', `${START}xox[abprs]-${HAS_DIGIT}[A-Za-z0-9-]{10,}`],
  ['AWS access key', `${BARE}(?:AKIA|ASIA)[0-9A-Z]{16}(?![A-Za-z0-9+/])`],
  ['Google key or token', `${BARE}(?:AIza[0-9A-Za-z_-]{30,}|ya29\\.[A-Za-z0-9._-]{20,}|1//0[A-Za-z0-9._-]{20,})`],
  ['Bearer token', `[Bb]earer\\s+${VALUE}`],
  ['Secret', `(?:api[_-]?key|password|passwd|secret|token)["']?\\s*[=:]\\s*["']?${VALUE}`],
]

export interface FoundSecret {
  kind: string
  /** safe to show */
  masked: string
  start: number
  end: number
}

export function findSecrets(text: string): FoundSecret[] {
  const found: FoundSecret[] = []
  for (const [kind, source] of PATTERNS) {
    // Named values match case-insensitively; key prefixes are case-sensitive.
    for (const match of text.matchAll(new RegExp(source, kind === 'Secret' ? 'gi' : 'g'))) {
      const value = match[1] ?? match[0]
      const start = match.index + match[0].lastIndexOf(value)
      const end = start + value.length
      if (found.some((other) => start < other.end && end > other.start)) continue
      const masked = kind === 'Private key' ? value.split('\n')[0]! : `${value.slice(0, 4)}••••${value.slice(-2)}`
      found.push({ kind, masked, start, end })
    }
  }
  return found.sort((a, b) => a.start - b.start)
}

export const hasSecret = (text: string): boolean => findSecrets(text).length > 0

export function removeSecrets(text: string): string {
  return findSecrets(text).reduceRight((out, { start, end }) => out.slice(0, start) + out.slice(end), text)
}
