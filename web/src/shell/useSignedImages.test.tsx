import { act, renderHook } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AWAY_MS, useRefetchOnReturn, useSignedImages } from './useSignedImages'

function leave() {
  act(() => {
    window.dispatchEvent(new Event('blur'))
  })
}

function back() {
  act(() => {
    window.dispatchEvent(new Event('focus'))
  })
}

describe('useRefetchOnReturn', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(new Date('2026-12-11T10:00:00Z'))
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('refetches when the window returns after the limit, not before', () => {
    const refetch = vi.fn()
    renderHook(() => {
      useRefetchOnReturn(refetch)
    })
    leave()
    vi.advanceTimersByTime(AWAY_MS - 1000)
    back()
    expect(refetch).not.toHaveBeenCalled()
    leave()
    vi.advanceTimersByTime(AWAY_MS)
    back()
    expect(refetch).toHaveBeenCalledTimes(1)
  })

  it('counts from the first leave, so a second blur does not reset the clock', () => {
    const refetch = vi.fn()
    renderHook(() => {
      useRefetchOnReturn(refetch)
    })
    leave()
    vi.advanceTimersByTime(AWAY_MS - 1000)
    leave()
    vi.advanceTimersByTime(2000)
    back()
    expect(refetch).toHaveBeenCalledTimes(1)
  })

  it('treats a tab that becomes visible as a return', () => {
    const refetch = vi.fn()
    renderHook(() => {
      useRefetchOnReturn(refetch)
    })
    const set = (state: DocumentVisibilityState) => {
      Object.defineProperty(document, 'visibilityState', { value: state, configurable: true })
      act(() => {
        document.dispatchEvent(new Event('visibilitychange'))
      })
    }
    set('hidden')
    vi.advanceTimersByTime(AWAY_MS)
    set('visible')
    expect(refetch).toHaveBeenCalledTimes(1)
  })

  it('ignores a focus with no leave before it, and stops listening on unmount', () => {
    const refetch = vi.fn()
    const { unmount } = renderHook(() => {
      useRefetchOnReturn(refetch)
    })
    back()
    expect(refetch).not.toHaveBeenCalled()
    unmount()
    leave()
    vi.advanceTimersByTime(AWAY_MS)
    back()
    expect(refetch).not.toHaveBeenCalled()
  })
})

describe('useSignedImages', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })
  afterEach(() => {
    vi.useRealTimers()
  })

  it('refetches once when an image fails, however many fail', () => {
    const refetch = vi.fn()
    const { result } = renderHook(() => useSignedImages(refetch))
    result.current()
    result.current()
    result.current()
    expect(refetch).toHaveBeenCalledTimes(1)
  })

  it('answers whether it asked for fresh URLs: true the first time, false after', () => {
    const { result } = renderHook(() => useSignedImages(vi.fn()))
    expect([result.current(), result.current(), result.current()]).toEqual([true, false, false])
  })

  it('allows another refetch for a failure after fresh URLs arrive on return', () => {
    const refetch = vi.fn()
    const { result } = renderHook(() => useSignedImages(refetch))
    result.current()
    leave()
    vi.advanceTimersByTime(AWAY_MS)
    back()
    expect(refetch).toHaveBeenCalledTimes(2)
    result.current()
    expect(refetch).toHaveBeenCalledTimes(3)
  })

  it('calls the latest refetch', () => {
    const first = vi.fn()
    const second = vi.fn()
    const { result, rerender } = renderHook(({ fn }) => useSignedImages(fn), { initialProps: { fn: first } })
    rerender({ fn: second })
    result.current()
    expect(first).not.toHaveBeenCalled()
    expect(second).toHaveBeenCalledTimes(1)
  })
})
