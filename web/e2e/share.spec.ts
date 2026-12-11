import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { accountButton, deleteAccount, pickHandle, signInAs, unique } from './auth'

// Needs seeded panels (just seed <bundle>); skipped on an empty library.
// Each test makes its own account and deletes it at the end.

const MEME_URL = /\/m\/[A-Za-z0-9_-]{8}$/

/** A panel with bubbles, from the seeded library. */
async function panelWithBubbles(request: { get: (url: string) => Promise<{ ok: () => boolean; json: () => Promise<unknown> }> }): Promise<string | null> {
  const res = await request.get('/api/v1/sources?limit=24')
  expect(res.ok()).toBeTruthy()
  const { items } = (await res.json()) as { items: { id: string; areas: unknown[] | null }[] }
  return items.find((s) => (s.areas?.length ?? 0) > 0)?.id ?? null
}

async function openBuilder(page: Page, sourceId: string, query = '') {
  await page.goto(`/make/${sourceId}${query}`)
  await expect(page.getByLabel('Bubble 1', { exact: true })).toBeEnabled({ timeout: 30_000 })
}

/** Signs in from the top bar as a new account and picks its handle. */
async function newAccount(page: Page, handle: string) {
  await page.getByRole('banner').getByRole('button', { name: 'Sign in' }).click()
  await signInAs(page, `${handle}@yoububl.test`)
  await pickHandle(page, handle)
  await expect(accountButton(page, handle)).toBeVisible()
}

test.describe.configure({ mode: 'serial' })

test('save signed out keeps the draft through sign-in, lands on the share page, and the link works for anyone', async ({
  page,
  request,
  browser,
  baseURL,
}, testInfo) => {
  test.setTimeout(180_000)
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return
  const handle = unique('s', testInfo)
  const line = `Any experience with customer service ${handle}?`

  await openBuilder(page, sourceId)
  await page.getByLabel('Bubble 1', { exact: true }).fill(line)
  await expect(page.getByText('Sign in to save and share.')).toBeVisible()

  // Signed out: Save and share sends the visitor to sign-in and brings the draft back.
  await page.getByRole('button', { name: 'Save and share' }).click()
  await signInAs(page, `${handle}@yoububl.test`)
  await expect(page).toHaveURL(/\/welcome$/)
  await pickHandle(page, handle)
  await expect(page).toHaveURL(new RegExp(`/make/${sourceId}$`))
  await expect(page.getByLabel('Bubble 1', { exact: true })).toHaveValue(line, { timeout: 30_000 })

  await page.getByRole('button', { name: 'Save and share' }).click()
  await expect(page).toHaveURL(MEME_URL)
  const link = page.url()
  await expect(page.getByRole('heading', { level: 1, name: `Meme by @${handle}` })).toBeVisible()

  // A save opens the share sheet. Copy link puts the page address on the clipboard.
  const sheet = page.getByRole('region', { name: 'Share' })
  await expect(sheet).toBeVisible()
  await page.context().grantPermissions(['clipboard-read', 'clipboard-write'])
  await sheet.getByRole('button', { name: 'Copy link' }).click()
  await expect(sheet.getByRole('button', { name: 'Copied' })).toBeVisible()
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link)
  await expect(sheet.getByRole('link', { name: 'Download' })).toHaveAttribute('download', /^yoububl-.+\.png$/)
  const image = page.getByRole('img', { name: new RegExp(line.slice(0, 20)) })
  await expect(image).toBeVisible()
  await expect(image).toHaveAttribute('fetchpriority', 'high')
  // JPEGs only, at the widths the API returns; the PNG is for Download.
  await expect(image).toHaveAttribute('srcset', /image\?v=[0-9a-f]+&w=480 \d+w/)
  expect(await image.getAttribute('srcset')).not.toMatch(/image\?v=[0-9a-f]+ \d+w/)

  // Anyone with the link sees the meme, signed out, with the Open Graph tags in the raw HTML.
  const anon = await browser.newContext({ baseURL, ignoreHTTPSErrors: true })
  try {
    const html = await (await anon.request.get(link)).text()
    expect(html).toContain('og:title')
    expect(html).toMatch(/og:image[^>]*w=1200/)
    expect(html).toContain('twitter:card')
    expect(html).toContain('summary_large_image')
    expect(html).toContain('noindex')

    const viewer = await anon.newPage()
    await viewer.goto(link)
    await expect(viewer.getByRole('img', { name: new RegExp(line.slice(0, 20)) })).toBeVisible()
    await expect(viewer.getByRole('button', { name: 'Report' })).toHaveCount(0)
    await expect(viewer.getByRole('button', { name: 'Delete' })).toHaveCount(0)

    // Remix opens the builder with the lines filled in.
    await viewer.getByRole('link', { name: 'Remix' }).click()
    await expect(viewer).toHaveURL(new RegExp(`/make/${sourceId}\\?from=`))
    await expect(viewer.getByLabel('Bubble 1', { exact: true })).toHaveValue(line, { timeout: 30_000 })
    await viewer.close()

    // Delete from the meme page: inline confirm, then the link is gone.
    await page.getByRole('button', { name: 'Delete', exact: true }).click()
    await page.getByRole('button', { name: 'Delete meme', exact: true }).click()
    await expect(page).toHaveURL(/\/account\/memes$/)
    await expect(page.getByRole('heading', { level: 1, name: 'My memes' })).toBeVisible()
    const gone = await anon.newPage()
    await gone.goto(link)
    await expect(gone.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
    await gone.close()
  } finally {
    await anon.close()
  }

  await deleteAccount(page, handle)
})

