import type { MemeDetail } from '../../api/saved'

/** Every line of text on a meme, bubbles first and then the added ones. */
export function memeLines(m: MemeDetail): string[] {
  return [...(m.content.areas ?? []).map((a) => a.text), ...(m.content.added ?? []).map((b) => b.text)].map((t) => t.trim()).filter((t) => t !== '')
}

export function formatWhen(iso: string): string {
  return new Date(iso).toLocaleString(undefined, { dateStyle: 'medium', timeStyle: 'short' })
}

/** "less than a day old", "3 days old", from an account's creation time. */
export function accountAge(iso: string, now: number = Date.now()): string {
  const days = Math.floor((now - new Date(iso).getTime()) / 86_400_000)
  if (days < 1) return 'less than a day old'
  return days === 1 ? '1 day old' : `${String(days)} days old`
}
