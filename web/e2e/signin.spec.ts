import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'

// Sign-in against the Auth0 mock at auth.yoububl.test: passwordless email, code
// 123456. The mock makes an account for any email, so each run uses new ones
// and finds an account with no handle. Every account made here is deleted by
// the end of the run.

const AUTH_HOST = /^https:\/\/auth\.yoububl\.test\//

function unique(label: string, testInfo: { project: { name: string } }): string {
  const stamp = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`
  return `${label}${testInfo.project.name.slice(0, 1)}${stamp}`
}

async function signInAs(page: Page, email: string) {
  await page.waitForURL(AUTH_HOST)
  await page.locator('#identifier').fill(email)
  await page.locator('#submit-btn').click()
  await expect(page.locator('#code')).toBeVisible()
  await page.locator('#submit-btn').click()
  await page.waitForURL((url) => url.hostname === 'yoububl.test')
}

async function pickHandle(page: Page, handle: string) {
  await expect(page.getByRole('heading', { level: 1, name: 'Pick a handle' })).toBeVisible()
  await page.getByLabel('Handle').fill(handle)
  await page.getByRole('button', { name: 'Continue' }).click()
}

const accountButton = (page: Page, name: string | RegExp) => page.getByRole('banner').getByRole('button', { name })

async function signOut(page: Page, handle: string) {
  await accountButton(page, handle).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page.getByRole('banner').getByRole('button', { name: 'Sign in' })).toBeVisible()
  await expect(page).toHaveURL(/^https:\/\/yoububl\.test\/?$/)
}

async function deleteAccount(page: Page, handle: string) {
  await page.goto('/account')
  await page.getByRole('button', { name: 'Delete account' }).click()
  const confirm = page.getByRole('button', { name: 'Delete account' })
  await expect(confirm).toBeDisabled()
  await page.getByLabel(/to confirm/).fill(handle)
  await expect(confirm).toBeEnabled()
  await confirm.click()
  await expect(page.getByRole('banner').getByRole('button', { name: 'Sign in' })).toBeVisible()
}

test.describe.configure({ mode: 'serial' })

test('signed-out visitor to /account is sent to sign-in', async ({ page }) => {
  await page.goto('/account')
  await page.waitForURL(AUTH_HOST)
  await expect(page.locator('#identifier')).toBeVisible()
})

test('signed-out visitor to /welcome is sent to sign-in', async ({ page }) => {
  await page.goto('/welcome')
  await page.waitForURL(AUTH_HOST)
})

test('the builder and Funnies need no account', async ({ page }) => {
  await page.goto('/make')
  await expect(page.getByRole('heading', { level: 1, name: 'Make' })).toBeVisible()
  await expect(page.getByRole('banner').getByRole('button', { name: 'Sign in' })).toBeEnabled()
})

const first = { email: '', handle: '' }

test('sign in, pick a handle, reload, sign out', async ({ page }, testInfo) => {
  first.handle = unique('a', testInfo)
  first.email = `${first.handle}@yoububl.test`

  await page.goto('/make')
  await page.getByRole('banner').getByRole('button', { name: 'Sign in' }).click()
  await signInAs(page, first.email)

  // A new account is held at the handle form, with the page it came from kept.
  await expect(page).toHaveURL(/\/welcome$/)
  await page.getByLabel('Handle').fill('ab')
  await page.getByRole('button', { name: 'Continue' }).click()
  await expect(page.getByRole('alert')).toHaveText('Use at least 3 characters.')
  await pickHandle(page, first.handle.toUpperCase())

  await expect(page).toHaveURL(/\/make$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Make' })).toBeVisible()
  const button = accountButton(page, first.handle)
  await expect(button).toBeVisible()

  // Menu: Escape closes and gives focus back.
  await button.click()
  await expect(button).toHaveAttribute('aria-expanded', 'true')
  await expect(page.getByRole('menuitem', { name: 'Account' })).toBeVisible()
  await page.keyboard.press('Escape')
  await expect(page.getByRole('menu')).toBeHidden()
  await expect(button).toBeFocused()

  // A reload keeps the session: the SDK renews it silently.
  await page.reload()
  await expect(accountButton(page, first.handle)).toBeVisible()

  await accountButton(page, first.handle).click()
  await page.getByRole('menuitem', { name: 'Account' }).click()
  await expect(page).toHaveURL(/\/account$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Account' })).toBeVisible()
  await expect(page.locator('dd', { hasText: first.handle })).toBeVisible()
  // The handle was just set, so it cannot change yet.
  await expect(page.getByLabel('New handle')).toBeDisabled()
  await expect(page.getByText(/You can change your handle again on/)).toBeVisible()

  await signOut(page, first.handle)
})

test('a taken handle is refused, then the account is deleted', async ({ page }, testInfo) => {
  const handle = unique('b', testInfo)
  const email = `${handle}@yoububl.test`

  await page.goto('/')
  await page.getByRole('banner').getByRole('button', { name: 'Sign in' }).click()
  await signInAs(page, email)
  await expect(page).toHaveURL(/\/welcome$/)

  await pickHandle(page, first.handle)
  await expect(page.getByRole('alert')).toBeVisible()
  await expect(page.getByLabel('Handle')).toHaveAttribute('aria-invalid', 'true')
  await expect(page).toHaveURL(/\/welcome$/)

  await pickHandle(page, handle)
  await expect(accountButton(page, handle)).toBeVisible()

  await deleteAccount(page, handle)

  // The sign-in provider still knows the person, so the same login makes a
  // new, empty account.
  await page.goto('/account')
  await signInAs(page, email)
  await expect(page).toHaveURL(/\/welcome$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Pick a handle' })).toBeVisible()
})

test('a returning account goes straight back to where it was, and cleans up', async ({ page }) => {
  await page.goto('/account')
  await signInAs(page, first.email)
  await expect(page).toHaveURL(/\/account$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Account' })).toBeVisible()
  await deleteAccount(page, first.handle)
})
