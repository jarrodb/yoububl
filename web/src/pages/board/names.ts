export const NAME_MAX = 60

/** Why a board name will not do, or null when it will. */
export function checkName(raw: string): string | null {
  const name = raw.trim()
  if (name === '') return 'Give the board a name.'
  if (name.length > NAME_MAX) return `Use at most ${String(NAME_MAX)} characters.`
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u001f\u007f]/.test(name)) return 'Use letters, numbers and punctuation only.'
  return null
}
