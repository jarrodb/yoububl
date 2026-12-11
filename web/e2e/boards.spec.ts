import { expect, test } from '@playwright/test'
import type { Page } from '@playwright/test'
import { accountButton, deleteAccount, pickHandle, signInAs, unique } from './auth'
import { MEME_URL, newAccount, openBuilder, otherContext, panelWithBubbles } from './flows'

// Boards across three accounts: an owner (A), a member (B), and a third (C).
// Needs seeded panels (just seed <bundle>); skipped on an empty library. Each
// account is deleted at the end; deleting the owner removes the boards.

const BOARD_URL = /\/b\/[A-Za-z0-9_-]{8}$/

/** The owner makes a board and opens Manage; returns its address. */
async function createBoard(page: Page, name: string): Promise<string> {
  await page.goto('/boards')
  await page.getByRole('button', { name: 'New board' }).first().click()
  await page.getByLabel('Board name').fill(name)
  await page.getByRole('button', { name: 'Create board' }).click()
  await expect(page).toHaveURL(BOARD_URL)
  await expect(page.getByRole('heading', { level: 1, name })).toBeVisible()
  return new URL(page.url()).pathname
}

/** Makes an invite link from an open board page, and returns its address. */
async function inviteLink(page: Page): Promise<string> {
  const manage = page.getByRole('button', { name: 'Manage' })
  if ((await manage.getAttribute('aria-expanded')) !== 'true') await manage.click()
  await page.getByRole('button', { name: 'Create link' }).click()
  const field = page.getByLabel('New invite link')
  await expect(field).toBeVisible()
  const url = await field.inputValue()
  expect(url).toMatch(/\/join\/[A-Za-z0-9_-]{22}$/)
  return new URL(url).pathname
}

test.describe.configure({ mode: 'serial' })

