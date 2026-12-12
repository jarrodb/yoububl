import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { deleteAccount, pickHandle, signInAs, unique } from './auth'
import { newAccount, panelWithBubbles, saveLine } from './flows'

// Likes, Top and Submit to Funnies. Needs seeded panels and at least two seeded
// memes in Funnies (just seed <bundle>). The submit cases that need an account
// a day old use the fixed account `e2eaged`: the first run creates it, and
// `just e2e` backdates it and clears its submissions on the host before every
// later run (just e2e-age), so each run has its three submissions to spend.
// It is never deleted.

const AGED = process.env.E2E_AGED_HANDLE ?? 'e2eaged'

/** The meme page addresses on the Top tab, in order, once it has loaded. */
async function topOrder(page: Page): Promise<string[]> {
  await page.goto('/')
  await page.locator('.segmented label', { hasText: 'Top' }).click()
  const cards = page.getByRole('link', { name: /^Open meme from/ })
  await expect(cards.first()).toBeVisible()
  return cards.evaluateAll((els) => els.map((e) => e.getAttribute('href') ?? ''))
}

async function likeCounts(page: Page): Promise<number[]> {
  const hearts = page.getByRole('button', { name: /^Like, \d+ likes?$/ })
  return hearts.evaluateAll((els) => els.map((e) => Number((e.getAttribute('aria-label') ?? '').replace(/\D+/g, ''))))
}

test.describe.configure({ mode: 'serial' })

