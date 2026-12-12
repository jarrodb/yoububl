import { afterEach, describe, expect, it, vi } from 'vitest'
import { MAX_AGE_MS, clearDraft, parseDraft, peekDraft, stashDraft } from './draft'
import type { Draft } from './draft'

const draft: Draft = {
  texts: ['one', ''],
  added: [{ id: 3, kind: 'oval', style: 'balloon', box: [0.1, 0.2, 0.5, 0.4], tail: [0.2, 0.6], text: 'hey' }],
  parentId: 'abcd1234',
  from: 'abcd1234',
  entry: null,
  board: null,
  boardLocked: false,
}

describe('draft store', () => {
  afterEach(() => {
    sessionStorage.clear()
    vi.restoreAllMocks()
  })

  it('keeps a draft per panel until it is cleared', () => {
    expect(stashDraft('panel001', draft)).toBe(true)
    expect(peekDraft('panel001', 'abcd1234', null)).toEqual(draft)
    // Reading leaves it in place; the builder clears it once it has taken it.
    expect(peekDraft('panel001', 'abcd1234', null)).toEqual(draft)
    expect(peekDraft('panel002', 'abcd1234', null)).toBeNull()
    clearDraft('panel001', 'abcd1234', null)
    expect(peekDraft('panel001', 'abcd1234', null)).toBeNull()
  })

  it('offers a draft only to the remix it was made for', () => {
    stashDraft('panel001', draft)
    expect(peekDraft('panel001', 'abcd1234', null)).toEqual(draft)
    expect(peekDraft('panel001', 'other999', null)).toBeNull()
    expect(peekDraft('panel001', null, null)).toBeNull()
    stashDraft('panel001', { ...draft, parentId: null, from: null, entry: null, board: null, boardLocked: false })
    expect(peekDraft('panel001', null, null)).toMatchObject({ from: null })
    expect(peekDraft('panel001', 'abcd1234', null)).toBeNull()
  })

  it('clears only the draft made with the same from', () => {
    stashDraft('panel001', draft)
    clearDraft('panel001', 'other999', null)
    clearDraft('panel001', null, null)
    expect(peekDraft('panel001', 'abcd1234', null)).toEqual(draft)
    clearDraft('panel001', 'abcd1234', null)
    expect(peekDraft('panel001', 'abcd1234', null)).toBeNull()
  })

  it('offers a draft only to the ?board it was opened with', () => {
    stashDraft('panel001', draft)
    expect(peekDraft('panel001', 'abcd1234', null)).toEqual(draft)
    expect(peekDraft('panel001', 'abcd1234', 'brd00001')).toBeNull()
    stashDraft('panel001', { ...draft, entry: 'brd00001', board: 'brd00002' })
    // The destination chosen since stays in the draft; the entry point is what matches.
    expect(peekDraft('panel001', 'abcd1234', 'brd00001')).toMatchObject({ board: 'brd00002' })
    expect(peekDraft('panel001', 'abcd1234', null)).toBeNull()
    expect(peekDraft('panel001', 'abcd1234', 'brd00002')).toBeNull()
  })

  it('clears only the draft made with the same ?board', () => {
    stashDraft('panel001', { ...draft, entry: 'brd00001' })
    clearDraft('panel001', 'abcd1234', null)
    clearDraft('panel001', 'abcd1234', 'brd00002')
    expect(peekDraft('panel001', 'abcd1234', 'brd00001')).not.toBeNull()
    clearDraft('panel001', 'abcd1234', 'brd00001')
    expect(peekDraft('panel001', 'abcd1234', 'brd00001')).toBeNull()
  })

  it('clears a stored draft that no longer parses', () => {
    sessionStorage.setItem('yoububl:draft:panel001', '{broken')
    clearDraft('panel001', 'abcd1234', null)
    expect(sessionStorage.getItem('yoububl:draft:panel001')).toBeNull()
  })

  it('keeps the board and its lock', () => {
    const onBoard: Draft = { ...draft, board: 'brd00001', boardLocked: true }
    stashDraft('panel001', onBoard)
    expect(peekDraft('panel001', 'abcd1234', null)).toEqual(onBoard)
  })

  it('ignores a draft older than the limit and one from the future', () => {
    stashDraft('panel001', draft)
    const raw = sessionStorage.getItem('yoububl:draft:panel001')
    const at = (JSON.parse(raw ?? '{}') as { at: number }).at
    expect(parseDraft(raw, at + MAX_AGE_MS)).toEqual(draft)
    expect(parseDraft(raw, at + MAX_AGE_MS + 1)).toBeNull()
    expect(parseDraft(raw, at - 1)).toBeNull()
  })

  it('stores under the plan key', () => {
    stashDraft('panel001', draft)
    expect(sessionStorage.getItem('yoububl:draft:panel001')).not.toBeNull()
  })

  it.each([
    ['nothing', null],
    ['not JSON', '{'],
    ['an array', '[]'],
    ['no timestamp', JSON.stringify(draft)],
    ['no from', JSON.stringify({ texts: [], added: [], parentId: null, at: Date.now() })],
    ['no board', JSON.stringify({ texts: [], added: [], parentId: null, from: null, entry: null, boardLocked: false, at: Date.now() })],
    ['no entry', JSON.stringify({ texts: [], added: [], parentId: null, from: null, board: null, boardLocked: false, at: Date.now() })],
    ['an entry that is a number', JSON.stringify({ ...draft, at: Date.now(), entry: 4 })],
    ['a board that is a number', JSON.stringify({ ...draft, at: Date.now(), board: 4 })],
    ['a lock that is not a boolean', JSON.stringify({ ...draft, at: Date.now(), boardLocked: 'yes' })],
    ['a from that is a number', JSON.stringify({ ...draft, at: Date.now(), from: 4 })],
    ['texts that are not strings', JSON.stringify({ ...draft, at: Date.now(), texts: [1] })],
    ['a bubble with a bad kind', JSON.stringify({ ...draft, at: Date.now(), added: draft.added.map((b) => ({ ...b, kind: 'star' })) })],
    ['a bubble with a short box', JSON.stringify({ ...draft, at: Date.now(), added: draft.added.map((b) => ({ ...b, box: [0, 0, 1] })) })],
    ['a parent that is a number', JSON.stringify({ ...draft, at: Date.now(), parentId: 4 })],
  ])('refuses %s', (_name, raw) => {
    expect(parseDraft(raw)).toBeNull()
  })

  it('accepts a bubble with no tail and no parent', () => {
    const plain: Draft = { texts: [], added: draft.added.map((b) => ({ ...b, tail: null })), parentId: null, from: null, entry: null, board: null, boardLocked: false }
    expect(parseDraft(JSON.stringify({ ...plain, at: Date.now() }))).toEqual(plain)
  })

  it('survives blocked storage', () => {
    vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError')
    })
    vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new DOMException('blocked', 'SecurityError')
    })
    expect(stashDraft('panel001', draft)).toBe(false)
    expect(peekDraft('panel001', 'abcd1234', null)).toBeNull()
    expect(() => {
      clearDraft('panel001', null, null)
    }).not.toThrow()
  })
})
