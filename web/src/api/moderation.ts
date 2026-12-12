import {
  appealMeme,
  approveSubmission,
  decideAppeal,
  getModCounts,
  hideMeme,
  listModActions,
  listModAppeals,
  listModReports,
  listModSubmissions,
  listNotifications,
  markNotificationsRead,
  removeMeme as removeMemeAsMod,
  rejectSubmission,
  restoreMeme,
  suspendUser,
  unfeatureMeme,
  unsuspendUser,
} from '../client'
import type {
  MemeAppeal,
  MemeDetail,
  ModActionItem,
  ModActionList,
  ModAppealItem,
  ModAppealList,
  ModCounts,
  ModReportEntry,
  ModReportItem,
  ModReportList,
  ModSubmissionItem,
  ModSubmissionList,
  NotificationItem,
  NotificationList,
} from '../client'
import { call } from './saved'
import type { Outcome } from './saved'

// Moderation: the queues, the actions, the author's appeal, and notifications.
// The pages talk to this module only.

export type {
  MemeAppeal,
  MemeDetail,
  ModActionItem,
  ModAppealItem,
  ModCounts,
  ModReportEntry,
  ModReportItem,
  ModSubmissionItem,
  NotificationItem,
}

export type NotificationKind = NotificationItem['kind']
export type Decision = 'uphold' | 'reverse'

/** Whether a role may use the moderator pages. */
export function isModeratorRole(role: string | undefined): boolean {
  return role === 'moderator' || role === 'admin'
}

export function fetchModCounts(signal?: AbortSignal): Promise<Outcome<ModCounts>> {
  return call(() => getModCounts({ signal }))
}

export function fetchModSubmissions(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<ModSubmissionList>> {
  return call(() => listModSubmissions({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

export function fetchModReports(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<ModReportList>> {
  return call(() => listModReports({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

export function fetchModAppeals(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<ModAppealList>> {
  return call(() => listModAppeals({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

export function fetchModActions(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<ModActionList>> {
  return call(() => listModActions({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

export const approve = (submissionId: string): Promise<Outcome<void>> => call(() => approveSubmission({ path: { id: submissionId } }))

export const reject = (submissionId: string, reason: string): Promise<Outcome<void>> =>
  call(() => rejectSubmission({ path: { id: submissionId }, body: { reason } }))

export const hide = (memeId: string, reason: string): Promise<Outcome<void>> =>
  call(() => hideMeme({ path: { id: memeId }, body: { reason } }))

export const removeByMod = (memeId: string, reason: string): Promise<Outcome<void>> =>
  call(() => removeMemeAsMod({ path: { id: memeId }, body: { reason } }))

export const unfeature = (memeId: string, reason: string): Promise<Outcome<void>> =>
  call(() => unfeatureMeme({ path: { id: memeId }, body: { reason } }))

/** The status a meme can be restored from, as the moderator saw it. */
export type RestoreFrom = 'published' | 'hidden' | 'removed'

/**
 * Restores a hidden or removed meme, or dismisses the open reports on a
 * published one. `from` is the status the moderator saw: if the meme is in
 * another now, nothing is done and the answer is 409 stale with the status.
 */
export const restore = (memeId: string, from: RestoreFrom, reason: string): Promise<Outcome<void>> =>
  call(() => restoreMeme({ path: { id: memeId }, body: reason === '' ? { from } : { from, reason } }))

export const suspend = (handle: string, reason: string): Promise<Outcome<void>> =>
  call(() => suspendUser({ path: { handle }, body: { reason } }))

export const unsuspend = (handle: string, reason: string): Promise<Outcome<void>> =>
  call(() => unsuspendUser({ path: { handle }, body: reason === '' ? {} : { reason } }))

export const decide = (appealId: string, decision: Decision, reason: string): Promise<Outcome<void>> =>
  call(() => decideAppeal({ path: { id: appealId }, body: { decision, reason } }))

/** The author's appeal of the action they were shown, with a note. A newer action makes it 409 stale (superseded). */
export const appeal = (memeId: string, actionId: string, note: string): Promise<Outcome<MemeAppeal>> =>
  call(() => appealMeme({ path: { id: memeId }, body: { action_id: actionId, note } }))

export function fetchNotifications(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<NotificationList>> {
  return call(() => listNotifications({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

/** The most notification IDs one read request takes. */
export const READ_BATCH = 100

/** Marks these notifications read, in requests of at most 100; true when every one went through. */
export async function markRead(ids: readonly string[]): Promise<boolean> {
  for (let at = 0; at < ids.length; at += READ_BATCH) {
    const out = await call(() => markNotificationsRead({ body: { ids: ids.slice(at, at + READ_BATCH) } }))
    if (!out.ok) return false
  }
  return true
}