test('My memes lists and deletes, a full bubble is named, and a new account cannot report', async ({ page, request }, testInfo) => {
  test.setTimeout(180_000)
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return
  const handle = unique('m', testInfo)

  await page.goto('/')
  await newAccount(page, handle)

  // Too much text for the bubble: the refusal names it and focuses its field.
  await openBuilder(page, sourceId)
  const field = page.getByLabel('Bubble 1', { exact: true })
  await field.fill('WWWW '.repeat(120))
  await page.getByRole('button', { name: 'Save and share' }).click()
  await expect(page.getByRole('alert').filter({ hasText: 'Bubble 1 is full' })).toBeVisible()
  await expect(field).toBeFocused()
  await expect(page).toHaveURL(new RegExp(`/make/${sourceId}$`))

  // A short line saves. Save again from a new panel state for a second meme.
  await field.fill(`First ${handle}`)
  await page.getByRole('button', { name: 'Save and share' }).click()
  await expect(page).toHaveURL(MEME_URL)
  const first = page.url()

  await openBuilder(page, sourceId)
  await page.getByLabel('Bubble 1', { exact: true }).fill(`Second ${handle}`)
  await page.getByRole('button', { name: 'Save and share' }).click()
  await expect(page).toHaveURL(MEME_URL)
  const second = page.url()
  expect(second).not.toBe(first)

  // The account menu leads to My memes: newest first, both there.
  await accountButton(page, handle).click()
  await page.getByRole('menuitem', { name: 'My memes' }).click()
  await expect(page).toHaveURL(/\/account\/memes$/)
  const links = page.getByRole('link', { name: /^Open meme from/ })
  await expect(links).toHaveCount(2)
  await expect(links.first()).toHaveAttribute('href', new URL(second).pathname)

  // Delete the newest from the list.
  await page.getByRole('button', { name: /^Delete meme from/ }).first().click()
  await page.getByRole('button', { name: 'Delete meme', exact: true }).click()
  await expect(links).toHaveCount(1)
  await expect(links.first()).toHaveAttribute('href', new URL(first).pathname)
  await page.goto(second)
  await expect(page.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()

  // A funny from Funnies is not ours to keep; a new account cannot report it yet.
  const feed = (await (await request.get('/api/v1/memes?limit=1&order=new')).json()) as { items: unknown[] | null }
  if ((feed.items?.length ?? 0) > 0) {
    await page.goto('/')
    await page.getByRole('link', { name: /^Open meme from/ }).first().click()
    await expect(page).toHaveURL(MEME_URL)
    await page.getByRole('button', { name: 'Report' }).click()
    await page.getByRole('radio', { name: 'Spam' }).check()
    await page.getByRole('button', { name: 'Send report' }).click()
    await expect(page.getByRole('alert')).toHaveText('Accounts can report memes after they are 24 hours old.')
  }

  await deleteAccount(page, handle)
})
