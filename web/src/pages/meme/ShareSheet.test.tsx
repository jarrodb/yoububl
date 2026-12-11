import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ShareSheet } from './ShareSheet'

function setNavigator(name: 'share' | 'clipboard', value: unknown) {
  Object.defineProperty(navigator, name, { value, configurable: true, writable: true })
}

describe('ShareSheet', () => {
  afterEach(() => {
    Reflect.deleteProperty(navigator, 'share')
    vi.restoreAllMocks()
  })

  it('shows the link and offers Copy link and Download, with no Share where the browser has none', () => {
    render(<ShareSheet id="meme0001" image="/api/v1/memes/meme0001/image?v=abc" />)
    expect(screen.getByLabelText('Link')).toHaveValue(`${window.location.origin}/m/meme0001`)
    expect(screen.getByRole('button', { name: 'Copy link' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Download' })).toHaveAttribute('href', '/api/v1/memes/meme0001/image?v=abc')
    expect(screen.getByRole('link', { name: 'Download' })).toHaveAttribute('download', 'yoububl-meme0001.png')
    expect(screen.queryByRole('button', { name: 'Share with an app' })).not.toBeInTheDocument()
  })

  it('copies the link and says Copied', async () => {
    const user = userEvent.setup()
    render(<ShareSheet id="meme0001" image="/i" />)
    await user.click(screen.getByRole('button', { name: 'Copy link' }))
    expect(await screen.findByRole('button', { name: 'Copied' })).toBeInTheDocument()
    expect(screen.getByRole('status')).toHaveTextContent('Link copied.')
    expect(await navigator.clipboard.readText()).toBe(`${window.location.origin}/m/meme0001`)
  })

  it('selects the link for a manual copy when the clipboard refuses', async () => {
    const user = userEvent.setup()
    setNavigator('clipboard', { writeText: () => Promise.reject(new DOMException('denied', 'NotAllowedError')) })
    render(<ShareSheet id="meme0001" image="/i" />)
    await user.click(screen.getByRole('button', { name: 'Copy link' }))
    expect(await screen.findByRole('status')).toHaveTextContent('copy it by hand')
    expect(screen.getByLabelText('Link')).toHaveFocus()
  })

  it('hands the title and link to the system share sheet', async () => {
    const share = vi.fn(() => Promise.resolve())
    setNavigator('share', share)
    render(<ShareSheet id="meme0001" image="/i" />)
    await userEvent.click(screen.getByRole('button', { name: 'Share with an app' }))
    expect(share).toHaveBeenCalledWith({ title: 'A meme on yoububl', url: `${window.location.origin}/m/meme0001` })
  })

  it('stays quiet when the system share sheet is dismissed and speaks when it fails', async () => {
    const share = vi.fn<() => Promise<void>>()
    setNavigator('share', share)
    render(<ShareSheet id="meme0001" image="/i" />)
    share.mockRejectedValueOnce(new DOMException('dismissed', 'AbortError'))
    await userEvent.click(screen.getByRole('button', { name: 'Share with an app' }))
    expect(screen.getByRole('status')).toBeEmptyDOMElement()
    share.mockRejectedValueOnce(new DOMException('broken', 'NotAllowedError'))
    await userEvent.click(screen.getByRole('button', { name: 'Share with an app' }))
    expect(await screen.findByText('Sharing did not work. Copy the link instead.')).toBeInTheDocument()
  })

  it('moves focus in when a save opened it', () => {
    render(<ShareSheet id="meme0001" image="/i" focusOnOpen />)
    expect(screen.getByRole('button', { name: 'Copy link' })).toHaveFocus()
  })

  describe('Download of a board meme', () => {
    const board = { name: 'Friday strips' }
    const signed = (expSeconds: number) => `/api/v1/memes/meme0001/image?v=abc&exp=${String(expSeconds)}&sig=zz`
    const inSeconds = (n: number) => Math.floor(Date.now() / 1000) + n

    afterEach(() => {
      vi.restoreAllMocks()
    })

    function watchDownloads() {
      const started: string[] = []
      vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(function (this: HTMLAnchorElement) {
        started.push(this.getAttribute('href') ?? '')
      })
      return started
    }

    it('refetches the meme first and downloads from the fresh URL when the signed one has run out', async () => {
      const started = watchDownloads()
      const fresh = signed(inSeconds(600))
      const refresh = vi.fn(() => Promise.resolve(fresh))
      render(<ShareSheet id="meme0001" image={signed(inSeconds(-60))} board={board} refreshImage={refresh} />)
      await userEvent.click(screen.getByRole('link', { name: 'Download' }))
      await waitFor(() => {
        expect(started).toEqual([fresh])
      })
      expect(refresh).toHaveBeenCalledTimes(1)
    })

    it('also refetches a URL with under 30 seconds left', async () => {
      const started = watchDownloads()
      const fresh = signed(inSeconds(600))
      const refresh = vi.fn(() => Promise.resolve(fresh))
      render(<ShareSheet id="meme0001" image={signed(inSeconds(20))} board={board} refreshImage={refresh} />)
      await userEvent.click(screen.getByRole('link', { name: 'Download' }))
      await waitFor(() => {
        expect(started).toEqual([fresh])
      })
    })

    it('leaves a URL with time left to the browser, with no refetch', () => {
      const refresh = vi.fn(() => Promise.resolve(null))
      render(<ShareSheet id="meme0001" image={signed(inSeconds(300))} board={board} refreshImage={refresh} />)
      const link = screen.getByRole('link', { name: 'Download' })
      // jsdom does not navigate; what matters is that the click was not cancelled and nothing was fetched.
      const notCancelled = fireEvent.click(link)
      expect(notCancelled).toBe(true)
      expect(refresh).not.toHaveBeenCalled()
    })

    it('downloads the URL it has when the refetch fails', async () => {
      const started = watchDownloads()
      const old = signed(inSeconds(-60))
      render(<ShareSheet id="meme0001" image={old} board={board} refreshImage={() => Promise.resolve(null)} />)
      await userEvent.click(screen.getByRole('link', { name: 'Download' }))
      await waitFor(() => {
        expect(started).toEqual([old])
      })
    })

    it('does not refetch for a link meme', () => {
      const refresh = vi.fn(() => Promise.resolve(null))
      render(<ShareSheet id="meme0001" image={signed(inSeconds(-60))} refreshImage={refresh} />)
      expect(fireEvent.click(screen.getByRole('link', { name: 'Download' }))).toBe(true)
      expect(refresh).not.toHaveBeenCalled()
    })
  })
})
