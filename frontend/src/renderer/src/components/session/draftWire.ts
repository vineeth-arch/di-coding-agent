import type { InlineToken } from './composerTokens'
import { decodeMentions, encodeMention } from './mentionCodec'

// fromWire parses message text with encoded mentions back into the editor
// model: plain display text plus the token map keyed by display.
export function fromWire(wire: string): { text: string; tokens: Map<string, InlineToken> } {
  const tokens = new Map<string, InlineToken>()
  let text = ''
  for (const segment of decodeMentions(wire)) {
    text += segment.text
    if (segment.mention) {
      tokens.set(segment.text, {
        trigger: segment.mention.sigil,
        display: segment.text,
        expansion: encodeMention(segment.mention.sigil, segment.mention.name, segment.mention.target),
      })
    }
  }
  return { text, tokens }
}
