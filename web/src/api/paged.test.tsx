import { act, renderHook, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { PageOf } from './paged'
import { usePaged } from './paged'

interface Pending {
  cursor: string | null
  resolve: (page: PageOf<string>) => void
  reject: () => void
}

/** A fetchPage whose answers the test gives by hand, in whatever order it likes. */
function controlled() {
  const calls: Pending[] = []
  const fetchPage = (cursor: string | null) =>
    new Promise<PageOf<string>>((resolve, reject) => {
      calls.push({ cursor, resolve, reject: () => {
        reject(new Error('down'))
      } })
    })
  const answer = async (index: number, page: PageOf<string>) => {
    await waitFor(() => {
      expect(calls.length).toBeGreaterThan(index)
    })
    await act(async () => {
      calls[index]?.resolve(page)
      await Promise.resolve()
    })
  }
  return { fetchPage, calls, answer }
}

const items = (r: { current: { state: { items: string[] } } }) => r.current.state.items

describe('usePaged', () => {
  it('loads the first page, then appends the next on more()', async () => {
    const c = controlled()
    const { result } = renderHook(() => usePaged(c.fetchPage))
    await c.answer(0, { items: ['a'], next_cursor: 'c2' })
    expect(items(result)).toEqual(['a'])
    act(() => {
      result.current.more()
    })
    await c.answer(1, { items: ['b'], next_cursor: null })
    await waitFor(() => {
      expect(items(result)).toEqual(['a', 'b'])
    })
    expect(c.calls[1]?.cursor).toBe('c2')
  })

  it('asks for the next page once however often more() is called', async () => {
    const c = controlled()
    const { result } = renderHook(() => usePaged(c.fetchPage))
    await c.answer(0, { items: ['a'], next_cursor: 'c2' })
    act(() => {
      result.current.more()
      result.current.more()
      result.current.more()
    })
    await c.answer(1, { items: ['b'], next_cursor: null })
    await waitFor(() => {
      expect(items(result)).toEqual(['a', 'b'])
    })
    expect(c.calls).toHaveLength(2)
  })

  it('a refresh that starts while More is loading waits for it, then refetches both pages', async () => {
    const c = controlled()
    const { result } = renderHook(() => usePaged(c.fetchPage))
    await c.answer(0, { items: ['a1'], next_cursor: 'c2' })
    act(() => {
      result.current.more()
    })
    await waitFor(() => {
      expect(c.calls).toHaveLength(2)
    })
    // The refresh is asked for while the page-two request is still out.
    let refreshed = Promise.resolve()
    act(() => {
      refreshed = result.current.refresh()
    })
    // It does not start its own requests yet.
    expect(c.calls).toHaveLength(2)
    await c.answer(1, { items: ['b1'], next_cursor: null })
    await waitFor(() => {
      expect(items(result)).toEqual(['a1', 'b1'])
    })
    // Now it runs, over both pages, and the appended page is not lost.
    await c.answer(2, { items: ['a2'], next_cursor: 'c2' })
    await c.answer(3, { items: ['b2'], next_cursor: null })
    await act(async () => {
      await refreshed
    })
    expect(items(result)).toEqual(['a2', 'b2'])
    expect(c.calls.map((x) => x.cursor)).toEqual([null, 'c2', null, 'c2'])
  })

  it('More asked for while a refresh is loading appends to the refreshed list, not the old one', async () => {
    const c = controlled()
    const { result } = renderHook(() => usePaged(c.fetchPage))
    await c.answer(0, { items: ['a1'], next_cursor: 'c2' })
    let refreshed = Promise.resolve()
    act(() => {
      refreshed = result.current.refresh()
    })
    await waitFor(() => {
      expect(c.calls).toHaveLength(2)
    })
    act(() => {
      result.current.more()
    })
    expect(c.calls).toHaveLength(2)
    await c.answer(1, { items: ['a2'], next_cursor: 'c2' })
    await act(async () => {
      await refreshed
    })
    expect(items(result)).toEqual(['a2'])
    // More runs on the refreshed list: it asks for the cursor that list ended on.
    await c.answer(2, { items: ['b'], next_cursor: null })
    await waitFor(() => {
      expect(items(result)).toEqual(['a2', 'b'])
    })
    expect(c.calls.map((x) => x.cursor)).toEqual([null, null, 'c2'])
  })

  it('keeps what is on screen when a refresh fails, and More still works after it', async () => {
    const c = controlled()
    const { result } = renderHook(() => usePaged(c.fetchPage))
    await c.answer(0, { items: ['a'], next_cursor: 'c2' })
    let refreshed = Promise.resolve()
    act(() => {
      refreshed = result.current.refresh()
    })
    await waitFor(() => {
      expect(c.calls).toHaveLength(2)
    })
    await act(async () => {
      c.calls[1]?.reject()
      await refreshed
    })
    expect(items(result)).toEqual(['a'])
    act(() => {
      result.current.more()
    })
    await c.answer(2, { items: ['b'], next_cursor: null })
    await waitFor(() => {
      expect(items(result)).toEqual(['a', 'b'])
    })
  })

  it('drops queued work when the list starts over', async () => {
    const c = controlled()
    const { result, rerender } = renderHook(({ f }) => usePaged(f), { initialProps: { f: c.fetchPage } })
    await c.answer(0, { items: ['a'], next_cursor: 'c2' })
    act(() => {
      result.current.more()
    })
    await waitFor(() => {
      expect(c.calls).toHaveLength(2)
    })
    act(() => {
      void result.current.refresh()
    })
    // A new fetchPage: the old list is over, and its waiting refresh must not run against the new one.
    const other = controlled()
    rerender({ f: other.fetchPage })
    await other.answer(0, { items: ['z'], next_cursor: null })
    await act(async () => {
      c.calls[1]?.resolve({ items: ['b'], next_cursor: null })
      await Promise.resolve()
    })
    await waitFor(() => {
      expect(items(result)).toEqual(['z'])
    })
    expect(c.calls).toHaveLength(2)
    expect(other.calls).toHaveLength(1)
  })
})
