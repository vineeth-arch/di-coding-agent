import { expect, test } from 'bun:test'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'

// new URL(..., import.meta.url).pathname keeps %20 etc., so every path built that way
// breaks when the checkout lives under a directory with spaces. Use fileURLToPath.
const root = fileURLToPath(new URL('../..', import.meta.url))
const pattern = /new\s+(?:globalThis\.)?URL\([^;]*import\.meta\.url\)\.pathname/

function* sources(dir) {
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules' || entry.name.startsWith('.')) continue
    const path = join(dir, entry.name)
    if (entry.isDirectory()) yield* sources(path)
    else if (/\.(m?js|tsx?)$/.test(entry.name)) yield path
  }
}

test('no source builds file paths from import.meta.url via .pathname', () => {
  const self = fileURLToPath(import.meta.url)
  const offenders = [...sources(join(root, 'src')), ...sources(join(root, 'scripts'))]
    .filter((file) => file !== self && pattern.test(readFileSync(file, 'utf8')))
    .map((file) => file.slice(root.length))
  expect(offenders).toEqual([])
})
