import { expect } from '@playwright/test'
import type { APIRequestContext, Browser, BrowserContext, Page, TestInfo } from '@playwright/test'
import { accountButton, pickHandle, signInAs } from './auth'

/** A meme's page address. */
export const MEME_URL = /\/m\/[A-Za-z0-9_-]{8}$/

/** A panel with bubbles, from the seeded library; null when there is none. */
export async function panelWithBubbles(request: APIRequestContext): Promise<string | null> {
  const res = await request.get('/api/v1/sources?limit=24')
  expect(res.ok()).toBeTruthy()
  const { items } = (await res.json()) as { items: { id: string; areas: unknown[] | null }[] }
  return items.find((s) => (s.areas?.length ?? 0) > 0)?.id ?? null
}

/** Opens the builder on a panel and waits until its first bubble can be typed into. */
export async function openBuilder(page: Page, sourceId: string, query = '') {
  await page.goto(`/make/${sourceId}${query}`)
  await expect(page.getByLabel('Bubble 1', { exact: true })).toBeEnabled({ timeout: 30_000 })
}

/** Signs in from the top bar as a new account and picks its handle. */
export async function newAccount(page: Page, handle: string) {
  await page.getByRole('banner').getByRole('button', { name: 'Sign in' }).click()
  await signInAs(page, `${handle}@yoububl.test`)
  await pickHandle(page, handle)
  await expect(accountButton(page, handle)).toBeVisible()
}

/** A fresh browser context shaped like the project's own (desktop or phone). */
export async function otherContext(browser: Browser, testInfo: TestInfo, baseURL: string | undefined): Promise<BrowserContext> {
  const use = testInfo.project.use
  return browser.newContext({
    baseURL,
    ignoreHTTPSErrors: true,
    viewport: use.viewport ?? undefined,
    userAgent: use.userAgent,
    deviceScaleFactor: use.deviceScaleFactor,
    isMobile: use.isMobile,
    hasTouch: use.hasTouch,
  })
}

/** Saves a meme with one line from an open session and returns its page address. */
export async function saveLine(page: Page, sourceId: string, line: string, query = ''): Promise<string> {
  await openBuilder(page, sourceId, query)
  await page.getByLabel('Bubble 1', { exact: true }).fill(line)
  await page.getByRole('button', { name: 'Save and share' }).click()
  await expect(page).toHaveURL(MEME_URL)
  return page.url()
}

/**
 * Signs in a long-lived e2e account by its email and keeps it. A new account
 * is held at the handle form: it gets `handle`, and the answer is 'created'
 * so a test can skip what needs the account to be a day old.
 */
export async function signInFixed(page: Page, email: string, handle: string): Promise<'ready' | 'created'> {
  await page.goto('/')
  await page.getByRole('banner').getByRole('button', { name: 'Sign in' }).click()
  await signInAs(page, email)
  const form = page.getByRole('heading', { level: 1, name: 'Pick a handle' })
  const me = page.getByRole('banner').getByRole('button', { name: handle })
  await expect(form.or(me)).toBeVisible()
  if (await form.isVisible()) {
    await pickHandle(page, handle)
    await expect(me).toBeVisible()
    return 'created'
  }
  return 'ready'
}
