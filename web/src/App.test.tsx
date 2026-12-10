import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { App } from './App'

function renderAt(path: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <App />
    </MemoryRouter>,
  )
}

function stubVersion(fetchMock: ReturnType<typeof vi.fn>) {
  vi.stubGlobal('fetch', fetchMock)
}

describe('App shell', () => {
  beforeEach(() => {
    stubVersion(vi.fn().mockResolvedValue(Response.json({ version: '0.1.0', commit: 'abcdef0123456', render: '1' })))
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('renders the header with the wordmark, nav, and a disabled sign in', () => {
    renderAt('/')
    const header = screen.getByRole('banner')
    expect(within(header).getByRole('img', { name: 'yoububl' })).toBeInTheDocument()
    const nav = within(header).getByRole('navigation', { name: 'Primary' })
    expect(within(nav).getByRole('link', { name: 'Funnies' })).toHaveAttribute('aria-current', 'page')
    expect(within(nav).getByRole('link', { name: 'Make' })).not.toHaveAttribute('aria-current')
    expect(within(nav).getByRole('link', { name: 'Upload' })).not.toHaveAttribute('aria-current')
    expect(within(header).getByRole('button', { name: 'Sign in' })).toBeDisabled()
  })

  it.each([
    ['/', 'Funnies'],
    ['/make', 'Make'],
    ['/upload', 'Upload'],
    ['/nope', 'Page not found'],
  ])('routes %s to the %s page', (path, heading) => {
    renderAt(path)
    expect(screen.getByRole('heading', { level: 1, name: heading })).toBeInTheDocument()
  })

  it('switches the Funnies order', async () => {
    renderAt('/')
    const group = screen.getByRole('radiogroup', { name: 'Order' })
    expect(within(group).getByRole('radio', { name: 'New' })).toBeChecked()
    await userEvent.click(within(group).getByRole('radio', { name: 'Top' }))
    expect(within(group).getByRole('radio', { name: 'Top' })).toBeChecked()
  })

  it('navigates with the nav links', async () => {
    renderAt('/')
    await userEvent.click(screen.getByRole('link', { name: 'Make' }))
    expect(screen.getByRole('heading', { level: 1, name: 'Make' })).toBeInTheDocument()
    expect(document.title).toBe('Make | yoububl')
  })

  it('shows the API version in the footer', async () => {
    renderAt('/')
    expect(await screen.findByText(/API 0\.1\.0 \(abcdef0\), renderer 1/)).toBeInTheDocument()
  })

  it('says so when the API is unavailable', async () => {
    stubVersion(vi.fn().mockRejectedValue(new Error('offline')))
    renderAt('/')
    expect(await screen.findByText('API unavailable')).toBeInTheDocument()
  })
})
