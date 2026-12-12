import type { Board, Member } from '../api/boards'
import type { MemeDetail } from '../api/saved'

export function board(over: Partial<Board> = {}): Board {
  return {
    id: 'brd00001',
    name: 'Friday strips',
    role: 'owner',
    owner: { handle: 'ada' },
    member_count: 3,
    created_at: '2026-12-11T10:00:00Z',
    ...over,
  }
}

export function member(handle: string, over: Partial<Member> = {}): Member {
  return { handle, role: 'member', joined_at: '2026-12-11T11:00:00Z', ...over }
}

/** A published, available meme; add board for one saved to a board. */
export function meme(over: Partial<MemeDetail> = {}): MemeDetail {
  return {
    id: 'meme0001',
    image: '/api/v1/memes/meme0001/image?v=abc',
    width: 800,
    height: 600,
    source: { id: 'abcd1234', title: 'Mutt and Jeff', artist: 'Bud Fisher', circa_year: 1922, source_url: '' },
    content: { version: 2, areas: [{ area_id: 'a1', text: 'a line' }], added: [] },
    author: { handle: 'ada' },
    parent_id: null,
    featured: false,
    available: true,
    image_available: true,
    board: null,
    likes: 0,
    liked: false,
    submission: null,
    moderation: null,
    mine: false,
    status: 'published',
    hidden_reason: null,
    created_at: '2026-12-11T10:00:00Z',
    ...over,
  }
}
