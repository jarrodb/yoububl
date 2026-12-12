import type { ApiProblem } from '../../api/saved'

/** The Funnies filter's own sentence, used when the server's detail is missing. */
export const FILTERED = 'Funnies does not take that wording. Change it and save a new meme.'

/** Why a submission was refused, in words. */
export function submitRefusal(problem: ApiProblem): string {
  switch (problem.code) {
    case 'suspended':
      return 'Your account is suspended, so you cannot submit.'
    case 'account_too_new':
      return 'Accounts can submit to Funnies after they are 24 hours old.'
    case 'not_author':
      return 'Only the person who made a meme can submit it.'
    case 'already_featured':
      return 'This meme is already in Funnies.'
    case 'already_submitted':
      return 'This meme was already submitted.'
    case 'rejected':
      return 'This meme was not accepted, and a meme can be submitted once.'
    case 'board_meme':
      return 'A meme saved to a board cannot go to Funnies.'
    case 'not_published':
      return 'Only a published meme can be submitted.'
    case 'filtered':
      return problem.detail ?? FILTERED
    case 'submit_limit':
      return 'You have submitted 3 memes today. Try again tomorrow.'
  }
  if (problem.status === 404) return 'This meme is no longer available.'
  if (problem.status === 401) return 'Your session ended. Sign in again, then submit.'
  if (problem.status === 0) return 'The submission did not go through. Check your connection.'
  return problem.detail ?? 'The submission did not go through. Try again.'
}

/** Refusals that mean the page is out of date: the meme's own state is fetched again. */
export const STALE_CODES: readonly string[] = ['already_featured', 'already_submitted', 'rejected']
