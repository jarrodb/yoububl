import { expect, test } from '@playwright/test'
import type { Locator, Page } from '@playwright/test'
import { deleteAccount, unique } from './auth'
import { newAccount, otherContext, panelWithBubbles, saveLine, signInFixed } from './flows'

// Moderation, with three accounts: the author `e2eauthor` (a day old, may submit; the Funnies
// spec has its own, so the two never share a day's three submissions),
// the moderator `moderator@yoububl.test` with the handle `e2emod` (a day old,
// may report, and a moderator's report weighs 3, so one report hides a meme),
// and a plain account made for the not found check. `just e2e` backdates the
// first two before every run (just e2e-age). The first run creates them and
// the cases that need a day-old account skip.

const AUTHOR_HANDLE = process.env.E2E_AGED_AUTHOR ?? 'e2eauthor'
const AUTHOR = { email: `${AUTHOR_HANDLE}@yoububl.test`, handle: AUTHOR_HANDLE }
const MOD = { email: 'moderator@yoububl.test', handle: process.env.E2E_AGED_MODERATOR ?? 'e2emod' }

const idOf = (url: string): string => new URL(url).pathname.split('/').pop() ?? ''

/** The queue item for a meme on a moderator's page. */
const item = (page: Page, memeId: string) => page.locator(`[data-meme="${memeId}"]`)

async function openQueue(page: Page, tab: 'submissions' | 'reports' | 'appeals' | 'log') {
  await page.goto(`/mod?tab=${tab}`)
  await expect(page.getByRole('heading', { level: 1, name: 'Moderation' })).toBeVisible()
}

/** Types a reason into the form an action opened, and sends it. */
async function sendReason(scope: Page | Locator, label: RegExp | string, reason: string, confirm: RegExp | string) {
  await scope.getByLabel(label).fill(reason)
  await scope.getByRole('button', { name: confirm }).click()
}

/** On the log tab: Unsuspend on the newest suspension of the author. Older suspensions have their own rows and buttons. */
async function unsuspendFromLog(mod: Page, settled: RegExp | string = `@${AUTHOR.handle} can use the site again.`) {
  const row = mod.getByRole('row').filter({ has: mod.getByRole('button', { name: `Unsuspend @${AUTHOR.handle}` }) }).first()
  await row.getByRole('button', { name: `Unsuspend @${AUTHOR.handle}` }).click()
  await row.getByRole('button', { name: `Unsuspend @${AUTHOR.handle}` }).click()
  await expect(mod.getByText(settled)).toBeVisible()
}

/** A run that stopped halfway can leave the shared author suspended: lift it before anything is saved. Active already is fine. */
async function ensureAuthorActive(mod: Page) {
  await openQueue(mod, 'log')
  await expect(mod.getByRole('table')).toBeVisible()
  if (await mod.getByRole('button', { name: `Unsuspend @${AUTHOR.handle}` }).first().isVisible()) {
    await unsuspendFromLog(mod, /can use the site again|changed while you looked/)
  }
}

test.describe.configure({ mode: 'serial' })

