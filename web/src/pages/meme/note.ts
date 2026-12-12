export const NOTE_MAX = 500

/** Why an appeal note will not do, or null when it will. */
export function checkNote(raw: string): string | null {
  const note = raw.trim()
  if (note === '') return 'Write a note for the moderator.'
  if (note.length > NOTE_MAX) return `Use at most ${String(NOTE_MAX)} characters.`
  return null
}
