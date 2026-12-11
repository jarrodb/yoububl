import { expect } from '@playwright/test'
import type { Page } from '@playwright/test'

// Sign-in against the Auth0 mock at auth.yoububl.test: passwordless email, code
// 123456. The mock makes an account for any email, so each run uses new ones
// and finds an account with no handle. Specs delete every account they make.

export const AUTH_HOST = /^https:\/\/auth\.yoububl\.test\//

export function unique(label: string, testInfo: { project: { name: string } }): string {
  const stamp = `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 5)}`
  return `${label}${testInfo.project.name.slice(0, 1)}${stamp}`
}

/** Fills the mock's passwordless form once the browser is on it. */
export async function signInAs(page: Page, email: string) {
  await page.waitForURL(AUTH_HOST)
  await page.locator('#identifier').fill(email)
  await page.locator('#submit-btn').click()
  await expect(page.locator('#code')).toBeVisible()
  await page.locator('#submit-btn').click()
  await page.waitForURL((url) => url.hostname === 'yoububl.test')
}

export async function pickHandle(page: Page, handle: string) {
  await expect(page.getByRole('heading', { level: 1, name: 'Pick a handle' })).toBeVisible()
  await page.getByLabel('Handle').fill(handle)
  await page.getByRole('button', { name: 'Continue' }).click()
}

export const accountButton = (page: Page, name: string | RegExp) => page.getByRole('banner').getByRole('button', { name })

export async function signOut(page: Page, handle: string) {
  await accountButton(page, handle).click()
  await page.getByRole('menuitem', { name: 'Sign out' }).click()
  await expect(page.getByRole('banner').getByRole('button', { name: 'Sign in' })).toBeVisible()
  await expect(page).toHaveURL(/^https:\/\/yoububl\.test\/?$/)
}

export async function deleteAccount(page: Page, handle: string) {
  await page.goto('/account')
  await page.getByRole('button', { name: 'Delete account' }).click()
  const confirm = page.getByRole('button', { name: 'Delete account' })
  await expect(confirm).toBeDisabled()
  await page.getByLabel(/to confirm/).fill(handle)
  await expect(confirm).toBeEnabled()
  await confirm.click()
  await expect(page.getByRole('banner').getByRole('button', { name: 'Sign in' })).toBeVisible()
}
