import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { describe, expect, it, vi } from 'vitest'
import { setAuth } from '../test/auth0'
import { RequireSignIn } from './RequireSignIn'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

function mount() {
  return render(
    <MemoryRouter initialEntries={['/account?x=1']}>
      <RequireSignIn>
        <p>secret</p>
      </RequireSignIn>
    </MemoryRouter>,
  )
}

describe('RequireSignIn', () => {
  it('starts sign-in once with the current page as returnTo', () => {
    const auth = setAuth()
    mount()
    expect(auth.loginWithRedirect).toHaveBeenCalledTimes(1)
    expect(auth.loginWithRedirect).toHaveBeenCalledWith({ appState: { returnTo: '/account?x=1' } })
    expect(screen.getByRole('status')).toHaveTextContent('Taking you to sign in')
  })

  it('offers a retry when the redirect fails', async () => {
    const auth = setAuth({ loginWithRedirect: vi.fn(() => Promise.reject(new Error('popup'))) })
    mount()
    expect(await screen.findByRole('alert')).toHaveTextContent('Sign-in did not start.')
    auth.loginWithRedirect.mockResolvedValue(undefined)
    await userEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(auth.loginWithRedirect).toHaveBeenCalledTimes(2)
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  it('renders children when signed in', () => {
    setAuth({ isAuthenticated: true })
    mount()
    expect(screen.getByText('secret')).toBeInTheDocument()
  })
})
