import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { MeContext } from '../auth/me-context'
import type { Me } from '../client'
import { me as makeMe } from '../test/api'
import { setAuth } from '../test/auth0'
import type { FakeAuth } from '../test/auth0'
import { AccountMenu } from './AccountMenu'

vi.mock('@auth0/auth0-react', () => import('../test/auth0'))

let auth: FakeAuth

function renderMenu(me: Me | null = makeMe()) {
  return render(
    <MemoryRouter>
      <MeContext value={{ me, loading: false, error: null, refresh: vi.fn(), update: vi.fn() }}>
        <button type="button">before</button>
        <AccountMenu />
        <button type="button">after</button>
      </MeContext>
    </MemoryRouter>,
  )
}

const trigger = () => screen.getByRole('button', { name: /ada|Account/ })

describe('AccountMenu', () => {
  beforeEach(() => {
    auth = setAuth({ isAuthenticated: true })
  })

  it('shows the handle on a closed button, or Account before one exists', () => {
    const { unmount } = renderMenu()
    expect(trigger()).toHaveTextContent('ada')
    expect(trigger()).toHaveAttribute('aria-haspopup', 'menu')
    expect(trigger()).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    unmount()

    renderMenu(makeMe({ handle: null }))
    expect(screen.getByRole('button', { name: 'Account' })).toBeInTheDocument()
  })

  it('opens on click with Account, My memes, Boards and Sign out', async () => {
    renderMenu()
    await userEvent.click(trigger())
    expect(trigger()).toHaveAttribute('aria-expanded', 'true')
    const menu = screen.getByRole('menu')
    expect(trigger()).toHaveAttribute('aria-controls', menu.id)
    expect(screen.getByRole('menuitem', { name: 'Account' })).toHaveAttribute('href', '/account')
    expect(screen.getByRole('menuitem', { name: 'My memes' })).toHaveAttribute('href', '/account/memes')
    expect(screen.getByRole('menuitem', { name: 'Boards' })).toHaveAttribute('href', '/boards')
    expect(screen.getByRole('menuitem', { name: 'Sign out' })).toBeInTheDocument()
  })

  it('closes on Escape and returns focus to the button', async () => {
    renderMenu()
    await userEvent.click(trigger())
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Account' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}{Escape}')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger()).toHaveFocus()
    expect(trigger()).toHaveAttribute('aria-expanded', 'false')
  })

  it('opens from the keyboard onto the first item and walks the items', async () => {
    renderMenu()
    trigger().focus()
    await userEvent.keyboard('{Enter}')
    expect(screen.getByRole('menuitem', { name: 'Account' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'My memes' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Boards' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Notifications' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Sign out' })).toHaveFocus()
    await userEvent.keyboard('{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Account' })).toHaveFocus()
    await userEvent.keyboard('{End}')
    expect(screen.getByRole('menuitem', { name: 'Sign out' })).toHaveFocus()
    await userEvent.keyboard('{Home}')
    expect(screen.getByRole('menuitem', { name: 'Account' })).toHaveFocus()
  })

  it('opens onto the last item with ArrowUp on the button', async () => {
    renderMenu()
    trigger().focus()
    await userEvent.keyboard('{ArrowUp}')
    expect(screen.getByRole('menuitem', { name: 'Sign out' })).toHaveFocus()
  })

  it('closes when focus tabs away or a press lands outside', async () => {
    renderMenu()
    await userEvent.click(trigger())
    await userEvent.keyboard('{ArrowDown}')
    await userEvent.tab()
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()

    await userEvent.click(trigger())
    expect(screen.getByRole('menu')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'before' }))
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  it('closes after choosing Account and puts focus back on the button', async () => {
    renderMenu()
    await userEvent.click(trigger())
    await userEvent.click(screen.getByRole('menuitem', { name: 'Account' }))
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(trigger()).toHaveFocus()
  })

  it('signs out and returns to the origin', async () => {
    renderMenu()
    await userEvent.click(trigger())
    await userEvent.click(screen.getByRole('menuitem', { name: 'Sign out' }))
    expect(auth.logout).toHaveBeenCalledWith({ logoutParams: { returnTo: window.location.origin } })
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })

  describe('notifications and moderation', () => {
    it('shows the unread count on the menu item and the button, and none when there are none', async () => {
      const { unmount } = renderMenu(makeMe({ unread_notifications: 3 }))
      expect(trigger()).toHaveAccessibleName(/3 unread notifications/)
      await userEvent.click(trigger())
      const item = screen.getByRole('menuitem', { name: /^Notifications/ })
      expect(item).toHaveAccessibleName(/3 unread/)
      expect(item).toHaveAttribute('href', '/account/notifications')
      unmount()

      renderMenu(makeMe({ unread_notifications: 0 }))
      expect(trigger()).not.toHaveAccessibleName(/unread/)
      await userEvent.click(trigger())
      expect(screen.getByRole('menuitem', { name: 'Notifications' })).toBeInTheDocument()
    })

    it.each(['moderator', 'admin'] as const)('offers Moderation to a %s', async (role) => {
      renderMenu(makeMe({ role }))
      await userEvent.click(trigger())
      expect(screen.getByRole('menuitem', { name: 'Moderation' })).toHaveAttribute('href', '/mod')
    })

    it('does not offer Moderation to anyone else', async () => {
      renderMenu(makeMe({ role: 'user' }))
      await userEvent.click(trigger())
      expect(screen.queryByRole('menuitem', { name: 'Moderation' })).not.toBeInTheDocument()
    })
  })
})