test('like and unlike a seed meme and see Top change', async ({ page, request }, testInfo) => {
  test.setTimeout(120_000)
  const feed = (await (await request.get('/api/v1/memes?limit=2&order=new')).json()) as { items: unknown[] | null }
  test.skip((feed.items?.length ?? 0) < 2, 'needs two seeded memes in Funnies')
  const handle = unique('l', testInfo)

  await page.goto('/')
  await newAccount(page, handle)
  const before = await topOrder(page)
  expect(before.length).toBeGreaterThanOrEqual(2)
  const counts = await likeCounts(page)
  const target = 1
  const heart = page.getByRole('button', { name: /^Like, \d+ likes?$/ }).nth(target)
  await expect(heart).toHaveAttribute('aria-pressed', 'false')

  // Like: pressed at once, one more, and it stays after a reload. The heart turns before the server answers,
  // so each click waits for its answer before Top is read again.
  const answered = (method: string) =>
    page.waitForResponse((r) => r.request().method() === method && /\/api\/v1\/memes\/[^/]+\/like$/.test(r.url()) && r.ok())
  const likedOnServer = answered('PUT')
  await heart.click()
  await likedOnServer
  await expect(heart).toHaveAttribute('aria-pressed', 'true')
  await expect(heart).toHaveAccessibleName(new RegExp(`^Like, ${String((counts[target] ?? 0) + 1)} likes?$`))
  await expect(page.getByRole('status').filter({ hasText: /./ })).toHaveCount(0)

  const liked = await topOrder(page)
  const movedTo = liked.indexOf(before[target] ?? '')
  // A like only helps: the meme is no lower than it was, and first when nothing else had likes.
  expect(movedTo).toBeLessThanOrEqual(target)
  if (counts.every((c) => c === 0)) expect(movedTo).toBe(0)
  await expect(page.getByRole('button', { name: /^Like, \d+ likes?$/ }).nth(movedTo)).toHaveAttribute('aria-pressed', 'true')

  // Unlike: back to the order it had.
  const unlikedOnServer = answered('DELETE')
  await page.getByRole('button', { name: /^Like, \d+ likes?$/ }).nth(movedTo).click()
  await unlikedOnServer
  await expect(page.getByRole('button', { name: /^Like, \d+ likes?$/ }).nth(movedTo)).toHaveAttribute('aria-pressed', 'false')
  const after = await topOrder(page)
  expect(after).toEqual(before)

  // Signed out, the heart goes to sign-in.
  await deleteAccount(page, handle)
  await page.goto('/')
  await page.getByRole('button', { name: /^Like, \d+ likes?$/ }).first().click()
  await page.waitForURL(/^https:\/\/auth\.yoububl\.test\//)
})

test('a new account cannot submit, and Submit is not offered for other memes or board memes', async ({ page, request }, testInfo) => {
  test.setTimeout(180_000)
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return
  const handle = unique('n', testInfo)

  await page.goto('/')
  await newAccount(page, handle)

  // Own link meme: the question opens in place, and a day-old rule refuses it with its reason.
  await saveLine(page, sourceId, `Fresh account ${handle}`)
  await page.getByRole('button', { name: 'Submit to Funnies' }).click()
  await expect(page.getByText(/A moderator reviews every submission and may decline it/)).toBeVisible()
  await page.getByRole('button', { name: 'Submit meme' }).click()
  await expect(page.getByRole('alert')).toHaveText('Accounts can submit to Funnies after they are 24 hours old.')
  await page.getByRole('button', { name: 'Cancel' }).click()
  await expect(page.getByRole('button', { name: 'Submit to Funnies' })).toBeVisible()

  // Someone else's meme, from Funnies: no Submit.
  const feed = (await (await request.get('/api/v1/memes?limit=1&order=new')).json()) as { items: { id: string }[] | null }
  const first = feed.items?.[0]
  if (first) {
    await page.goto(`/m/${first.id}`)
    await expect(page.getByRole('img').first()).toBeVisible()
    await expect(page.getByRole('button', { name: 'Submit to Funnies' })).toHaveCount(0)
    await expect(page.getByRole('button', { name: /^Like, / })).toBeVisible()
  }

  // A board meme: no Submit.
  await page.goto('/boards')
  await page.getByRole('button', { name: 'New board' }).first().click()
  await page.getByLabel('Board name').fill(`Funnies ${handle}`)
  await page.getByRole('button', { name: 'Create board' }).click()
  await expect(page).toHaveURL(/\/b\/[A-Za-z0-9_-]{8}$/)
  const boardId = new URL(page.url()).pathname.split('/').pop() ?? ''
  await saveLine(page, sourceId, `In a board ${handle}`, `?board=${boardId}`)
  await expect(page.getByRole('link', { name: `Funnies ${handle}` })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Submit to Funnies' })).toHaveCount(0)

  await deleteAccount(page, handle)
})

test('an account a day old submits, sees it in review, is refused a second time and a filtered caption', async ({ page, request }, testInfo) => {
  test.setTimeout(240_000)
  test.skip(testInfo.project.name !== 'desktop', 'one aged account, so one project submits')
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return
  const email = `${AGED}@yoububl.test`

  await page.goto('/')
  await page.getByRole('banner').getByRole('button', { name: 'Sign in' }).click()
  await signInAs(page, email)
  // A new account is held at the handle form; an existing one lands signed in.
  const handleForm = page.getByRole('heading', { level: 1, name: 'Pick a handle' })
  const signedIn = page.getByRole('banner').getByRole('button', { name: AGED })
  await expect(handleForm.or(signedIn)).toBeVisible()
  if (await handleForm.isVisible()) {
    await pickHandle(page, AGED)
    await expect(signedIn).toBeVisible()
    test.skip(true, `created the aged account ${AGED}; it is backdated by just e2e-age, so the submit cases run from the next run`)
  }

  const stamp = Date.now().toString(36)

  // A filtered caption is refused, with the reason, and it does not count against the day's limit.
  const filteredUrl = await saveLine(page, sourceId, `Funnies porn night ${stamp}`)
  await page.getByRole('button', { name: 'Submit to Funnies' }).click()
  await page.getByRole('button', { name: 'Submit meme' }).click()
  const alert = page.getByRole('alert')
  await expect(alert).toHaveText('Funnies does not take that wording. Change it and save a new meme.')

  // A clean caption: opened in a second tab first, so that tab is out of date when the first submits.
  const cleanUrl = await saveLine(page, sourceId, `Aged account line ${stamp}`)
  const stale = await page.context().newPage()
  await stale.goto(cleanUrl)
  await expect(stale.getByRole('button', { name: 'Submit to Funnies' })).toBeVisible()

  await page.getByRole('button', { name: 'Submit to Funnies' }).click()
  await page.getByRole('button', { name: 'Submit meme' }).click()
  // Each run starts with the account's three submissions (just e2e-age clears them), so this must go through.
  await expect(page.getByText('In review for Funnies')).toBeVisible()
  await page.reload()
  await expect(page.getByText('In review for Funnies')).toBeVisible()
  await expect(page.getByRole('button', { name: 'Submit to Funnies' })).toHaveCount(0)

  // The out-of-date tab submits again: refused, and it then shows the state.
  await stale.getByRole('button', { name: 'Submit to Funnies' }).click()
  await stale.getByRole('button', { name: 'Submit meme' }).click()
  await expect(stale.getByText('In review for Funnies')).toBeVisible()

  // My memes shows the state on the item.
  await page.goto('/account/memes')
  await expect(page.getByText('In review for Funnies')).toBeVisible()
  await stale.close()

  // Tidy: the account stays, its memes go.
  for (const url of [cleanUrl, filteredUrl]) {
    await page.goto(url)
    await page.getByRole('button', { name: 'Delete', exact: true }).click()
    await page.getByRole('button', { name: 'Delete meme', exact: true }).click()
    await expect(page).toHaveURL(/\/account\/memes$/)
  }
})