test('boards: invite, join through sign-in, save and remix inside, stay private, revoke, remove, leave, delete', async ({
  page,
  request,
  browser,
  baseURL,
}, testInfo) => {
  test.setTimeout(300_000)
  const sourceId = await panelWithBubbles(request)
  test.skip(sourceId === null, 'no seeded panels')
  if (sourceId === null) return

  const a = unique('a', testInfo)
  const b = unique('b', testInfo)
  const c = unique('c', testInfo)
  const boardName = `Strips ${a}`
  const lineB = `Line from the member ${b}`

  // A makes the board and the first invite.
  await page.goto('/')
  await newAccount(page, a)
  const boardPath = await createBoard(page, boardName)
  await expect(page.getByText(/1 member/)).toBeVisible()
  const invite = await inviteLink(page)
  await expect(page.getByText(/shown once/)).toBeVisible()

  // The account menu leads to Boards, where the board is listed.
  await accountButton(page, a).click()
  await page.getByRole('menuitem', { name: 'Boards' }).click()
  await expect(page).toHaveURL(/\/boards$/)
  await expect(page.getByRole('link', { name: new RegExp(boardName) })).toContainText('Owner')

  // B opens the link signed out, sees what it is for, and joins through sign-in.
  const bContext = await otherContext(browser, testInfo, baseURL)
  const pageB = await bContext.newPage()
  await pageB.goto(invite)
  await expect(pageB.getByRole('heading', { level: 1, name: boardName })).toBeVisible()
  await expect(pageB.getByText(`Owned by @${a}`)).toBeVisible()
  await pageB.getByRole('button', { name: 'Join board' }).click()
  await signInAs(pageB, `${b}@yoububl.test`)
  await expect(pageB).toHaveURL(/\/welcome$/)
  await pickHandle(pageB, b)
  await expect(pageB).toHaveURL(new RegExp(`${invite}$`))
  await pageB.getByRole('button', { name: 'Join board' }).click()
  await expect(pageB).toHaveURL(boardPath)
  await expect(pageB.getByRole('heading', { level: 1, name: boardName })).toBeVisible()
  await expect(pageB.getByText(/2 members/)).toBeVisible()

  // A second visit to the same link says the member is in already.
  await pageB.goto(invite)
  await expect(pageB.getByText('You are already a member of this board.')).toBeVisible()
  await pageB.getByRole('link', { name: 'Open board' }).click()
  await expect(pageB).toHaveURL(boardPath)

  // B saves a meme to the board from the board's own Make link.
  await pageB.getByRole('link', { name: 'Make a meme' }).click()
  await expect(pageB).toHaveURL(new RegExp(`/make\\?board=${boardPath.split('/').pop() ?? ''}$`))
  await expect(pageB.getByText(`The meme will save to ${boardName}.`)).toBeVisible()
  await openBuilder(pageB, sourceId, `?board=${boardPath.split('/').pop() ?? ''}`)
  await expect(pageB.getByLabel('Save to')).toHaveValue(boardPath.split('/').pop() ?? '')
  await expect(pageB.getByText(`Only members of ${boardName} can open it.`)).toBeVisible()
  await pageB.getByLabel('Bubble 1', { exact: true }).fill(lineB)
  await pageB.getByRole('button', { name: 'Save and share' }).click()
  await expect(pageB).toHaveURL(MEME_URL)
  const memeUrl = pageB.url()
  const sheet = pageB.getByRole('region', { name: 'Share' })
  await expect(sheet).toBeVisible()
  // A board meme's link is for members only, and the system share sheet is not offered for it.
  await expect(sheet.getByText(`Only members of ${boardName} can open this link.`)).toBeVisible()
  await expect(sheet.getByRole('button', { name: 'Share with an app' })).toHaveCount(0)
  await expect(pageB.getByRole('link', { name: boardName })).toHaveAttribute('href', boardPath)

  // The meme is in the board for B and for A.
  await pageB.getByRole('link', { name: boardName }).click()
  await expect(pageB.getByRole('link', { name: new RegExp(`^Open meme by @${b}`) })).toBeVisible()
  await page.goto(boardPath)
  await expect(page.getByRole('link', { name: new RegExp(`^Open meme by @${b}`) })).toBeVisible()

  // The signed image URL is the access: unsigned and tampered URLs are refused.
  const signed = await pageB.getByRole('link', { name: new RegExp(`^Open meme by @${b}`) }).locator('img').getAttribute('src')
  expect(signed).toMatch(/[?&]sig=/)
  const anon = await otherContext(browser, testInfo, baseURL)
  const withSig = await anon.request.get(signed ?? '')
  expect(withSig.status()).toBe(200)
  expect(withSig.headers()['cache-control']).toContain('no-store')
  const noSig = await anon.request.get((signed ?? '').split('?')[0] ?? '')
  expect(noSig.status()).toBe(404)
  const tampered = await anon.request.get((signed ?? '').replace(/sig=[^&]+/, 'sig=AAAA'))
  expect(tampered.status()).toBe(404)
  const expired = await anon.request.get((signed ?? '').replace(/exp=\d+/, 'exp=1'))
  expect(expired.status()).toBe(404)

  // A signed-out visitor gets not found for the meme page, the page HTML carries no preview, and the API says 404.
  const html = await anon.request.get(memeUrl)
  expect(html.status()).toBe(404)
  const text = await html.text()
  expect(text).toContain('noindex')
  expect(text).not.toContain(lineB)
  const apiMeme = await anon.request.get(`/api/v1/memes/${memeUrl.split('/').pop() ?? ''}`)
  expect(apiMeme.status()).toBe(404)
  const visitor = await anon.newPage()
  await visitor.goto(memeUrl)
  await expect(visitor.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
  await visitor.goto(boardPath)
  // The board page needs sign-in, and a signed-out visitor is sent there.
  await visitor.waitForURL(/^https:\/\/auth\.yoububl\.test\//)
  await anon.close()

  // A remixes B's meme: the board is fixed, with the reason.
  await page.goto(memeUrl)
  await expect(page.getByRole('link', { name: boardName })).toBeVisible()
  await page.getByRole('link', { name: 'Remix' }).click()
  await expect(page.getByLabel('Bubble 1', { exact: true })).toHaveValue(lineB, { timeout: 30_000 })
  await expect(page.getByLabel('Save to')).toBeDisabled()
  await expect(page.getByText(`This remixes a meme in ${boardName}, so it saves there.`)).toBeVisible()
  await page.getByLabel('Bubble 1', { exact: true }).fill(`${lineB} again`)
  await page.getByRole('button', { name: 'Save and share' }).click()
  await expect(page).toHaveURL(MEME_URL)
  await expect(page.getByRole('link', { name: boardName })).toBeVisible()
  const remixUrl = page.url()
  expect(remixUrl).not.toBe(memeUrl)

  // B leaves a second board that A owns.
  const secondPath = await createBoard(page, `Second ${a}`)
  const second = await inviteLink(page)
  await pageB.goto(second)
  await pageB.getByRole('button', { name: 'Join board' }).click()
  await expect(pageB).toHaveURL(BOARD_URL)
  await pageB.getByRole('button', { name: 'Members' }).click()
  await pageB.getByRole('button', { name: 'Leave board' }).click()
  await pageB.getByRole('button', { name: 'Leave board' }).last().click()
  await expect(pageB).toHaveURL(/\/boards$/)
  await expect(pageB.getByRole('link', { name: new RegExp(`Second ${a}`) })).toHaveCount(0)
  await expect(pageB.getByRole('link', { name: new RegExp(boardName) })).toBeVisible()
  await pageB.goto(secondPath)
  await expect(pageB.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()

  // A revokes the first board's invite; a third account gets the gone page, and the existing member stays.
  await page.goto(boardPath)
  await page.getByRole('button', { name: 'Manage' }).click()
  await page.getByRole('button', { name: /^Revoke/ }).first().click()
  await expect(page.getByText('No open links.')).toBeVisible()
  const cContext = await otherContext(browser, testInfo, baseURL)
  const pageC = await cContext.newPage()
  await pageC.goto('/')
  await newAccount(pageC, c)
  await pageC.goto(invite)
  await expect(pageC.getByText('Invite not available')).toBeVisible()
  await expect(pageC.getByText('This invite expired or was revoked. Ask the board owner for a new link.')).toBeVisible()
  await pageB.goto(boardPath)
  await expect(pageB.getByRole('heading', { level: 1, name: boardName })).toBeVisible()
  // C is not a member either, so the board and its meme are not found.
  await pageC.goto(boardPath)
  await expect(pageC.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
  await pageC.goto(memeUrl)
  await expect(pageC.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()

  // A removes B. B no longer finds the board or the meme, and B's own meme is a restricted item to delete.
  await page.goto(boardPath)
  await page.getByRole('button', { name: 'Manage' }).click()
  await page.getByRole('button', { name: `Remove @${b}` }).click()
  await page.getByRole('button', { name: 'Remove member' }).click()
  await expect(page.getByRole('list', { name: 'Members' }).getByText(`@${b}`)).toHaveCount(0)
  await pageB.goto(boardPath)
  await expect(pageB.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
  await pageB.goto(memeUrl)
  await expect(pageB.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
  await pageB.goto('/account/memes')
  await expect(pageB.getByText(new RegExp(`You are no longer a member of ${boardName}`))).toBeVisible()
  await expect(pageB.getByRole('link', { name: /^Open meme/ })).toHaveCount(0)
  await pageB.getByRole('button', { name: /^Delete meme in/ }).click()
  await pageB.getByRole('button', { name: 'Delete meme', exact: true }).click()
  await expect(pageB.getByText(new RegExp(`You are no longer a member of ${boardName}`))).toHaveCount(0)

  // A deletes the board: the page and the remixed meme are gone.
  await page.getByRole('button', { name: 'Delete board' }).click()
  await expect(page.getByText(new RegExp(`Delete ${boardName}\\?`))).toBeVisible()
  await page.getByRole('button', { name: 'Delete board' }).last().click()
  await expect(page).toHaveURL(/\/boards$/)
  await expect(page.getByRole('link', { name: new RegExp(boardName) })).toHaveCount(0)
  await page.goto(boardPath)
  await expect(page.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
  await page.goto(remixUrl)
  await expect(page.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()

  await deleteAccount(pageC, c)
  await cContext.close()
  await deleteAccount(pageB, b)
  await bContext.close()
  await deleteAccount(page, a)
})
