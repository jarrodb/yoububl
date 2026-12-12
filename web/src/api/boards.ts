import {
  createBoard as postBoard,
  createBoardInvite,
  deleteBoard,
  getBoard,
  getInvite,
  joinInvite as postJoin,
  listBoardInvites,
  listBoardMembers,
  listBoardMemes,
  listMyBoards,
  removeBoardMember,
  revokeBoardInvite,
} from '../client'
import type { Board, BoardList, CreatedInvite, InvitePreview, InviteSummary, Member, MemberList, MemeDetailList } from '../client'
import { call } from './saved'
import type { Outcome } from './saved'

// Boards: groups of people who share memes among themselves. The pages talk
// to this module only, as with saved memes.

export type { Board, CreatedInvite, InvitePreview, InviteSummary, Member }
export type BoardRole = Board['role']
export type BoardPage = BoardList
export type InviteCreated = CreatedInvite
export type InviteItem = InviteSummary

export type InviteDays = 1 | 7 | 30
export const INVITE_DAYS: readonly InviteDays[] = [1, 7, 30]

export function createBoard(name: string): Promise<Outcome<Board>> {
  return call(() => postBoard({ body: { name } }))
}

export function fetchMyBoards(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<BoardPage>> {
  return call(() => listMyBoards({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

export function fetchBoard(id: string, signal?: AbortSignal): Promise<Outcome<Board>> {
  return call(() => getBoard({ path: { id }, signal }))
}

export function removeBoard(id: string): Promise<Outcome<void>> {
  return call(() => deleteBoard({ path: { id } }))
}

export function fetchMembers(id: string, signal?: AbortSignal): Promise<Outcome<MemberList>> {
  return call(() => listBoardMembers({ path: { id }, signal }))
}

/** The owner removes a member, or a member removes themself. */
export function removeMember(id: string, handle: string): Promise<Outcome<void>> {
  return call(() => removeBoardMember({ path: { id, handle } }))
}

export function createInvite(id: string, days: InviteDays): Promise<Outcome<InviteCreated>> {
  return call(() => createBoardInvite({ path: { id }, body: { expires_in_days: days } }))
}

export function fetchInvites(id: string, signal?: AbortSignal): Promise<Outcome<{ items: InviteItem[] | null }>> {
  return call(() => listBoardInvites({ path: { id }, signal }))
}

export function revokeInvite(id: string, inviteId: string): Promise<Outcome<void>> {
  return call(() => revokeBoardInvite({ path: { id, invite_id: inviteId } }))
}

export function previewInvite(token: string, signal?: AbortSignal): Promise<Outcome<InvitePreview>> {
  return call(() => getInvite({ path: { token }, signal }))
}

export function joinInvite(token: string): Promise<Outcome<Board>> {
  return call(() => postJoin({ path: { token } }))
}

export function fetchBoardMemes(
  id: string,
  cursor: string | null,
  limit: number,
  signal?: AbortSignal,
): Promise<Outcome<MemeDetailList>> {
  return call(() => listBoardMemes({ path: { id }, query: { cursor: cursor ?? undefined, limit }, signal }))
}

/** The board's page. */
export function boardPath(id: string): string {
  return `/b/${id}`
}
