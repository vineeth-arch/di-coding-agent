/* global Bun */
import { expect, test } from 'bun:test'
import { draws, mountMessage } from './fixtures/markdownHarness.mjs'
import { markdownSplitter } from './markdownBlocks'

// The drawn tree as markup, without the marks that fade streamed words in.
function markup(node) {
  if (node.nodeType === 3) return node.nodeValue
  if (node.nodeType !== 1) return ''
  const inner = node.childNodes.map(markup).join('')
  const { 'data-reveal': reveal, ...attributes } = node.attributes
  if (node.tagName === 'SPAN' && reveal !== undefined && !Object.keys(attributes).length) return inner
  return `<${node.tagName} ${JSON.stringify(attributes)} ${JSON.stringify(node.style)}>${inner}</${node.tagName}>`
}
const picture = (message) => markup(message.container).replace(/\n+/g, '\n')

const CASES = {
  'open code fence': 'Intro\n\n```ts\nconst a = 1\n\n## not a heading\n\n- not a list\n',
  'list over blank lines': 'Steps:\n\n1. one\n\n2. two\n\n   more of two\n\n3. three\n\n- a\n\n- b\n\n  ```\n  code\n  ```\n\nAfter.',
  'table being typed': 'Totals\n\n| name | value |\n| --- | --- |\n| a | 1 |\n| b | 2 |\n\nDone.',
  'reference links defined later': 'See [the docs][d] and [other].\n\nMore text.\n\n[d]: https://example.com/d\n[other]: https://example.com/o\n\nEnd.',
  'footnotes defined later': 'A claim.[^1]\n\nMore.\n\n[^1]: The source.\n\nEnd.',
  'definition inside a quote': 'See [x].\n\n> [x]: https://example.com\n\nEnd.',
  'HTML blocks': 'Before\n\n<div>\n  <b>raw</b>\n</div>\n\n<!-- note -->\n\nAfter',
  'nested quotes': '> one\n> > two\n\n> three\nlazy line\n\n> - item\n>\n> - item\n\nOut.',
  'setext headings': 'Title\n=====\n\nSub\n---\n\nText\nmore\n---\n\n***\n\nEnd',
  'repeated headings': '## Plan\n\none\n\n## Plan\n\n> ## Plan\n\n## Plan-1\n\n[jump](#plan-2)\n',
  'math over blank lines': 'Let \\[\na = 1\n\nb = 2\n\\] hold, and \\(x\\).\n\n$$\nc\n\nd\n$$\n\n`\\[` in code.\n\nEnd.',
  'indented code and breaks': '    code\n\n    more code\n\ntext  \nbroken\n\n---\nafter',
  'long single block': Array.from({ length: 80 }, (_, i) => `line ${i} of one **paragraph** with \`code\``).join('\n'),
}

const prefixes = (text, size) => Array.from({ length: Math.ceil(text.length / size) }, (_, i) => text.slice(0, (i + 1) * size))

test('a streamed reply ends as the same picture as a finished one', async () => {
  for (const [name, text] of Object.entries(CASES)) {
    const streamed = await mountMessage()
    for (const prefix of prefixes(text, name === 'long single block' ? 97 : 3)) streamed.show(prefix)
    const finished = await mountMessage()
    finished.show(text)
    expect([name, picture(streamed)]).toEqual([name, picture(finished)])
    streamed.unmount()
    finished.unmount()
  }
}, 30000)

test('splitting as text arrives matches splitting it at once', () => {
  for (const text of Object.values(CASES)) {
    const split = markdownSplitter()
    for (const prefix of prefixes(text, 1)) {
      const blocks = split(prefix)
      expect(blocks.map((block) => block.text).join('').replace(/\s/g, '')).toBe(prefix.replace(/\s/g, ''))
      // A definition keeps growing text whole, which draws the same.
      if (blocks.length > 1) expect(blocks).toEqual(markdownSplitter()(prefix))
    }
  }
}, 30000)

test('text replaced or edited while shown is redrawn as written', async () => {
  const message = await mountMessage()
  message.show('# One\n\nfirst')
  message.show('# One\n\nfirst\n\nsecond\n\nthird\n\nfourth')
  for (const text of ['# One\n\nFIRST\n\nsecond\n\nthird\n\nfourth', 'Entirely different.\n\n- now', '# One']) {
    message.show(text)
    const finished = await mountMessage()
    finished.show(text)
    expect(picture(message)).toBe(picture(finished))
    finished.unmount()
  }
  message.unmount()
})

test('finished blocks are not drawn again', async () => {
  const finished = Array.from({ length: 30 }, (_, i) => `## Part ${i}\n\nText ${i}.`).join('\n\n')
  const message = await mountMessage()
  message.show(finished)
  message.show(`${finished}\n\nThe`)
  // Selection and find highlights live on these nodes, so they must survive.
  const first = message.container.firstChild.firstChild
  draws.length = 0
  message.show(`${finished}\n\nThe last`)
  expect(draws).toEqual(['The last'.length])
  draws.length = 0
  message.show(`${finished}\n\nThe last\n\nNext`)
  expect(draws).toEqual(['Next'.length])
  draws.length = 0
  message.show(`${finished}\n\nThe last\n\nNext`)
  // The stream settles once nothing has arrived for a while.
  await Bun.sleep(1700)
  expect(message.container.textContent).toContain('Next')
  expect(draws).toEqual([])
  expect(message.container.firstChild.firstChild).toBe(first)
  message.unmount()
})