test('a plain account gets not found at /mod and no Moderation in its menu; signed out goes to sign-in', async ({ page, browser, baseURL }, testInfo) => {
  test.setTimeout(120_000)
  const handle = unique('p', testInfo)
  await page.goto('/')
  await newAccount(page, handle)
  await page.goto('/mod')
  await expect(page.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
  await page.getByRole('banner').getByRole('button', { name: handle }).click()
  await expect(page.getByRole('menuitem', { name: 'Notifications' })).toBeVisible()
  await expect(page.getByRole('menuitem', { name: 'Moderation' })).toHaveCount(0)
  await deleteAccount(page, handle)

  const anon = await otherContext(browser, testInfo, baseURL)
  const visitor = await anon.newPage()
  await visitor.goto('/mod')
  await visitor.waitForURL(/^https:\/\/auth\.yoububl\.test\//)
  await anon.close()
})

test('the moderator sees the queue, with counts and the menu link, and it fits this screen', async ({ page }) => {
  test.setTimeout(120_000)
  await signInFixed(page, MOD.email, MOD.handle)
  await page.getByRole('banner').getByRole('button', { name: MOD.handle }).click()
  await page.getByRole('menuitem', { name: 'Moderation' }).click()
  await expect(page).toHaveURL(/\/mod$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Moderation' })).toBeVisible()
  for (const name of [/^Submissions \d+$/, /^Reports \d+$/, /^Appeals \d+$/, 'Log']) {
    await expect(page.getByRole('tab', { name })).toBeVisible()
  }
  await page.getByRole('tab', { name: 'Log' }).click()
  await expect(page.getByRole('tab', { name: 'Log' })).toHaveAttribute('aria-selected', 'true')
  // Nothing spills sideways on a phone.
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - document.documentElement.clientWidth)
  expect(overflow).toBeLessThanOrEqual(1)
})

test('submissions: approve puts a meme in Funnies and tells the author; reject shows its reason', async ({ page, browser, baseURL, request }, testInfo) => {
  test.setTimeout(240_000)
  test.skip(testInfo.project.name !== 'desktop', 'two shared accounts, so one project acts')
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return
  const author = page
  test.skip((await signInFixed(author, AUTHOR.email, AUTHOR.handle)) === 'created', 'created the author account; it is backdated before the next run')
  const modContext = await otherContext(browser, testInfo, baseURL)
  const mod = await modContext.newPage()
  await signInFixed(mod, MOD.email, MOD.handle)
  await ensureAuthorActive(mod)
  const stamp = Date.now().toString(36)
  const made: string[] = []

  try {
    // Approve.
    const approved = await saveLine(author, sourceId, `Approve me ${stamp}`)
    made.push(approved)
    await author.getByRole('button', { name: 'Submit to Funnies' }).click()
    await author.getByRole('button', { name: 'Submit meme' }).click()
    await expect(author.getByText('In review for Funnies')).toBeVisible()
    const approvedId = idOf(approved)

    await openQueue(mod, 'submissions')
    await expect(item(mod, approvedId)).toContainText(`Approve me ${stamp}`)
    await expect(item(mod, approvedId)).toContainText(new RegExp(`Submitted .* by @${AUTHOR.handle}, account \\d+ days old`))
    await mod.getByRole('button', { name: `Approve ${approvedId}` }).click()
    await expect(item(mod, approvedId)).toHaveCount(0)

    // It is in Funnies, newest first.
    await mod.goto('/')
    await mod.locator('.segmented label', { hasText: 'New' }).click()
    await expect(mod.getByRole('link', { name: /^Open meme from/ }).first()).toHaveAttribute('href', `/m/${approvedId}`)

    // The author is told, and sees the state.
    await author.goto('/')
    await expect(author.getByRole('banner').getByRole('button', { name: /unread notifications/ })).toBeVisible()
    await author.goto('/account/notifications')
    const told = author.getByRole('link', { name: /Your meme is now in Funnies\./ }).first()
    await expect(told).toHaveAttribute('href', `/m/${approvedId}`)
    await author.reload()
    await expect(author.getByRole('banner').getByRole('button', { name: /unread notifications/ })).toHaveCount(0)
    await author.goto(approved)
    await expect(author.getByText('In Funnies', { exact: true })).toBeVisible()

    // Reject.
    const rejected = await saveLine(author, sourceId, `Reject me ${stamp}`)
    made.push(rejected)
    await author.getByRole('button', { name: 'Submit to Funnies' }).click()
    await author.getByRole('button', { name: 'Submit meme' }).click()
    await expect(author.getByText('In review for Funnies')).toBeVisible()
    const rejectedId = idOf(rejected)
    await openQueue(mod, 'submissions')
    await mod.getByRole('button', { name: `Reject ${rejectedId}` }).click()
    await sendReason(mod, 'Reason, shown to the author', 'Too close to a repost.', 'Reject submission')
    await expect(item(mod, rejectedId)).toHaveCount(0)

    await author.goto('/account/memes')
    await expect(author.getByText('Not accepted for Funnies: Too close to a repost.')).toBeVisible()
    await author.goto(rejected)
    await expect(author.getByText('Not accepted for Funnies: Too close to a repost.')).toBeVisible()
    await author.goto('/account/notifications')
    await expect(author.getByText('Your meme was not accepted for Funnies.').first()).toBeVisible()
    await expect(author.getByText('Too close to a repost.').first()).toBeVisible()

    // A manual hide from the submission, then Restore from the log.
    const downUrl = await saveLine(author, sourceId, `Hide me ${stamp}`)
    made.push(downUrl)
    const downId = idOf(downUrl)
    await author.getByRole('button', { name: 'Submit to Funnies' }).click()
    await author.getByRole('button', { name: 'Submit meme' }).click()
    await expect(author.getByText('In review for Funnies')).toBeVisible()
    await openQueue(mod, 'submissions')
    await mod.getByRole('button', { name: `Hide ${downId}` }).click()
    await sendReason(mod, 'Reason, shown to the author', 'Not for Funnies.', 'Hide meme')
    await expect(mod.getByText('Hidden. Reject the submission when you are done with it.')).toBeVisible()
    await author.goto(downUrl)
    await expect(author.getByText('Hidden by a moderator. Not for Funnies.')).toBeVisible()
    await expect(author.getByRole('img', { name: new RegExp(`Hide me ${stamp}`) })).toBeVisible()

    await openQueue(mod, 'log')
    await mod.getByRole('button', { name: `Restore ${downId}` }).first().click()
    await mod.getByRole('button', { name: 'Restore meme' }).click()
    await expect(mod.getByText(`${downId} is back.`)).toBeVisible()
    await author.reload()
    await expect(author.getByText('Hidden by a moderator. Not for Funnies.')).toHaveCount(0)
    await author.goto('/account/notifications')
    await expect(author.getByRole('link', { name: /Your meme is back\./ }).first()).toHaveAttribute('href', `/m/${downId}`)
    // The log no longer offers Restore for it: the meme is up.
    await openQueue(mod, 'log')
    await expect(mod.getByRole('table')).toContainText('Not for Funnies.')
    await expect(mod.getByRole('button', { name: `Restore ${downId}` })).toHaveCount(0)
    // The submission is still waiting: decide it.
    await openQueue(mod, 'submissions')
    await mod.getByRole('button', { name: `Reject ${downId}` }).click()
    await sendReason(mod, 'Reason, shown to the author', 'Tidying up.', 'Reject submission')
    await expect(item(mod, downId)).toHaveCount(0)
  } finally {
    // The author stays; the memes go, which takes the approved one out of Funnies.
    for (const url of made) {
      await author.goto(url)
      await author.getByRole('button', { name: 'Delete', exact: true }).click()
      await author.getByRole('button', { name: 'Delete meme', exact: true }).click()
      await expect(author).toHaveURL(/\/account\/memes$/)
    }
    await modContext.close()
  }
})

test('reports: one moderator report hides a meme and the moderator restores it; suspend blocks saving; remove, appeal and reverse', async ({
  page,
  browser,
  baseURL,
  request,
}, testInfo) => {
  test.setTimeout(300_000)
  test.skip(testInfo.project.name !== 'desktop', 'two shared accounts, so one project acts')
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return
  const author = page
  test.skip((await signInFixed(author, AUTHOR.email, AUTHOR.handle)) === 'created', 'created the author account; it is backdated before the next run')
  const modContext = await otherContext(browser, testInfo, baseURL)
  const mod = await modContext.newPage()
  test.skip((await signInFixed(mod, MOD.email, MOD.handle)) === 'created', 'created the moderator account; it is backdated before the next run')
  await ensureAuthorActive(mod)
  const stamp = Date.now().toString(36)
  const made: string[] = []
  let suspended = false

  /** The moderator's report, which weighs 3 and hides a meme at once. */
  async function report(url: string) {
    await mod.goto(url)
    await mod.getByRole('button', { name: 'Report' }).click()
    await mod.getByRole('radio', { name: 'Spam' }).check()
    await mod.getByRole('button', { name: 'Send report' }).click()
    const sent = mod.getByText(/Report sent\./)
    const tooNew = mod.getByRole('alert').filter({ hasText: '24 hours' })
    await expect(sent.or(tooNew)).toBeVisible()
    // The moderator account was made this run: it is backdated before the next one.
    test.skip(await tooNew.isVisible(), 'the moderator account is not a day old yet')
  }

  try {
    // One report hides it; the author is told why; the moderator restores it.
    const first = await saveLine(author, sourceId, `Reported ${stamp}`)
    made.push(first)
    const firstId = idOf(first)
    await report(first)
    await author.reload()
    await expect(author.getByText('Hidden after reports while a moderator looks at it.')).toBeVisible()
    await openQueue(mod, 'reports')
    await expect(item(mod, firstId)).toContainText('Open reports weigh 3')
    // A hidden meme has an image for the moderator and for its author.
    await expect(item(mod, firstId).locator('img')).toBeVisible()
    expect(await item(mod, firstId).locator('img').evaluate((img: HTMLImageElement) => img.complete && img.naturalWidth > 0)).toBe(true)
    await expect(author.getByRole('img', { name: new RegExp(`Reported ${stamp}`) })).toBeVisible()
    await expect(item(mod, firstId)).toContainText(`Reported ${stamp}`)
    await mod.getByRole('button', { name: `Restore ${firstId}` }).click()
    await mod.getByRole('button', { name: 'Restore meme' }).click()
    await expect(item(mod, firstId)).toHaveCount(0)
    await author.reload()
    await expect(author.getByText('Hidden after reports while a moderator looks at it.')).toHaveCount(0)
    await expect(author.getByRole('img', { name: new RegExp(`Reported ${stamp}`) })).toBeVisible()
    await author.goto('/account/notifications')
    await expect(author.getByRole('link', { name: /Your meme is back\./ }).first()).toHaveAttribute('href', `/m/${firstId}`)

    // A second meme: hidden by a report, its author suspended from the queue.
    const second = await saveLine(author, sourceId, `Appealed ${stamp}`)
    made.push(second)
    const secondId = idOf(second)
    await report(second)
    await openQueue(mod, 'reports')
    // Scoped to this meme's item: the queue may hold others.
    const queued = item(mod, secondId)
    await queued.getByRole('button', { name: `Suspend @${AUTHOR.handle}` }).click()
    suspended = true
    await sendReason(queued, 'Reason, shown to the account', 'Testing the suspension.', `Suspend @${AUTHOR.handle}`)
    await expect(mod.getByText('Done.')).toBeVisible()

    // A suspended account cannot save.
    await author.goto(`/make/${sourceId}`)
    await expect(author.getByLabel('Bubble 1', { exact: true })).toBeEnabled({ timeout: 30_000 })
    await author.getByLabel('Bubble 1', { exact: true }).fill(`Blocked ${stamp}`)
    await author.getByRole('button', { name: 'Save and share' }).click()
    await expect(author.getByRole('alert').filter({ hasText: /suspend/i })).toBeVisible()
    await author.goto('/account/notifications')
    await expect(author.getByText('Your account was suspended.').first()).toBeVisible()

    // Unsuspend from the log: saving works again.
    await openQueue(mod, 'log')
    await unsuspendFromLog(mod)
    suspended = false
    made.push(await saveLine(author, sourceId, `Back again ${stamp}`))

    // The moderator removes the hidden meme; the author appeals; the moderator reverses.
    await openQueue(mod, 'reports')
    await mod.getByRole('button', { name: `Remove ${secondId}` }).click()
    await sendReason(mod, 'Reason, shown to the author', 'Breaks the rules.', 'Remove meme')
    await expect(item(mod, secondId)).toHaveCount(0)
    await author.goto(second)
    await expect(author.getByText('Removed by a moderator. Breaks the rules.')).toBeVisible()
    await author.getByRole('button', { name: 'Appeal' }).click()
    await author.getByLabel('Note for the moderator').fill('It was a joke about my cat.')
    await author.getByRole('button', { name: 'Send appeal' }).click()
    await expect(author.getByText(/A moderator will decide\./)).toBeVisible()
    await author.reload()
    await expect(author.getByText(/A moderator will decide\./)).toBeVisible()
    await expect(author.getByRole('button', { name: 'Appeal' })).toHaveCount(0)

    await openQueue(mod, 'appeals')
    await expect(item(mod, secondId)).toContainText('It was a joke about my cat.')
    await mod.getByRole('button', { name: `Reverse the remove on ${secondId}` }).click()
    await sendReason(mod, 'Reason, shown to the author', 'Fair enough.', 'Reverse and restore')
    await expect(item(mod, secondId)).toHaveCount(0)

    await author.goto(second)
    await expect(author.getByRole('img', { name: new RegExp(`Appealed ${stamp}`) })).toBeVisible()
    await expect(author.getByText('Removed by a moderator.')).toHaveCount(0)
    await author.goto('/account/notifications')
    await expect(author.getByRole('link', { name: /Your appeal was accepted: the meme is back\./ }).first()).toBeVisible()
    await expect(author.getByText('Fair enough.').first()).toBeVisible()

    // The log has it all, newest first.
    await openQueue(mod, 'log')
    await expect(mod.getByRole('table')).toContainText('Breaks the rules.')
  } finally {
    if (suspended) {
      // Leave the shared account usable whatever happened above.
      await openQueue(mod, 'log')
      if (await mod.getByRole('button', { name: `Unsuspend @${AUTHOR.handle}` }).first().isVisible()) await unsuspendFromLog(mod)
    }
    for (const url of made) {
      await author.goto(url)
      await author.getByRole('button', { name: 'Delete', exact: true }).click()
      await author.getByRole('button', { name: 'Delete meme', exact: true }).click()
      await expect(author).toHaveURL(/\/account\/memes$/)
    }
    await modContext.close()
  }
})
