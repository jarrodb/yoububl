import type { ApiProblem } from '../api/saved'

/** Why a like or unlike was refused, in words. */
export function likeRefusal(problem: ApiProblem): string {
  switch (problem.code) {
    case 'own_meme':
      return 'You cannot like your own meme.'
    case 'like_limit':
      return 'You have liked as many memes as one day allows. Try again tomorrow.'
    case 'suspended':
      return 'Your account is suspended, so you can only remove likes.'
  }
  if (problem.status === 404) return 'This meme is not in Funnies.'
  if (problem.status === 401) return 'Your session ended. Sign in again, then like.'
  if (problem.status === 0) return 'The like did not go through. Check your connection.'
  return problem.detail ?? 'The like did not go through. Try again.'
}
