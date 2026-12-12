import type { ApiProblem } from '../../api/saved'

/** The plain-words reason a report was refused. */
export function reportRefusal(problem: ApiProblem): string {
  switch (problem.code) {
    case 'account_too_new':
      return 'Accounts can report memes after they are 24 hours old.'
    case 'already_reported':
      return 'You already reported this meme.'
    case 'own_meme':
      return 'You cannot report your own meme.'
    case 'note_required':
      return 'Add a note when the reason is Other.'
  }
  if (problem.status === 401) return 'Your session ended. Sign in again, then report.'
  if (problem.status === 404) return 'This meme is no longer available.'
  if (problem.status === 0) return 'The report could not be sent. Check your connection.'
  return problem.detail ?? 'The report could not be sent. Try again.'
}
