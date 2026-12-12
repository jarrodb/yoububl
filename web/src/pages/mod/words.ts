import type { ApiProblem } from '../../api/saved'

const STATES: Record<string, string> = {
  hidden: 'already hidden',
  removed: 'already removed',
  published: 'published',
  pending: 'still pending',
  approved: 'already approved',
  rejected: 'already rejected',
  suspended: 'already suspended',
  active: 'not suspended',
  meme_gone: 'gone',
  unavailable: 'no longer available',
  upheld: 'already decided',
  reversed: 'already decided',
}

/** The status line for a 409 stale: another moderator got there first, or the item changed. */
export function staleLine(problem: ApiProblem): string {
  const state = problem.state ? (STATES[problem.state] ?? problem.state) : null
  return state ? `That item changed while you looked: it is ${state}. The list is up to date now.` : 'That item changed while you looked. The list is up to date now.'
}

/** Words for a refusal that is not stale. */
export function modRefusal(problem: ApiProblem): string | null {
  switch (problem.code) {
    case 'not_moderator':
      return 'Only moderators can do that.'
    case 'suspended':
      return 'Your account is suspended, so you cannot moderate.'
    case 'protected_user':
      return 'Moderators and admins cannot be suspended.'
    case 'bad_reason':
      return 'Give a reason of 1 to 300 characters.'
    case 'not_found':
      return 'That is gone.'
  }
  return null
}
