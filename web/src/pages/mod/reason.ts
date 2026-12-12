export const REASON_MAX = 300

/** Why a reason will not do, or null when it will. Reasons are trimmed, 1 to 300 characters, with no control characters. */
export function checkReason(raw: string, required: boolean): string | null {
  const reason = raw.trim()
  if (reason === '') return required ? 'Give a reason.' : null
  if (reason.length > REASON_MAX) return `Use at most ${String(REASON_MAX)} characters.`
  // Line breaks and tabs are allowed in the field; other control characters are not.
  // eslint-disable-next-line no-control-regex
  if (/[\u0000-\u0008\u000b\u000c\u000e-\u001f\u007f]/.test(reason)) return 'Use letters, numbers and punctuation only.'
  return null
}
