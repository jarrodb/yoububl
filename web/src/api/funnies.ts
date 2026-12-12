import { likeMeme, submitMeme, unlikeMeme } from '../client'
import type { LikeState, MemeSubmission } from '../client'
import { call } from './saved'
import type { Outcome } from './saved'

// Funnies: likes and submissions. The pages talk to this module only.

export type { LikeState, MemeSubmission }
export type SubmissionStatus = MemeSubmission['status']

export function like(id: string): Promise<Outcome<LikeState>> {
  return call(() => likeMeme({ path: { id } }))
}

export function unlike(id: string): Promise<Outcome<LikeState>> {
  return call(() => unlikeMeme({ path: { id } }))
}

export function submitToFunnies(id: string): Promise<Outcome<MemeSubmission>> {
  return call(() => submitMeme({ path: { id } }))
}

/** Where a submission stands, in words: "In review for Funnies", "In Funnies", or why it was declined. */
export function submissionLine(s: MemeSubmission): string {
  switch (s.status) {
    case 'pending':
      return 'In review for Funnies'
    case 'approved':
      return 'In Funnies'
    case 'rejected':
      return s.reason ? `Not accepted for Funnies: ${s.reason}` : 'Not accepted for Funnies'
  }
}
