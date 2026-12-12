import type { NotificationItem, NotificationKind } from '../../api/moderation'

const TEXT: Record<NotificationKind, string> = {
  submission_approved: 'Your meme is now in Funnies.',
  submission_rejected: 'Your meme was not accepted for Funnies.',
  meme_hidden: 'Your meme was hidden.',
  meme_removed: 'Your meme was removed.',
  meme_restored: 'Your meme is back.',
  meme_unfeatured: 'Your meme was taken out of Funnies.',
  appeal_upheld: 'Your appeal was decided: the decision stands.',
  appeal_reversed: 'Your appeal was accepted: the meme is back.',
  account_suspended: 'Your account was suspended.',
  account_unsuspended: 'Your account is active again.',
}

/** What a notification says, without its reason. */
export function notificationText(n: Pick<NotificationItem, 'kind'>): string {
  return TEXT[n.kind]
}
