import type { Language, Token } from './syntax'
import { tokenize } from './tokenize'

export interface ColorRequest {
  id: number
  lines: string[]
  language: Language
}
export type ColorReply = { id: number; lines: Token[][] } | { id: number; failed: string }

export async function answer({ data }: MessageEvent<ColorRequest>): Promise<void> {
  const { id, lines, language } = data
  let reply: ColorReply
  try {
    reply = { id, lines: await tokenize(lines, language) }
  } catch (reason) {
    reply = { id, failed: String(reason) }
  }
  self.postMessage(reply)
}
