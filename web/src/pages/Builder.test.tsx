import { act, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import type { AddedBubble, LetteredArea } from '../render/protocol'
import { stubApi } from '../test/api'
import { Builder } from './Builder'

const mocks = vi.hoisted(() => ({
  letter: vi.fn<(id: number, texts: string[], added: AddedBubble[]) => Promise<{ rgba: Uint8ClampedArray; areas: LetteredArea[] }>>(),
}))

vi.mock('../render/renderer', () => ({
  Renderer: class {
    prepare() {
      return Promise.resolve({ id: 1, areas: [{ box: [0.1, 0.1, 0.4, 0.3], leak: false }] })
    }
    letter(id: number, texts: string[], added: AddedBubble[]) {
      return mocks.letter(id, texts, added)
    }
    release() {
      return undefined
    }
    terminate() {
      return undefined
    }
  },
}))

const area = (over: Partial<LetteredArea> = {}): LetteredArea => ({ size: 12, lines: null, overflow: false, leak: false, ...over })

const source = {
  id: 'abcd1234',
  title: 'Mutt and Jeff',
  artist: 'Bud Fisher',
  circa_year: 1922,
  rights: 'public_domain',
  source_url: '',
  width: 640,
  height: 480,
  image: '/api/v1/sources/abcd1234/image',
  thumb: '/api/v1/sources/abcd1234/thumb',
  areas: [{ id: 'a1', kind: 'speech', order: 0, seed: [0.2, 0.2], tolerance: 10 }],
}

function lastAdded(): AddedBubble[] {
  return mocks.letter.mock.lastCall?.[2] ?? []
}

async function openBuilder() {
  render(
    <MemoryRouter initialEntries={['/make/abcd1234']}>
      <Routes>
        <Route path="/make/:id" element={<Builder />} />
      </Routes>
    </MemoryRouter>,
  )
  await waitFor(() => {
    expect(screen.getByRole('button', { name: 'Cover' })).toBeEnabled()
  })
}

describe('Builder added bubbles', () => {
  beforeEach(() => {
    stubApi((r) => (r.path === '/api/v1/sources/abcd1234' ? Response.json(source) : undefined))
    const inner = fetch
    // The panel image is fetched by path; the API stub reads Request objects.
    vi.stubGlobal('fetch', (input: string | Request) => (typeof input === 'string' ? Promise.resolve(new Response('png')) : inner(input)))
    vi.stubGlobal('createImageBitmap', () => Promise.resolve({ width: 640, height: 480 }))
    vi.stubGlobal(
      'OffscreenCanvas',
      class {
        getContext() {
          return { drawImage: () => undefined, getImageData: () => ({ data: new Uint8ClampedArray(4), width: 640, height: 480 }) }
        }
      },
    )
    vi.stubGlobal(
      'ImageData',
      class {
        constructor(public data: Uint8ClampedArray) {}
      },
    )
    vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockReturnValue({
      putImageData: () => undefined,
    } as unknown as CanvasRenderingContext2D)
    mocks.letter.mockReset()
    mocks.letter.mockImplementation((_id, _texts, added) =>
      Promise.resolve({ rgba: new Uint8ClampedArray(4), areas: [area(), ...added.map(() => area())] }),
    )
  })

  afterEach(() => {
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  it('adds a balloon, a box and a cover with the right shape, style and tail', async () => {
    await openBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Balloon' }))
    await userEvent.click(screen.getByRole('button', { name: 'Box' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
    await waitFor(() => {
      expect(lastAdded()).toHaveLength(3)
    })
    const [balloon, box, cover] = lastAdded()
    expect(balloon).toMatchObject({ kind: 'oval', style: 'balloon' })
    expect(balloon?.tail).toBeDefined()
    expect(box).toMatchObject({ kind: 'box', style: 'balloon' })
    expect(box?.tail).toBeUndefined()
    expect(cover).toMatchObject({ kind: 'box', style: 'blend' })
    expect(cover?.tail).toBeUndefined()
    expect(screen.getByRole('button', { name: 'Added bubble 3' })).toBeInTheDocument()
  })

  it('focuses the new bubble field and selects it', async () => {
    await openBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
    expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toHaveFocus()
    expect(screen.getByRole('button', { name: 'Added bubble 1' })).toHaveAttribute('aria-pressed', 'true')
    expect(document.querySelectorAll('.added-handle[data-corner]')).toHaveLength(4)
    // A blend has no tail handle.
    expect(document.querySelector('.added-handle-tail')).toBeNull()
  })

  it('shows corner and tail handles for a selected balloon', async () => {
    await openBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Balloon' }))
    expect(document.querySelectorAll('.added-handle[data-corner]')).toHaveLength(4)
    expect(document.querySelector('.added-handle-tail')).not.toBeNull()
  })

  it('disables Add at eight', async () => {
    await openBuilder()
    for (let i = 0; i < 8; i++) await userEvent.click(screen.getByRole('button', { name: 'Box' }))
    expect(screen.getByRole('button', { name: 'Box' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Balloon' })).toBeDisabled()
    expect(screen.getByRole('button', { name: 'Cover' })).toBeDisabled()
  })

  it('sends typed text to the renderer', async () => {
    await openBuilder()
    await userEvent.click(screen.getByRole('button', { name: 'Balloon' }))
    await userEvent.keyboard('Hello there')
    await waitFor(() => {
      expect(lastAdded()[0]?.text).toBe('Hello there')
    })
  })

  describe('per-bubble controls', () => {
    it('changes shape and style, and drops the tail for blend', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Balloon' }))
      const shape = screen.getByRole('radiogroup', { name: 'Shape' })
      await userEvent.click(within(shape).getByRole('radio', { name: 'Box' }))
      await waitFor(() => {
        expect(lastAdded()[0]?.kind).toBe('box')
      })
      const style = screen.getByRole('radiogroup', { name: 'Style' })
      await userEvent.click(within(style).getByRole('radio', { name: 'Blend' }))
      await waitFor(() => {
        expect(lastAdded()[0]).toMatchObject({ style: 'blend' })
      })
      expect(lastAdded()[0]?.tail).toBeUndefined()
      expect(screen.queryByRole('switch', { name: 'Tail' })).not.toBeInTheDocument()
    })

    it('toggles the tail for a balloon', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      const tail = screen.getByRole('switch', { name: 'Tail' })
      expect(tail).not.toBeChecked()
      await userEvent.click(tail)
      await waitFor(() => {
        expect(lastAdded()[0]?.tail).toBeDefined()
      })
      await userEvent.click(tail)
      await waitFor(() => {
        expect(lastAdded()[0]?.tail).toBeUndefined()
      })
    })

    it('removes a bubble', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      await userEvent.click(screen.getByRole('button', { name: 'Remove added bubble 1' }))
      expect(screen.queryByRole('button', { name: 'Added bubble 1' })).not.toBeInTheDocument()
      await waitFor(() => {
        expect(lastAdded()).toHaveLength(0)
      })
    })
  })

  describe('busy hint', () => {
    beforeEach(() => {
      mocks.letter.mockImplementation((_id, _texts, added) =>
        Promise.resolve({
          rgba: new Uint8ClampedArray(4),
          areas: [area(), ...added.map((a) => area({ busy: a.style === 'blend', overflow: a.text.length > 3 }))],
        }),
      )
    })

    it('offers a balloon for a busy blend and applies it', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
      expect(await screen.findByText('The art behind this is busy. Balloon style will look cleaner.')).toBeInTheDocument()
      await userEvent.click(screen.getByRole('button', { name: 'Use balloon' }))
      expect(screen.getByRole('radio', { name: 'Balloon' })).toBeChecked()
      await waitFor(() => {
        expect(lastAdded()[0]?.style).toBe('balloon')
      })
      await waitFor(() => {
        expect(screen.queryByText(/The art behind this is busy/)).not.toBeInTheDocument()
      })
    })

    it('does not show it for a balloon', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      await waitFor(() => {
        expect(lastAdded()).toHaveLength(1)
      })
      expect(screen.queryByText(/The art behind this is busy/)).not.toBeInTheDocument()
    })

    it('reports an overflowing added bubble', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      await userEvent.keyboard('too long')
      expect(await screen.findByText('This bubble is full.')).toBeInTheDocument()
    })
  })

  describe('keyboard', () => {
    function focusOverlay(name: string) {
      const hit = screen.getByRole('button', { name })
      hit.focus()
      return hit
    }

    it('moves 1% per arrow and 5% with Shift', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
      await waitFor(() => {
        expect(lastAdded()).toHaveLength(1)
      })
      const start = lastAdded()[0]?.box ?? [0, 0, 0, 0]
      const hit = focusOverlay('Added bubble 1')
      await userEvent.keyboard('{ArrowRight}')
      expect(hit.style.left).toBe(`${(start[0] + 0.01) * 100}%`)
      await userEvent.keyboard('{ArrowDown}')
      expect(hit.style.top).toBe(`${(start[1] + 0.01) * 100}%`)
      await userEvent.keyboard('{Shift>}{ArrowLeft}{/Shift}')
      expect(hit.style.left).toBe(`${(start[0] + 0.01 - 0.05) * 100}%`)
      await waitFor(() => {
        const box = lastAdded()[0]?.box
        expect(box?.[0]).toBeCloseTo(start[0] + 0.01 - 0.05)
        expect(box?.[1]).toBeCloseTo(start[1] + 0.01)
      })
    })

    it('stops at the edge of the panel', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
      const hit = focusOverlay('Added bubble 1')
      await userEvent.keyboard('{Shift>}{ArrowLeft>7/}{/Shift}')
      expect(hit.style.left).toBe('0%')
    })

    it('deletes with Delete and Backspace and returns focus to Add', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      focusOverlay('Added bubble 2')
      await userEvent.keyboard('{Delete}')
      expect(screen.queryByRole('button', { name: 'Added bubble 2' })).not.toBeInTheDocument()
      expect(screen.getByRole('button', { name: 'Balloon' })).toHaveFocus()
      focusOverlay('Added bubble 1')
      await userEvent.keyboard('{Backspace}')
      expect(screen.queryByRole('button', { name: 'Added bubble 1' })).not.toBeInTheDocument()
      await waitFor(() => {
        expect(lastAdded()).toHaveLength(0)
      })
    })

    it('does not delete a bubble when Backspace is pressed in its text field', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      await userEvent.keyboard('ab{Backspace}')
      expect(screen.getByRole('button', { name: 'Added bubble 1' })).toBeInTheDocument()
      expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toHaveValue('a')
    })

    it('selects a bubble when its button takes focus', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      const first = screen.getByRole('button', { name: 'Added bubble 1' })
      expect(first).toHaveAttribute('aria-pressed', 'false')
      act(() => {
        focusOverlay('Added bubble 1')
      })
      expect(first).toHaveAttribute('aria-pressed', 'true')
      expect(screen.getByRole('button', { name: 'Added bubble 2' })).toHaveAttribute('aria-pressed', 'false')
    })

    it('deselects with Escape', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      const hit = screen.getByRole('button', { name: 'Added bubble 1' })
      expect(hit).toHaveAttribute('aria-pressed', 'true')
      await userEvent.keyboard('{Escape}')
      expect(hit).toHaveAttribute('aria-pressed', 'false')
      expect(document.querySelectorAll('.added-handle')).toHaveLength(0)
    })

    it('activates the text field with Enter', async () => {
      await openBuilder()
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      await userEvent.keyboard('{Escape}')
      focusOverlay('Added bubble 1')
      await userEvent.keyboard('{Enter}')
      expect(screen.getByLabelText('Added bubble 1', { selector: 'textarea' })).toHaveFocus()
    })
  })

  describe('download', () => {
    it('waits for the canvas to show the current bubbles', async () => {
      let release: () => void = () => undefined
      await openBuilder()
      await waitFor(() => {
        expect(mocks.letter).toHaveBeenCalled()
      })
      await userEvent.click(screen.getByRole('button', { name: 'Cover' }))
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Download' })).toBeEnabled()
      })
      mocks.letter.mockImplementationOnce(
        () =>
          new Promise((resolve) => {
            release = () => {
              resolve({ rgba: new Uint8ClampedArray(4), areas: [area(), area()] })
            }
          }),
      )
      await userEvent.click(screen.getByRole('button', { name: 'Box' }))
      expect(screen.getByRole('button', { name: 'Download' })).toBeDisabled()
      await waitFor(() => {
        expect(mocks.letter).toHaveBeenCalledTimes(3)
      })
      release()
      await waitFor(() => {
        expect(screen.getByRole('button', { name: 'Download' })).toBeEnabled()
      })
    })

    it('stays off with no text and no bubbles', async () => {
      await openBuilder()
      await waitFor(() => {
        expect(mocks.letter).toHaveBeenCalled()
      })
      expect(screen.getByRole('button', { name: 'Download' })).toBeDisabled()
    })
  })
})
