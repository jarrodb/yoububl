import { expect, test } from '@playwright/test'
import type { Locator, Page } from '@playwright/test'

// Needs seeded panels (just seed <bundle>); skipped on an empty library.

interface Rect {
  x: number
  y: number
  width: number
  height: number
}

async function box(l: Locator): Promise<Rect> {
  await l.scrollIntoViewIfNeeded()
  const b = await l.boundingBox()
  if (!b) throw new Error('element has no box')
  return b
}

/** Remembers the canvas as it is now, under the given name. */
async function snapshot(page: Page, name: string) {
  await page.locator('canvas').evaluate((c: HTMLCanvasElement, key) => {
    const ctx = c.getContext('2d')
    if (!ctx) throw new Error('no 2d context')
    const w = window as unknown as Record<string, ImageData>
    w[key] = ctx.getImageData(0, 0, c.width, c.height)
  }, name)
}

/** How many pixels differ from a snapshot inside a screen rectangle over the canvas. */
async function changed(page: Page, name: string, region: Rect): Promise<number> {
  const canvas = await box(page.locator('canvas'))
  return page.locator('canvas').evaluate(
    (c: HTMLCanvasElement, a) => {
      const ctx = c.getContext('2d')
      const was = (window as unknown as Record<string, ImageData | undefined>)[a.name]
      if (!ctx || !was) throw new Error('no snapshot')
      const sx = c.width / a.canvas.width
      const sy = c.height / a.canvas.height
      const x0 = Math.max(0, Math.floor((a.region.x - a.canvas.x) * sx))
      const y0 = Math.max(0, Math.floor((a.region.y - a.canvas.y) * sy))
      const x1 = Math.min(c.width, Math.ceil((a.region.x + a.region.width - a.canvas.x) * sx))
      const y1 = Math.min(c.height, Math.ceil((a.region.y + a.region.height - a.canvas.y) * sy))
      const now = ctx.getImageData(0, 0, c.width, c.height)
      let n = 0
      for (let y = y0; y < y1; y++) {
        for (let x = x0; x < x1; x++) {
          const i = (y * c.width + x) * 4
          if (now.data[i] !== was.data[i] || now.data[i + 1] !== was.data[i + 1] || now.data[i + 2] !== was.data[i + 2]) n++
        }
      }
      return n
    },
    { name, region, canvas },
  )
}

/** Drags from one screen point to another with a finger on the phone project, the mouse otherwise. */
async function drag(page: Page, touch: boolean, from: { x: number; y: number }, to: { x: number; y: number }) {
  if (!touch) {
    await page.mouse.move(from.x, from.y)
    await page.mouse.down()
    await page.mouse.move((from.x + to.x) / 2, (from.y + to.y) / 2, { steps: 4 })
    await page.mouse.move(to.x, to.y, { steps: 4 })
    await page.mouse.up()
    return
  }
  const cdp = await page.context().newCDPSession(page)
  const point = (p: { x: number; y: number }) => [{ x: p.x, y: p.y, id: 1 }]
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchStart', touchPoints: point(from) })
  for (let i = 1; i <= 8; i++) {
    const p = { x: from.x + ((to.x - from.x) * i) / 8, y: from.y + ((to.y - from.y) * i) / 8 }
    await cdp.send('Input.dispatchTouchEvent', { type: 'touchMove', touchPoints: point(p) })
  }
  await cdp.send('Input.dispatchTouchEvent', { type: 'touchEnd', touchPoints: [] })
  await cdp.detach()
}

test('adds a cover and a balloon, moves, types and removes with the keyboard', async ({ page, request }, testInfo) => {
  const list = await request.get('/api/v1/sources?limit=1')
  expect(list.ok()).toBeTruthy()
  const { items } = (await list.json()) as { items: { id: string }[] }
  test.skip(items.length === 0, 'no seeded panels')
  const version = await request.get('/api/v1/version')
  const { render } = (await version.json()) as { render: string }
  test.skip(Number(render.split('.')[1]) < 5, `renderer ${render} has no added bubbles`)
  const touch = testInfo.project.name === 'phone'

  await page.goto('/make')
  await page.locator('.panel-tile').first().click()
  await expect(page).toHaveURL(/\/make\/[A-Za-z0-9_-]{8}$/)
  await expect(page.getByRole('button', { name: 'Cover', exact: true })).toBeEnabled({ timeout: 30_000 })
  await expect(page.getByRole('alert')).toHaveCount(0)

  // Cover: a box that blends into the panel, selected with handles of at least 24px.
  await page.getByRole('button', { name: 'Cover', exact: true }).click()
  const cover = page.getByRole('button', { name: 'Added bubble 1', exact: true })
  await expect(cover).toHaveAttribute('aria-pressed', 'true')
  await expect(page.getByRole('textbox', { name: 'Added bubble 1', exact: true })).toBeFocused()
  await expect(page.getByRole('button', { name: 'Download', exact: true })).toBeEnabled({ timeout: 15_000 })
  const corners = page.locator('.added-handle[data-corner]')
  await expect(corners).toHaveCount(4)
  for (const h of await corners.all()) {
    const b = await box(h)
    expect(b.width).toBeGreaterThanOrEqual(24)
    expect(b.height).toBeGreaterThanOrEqual(24)
  }

  // Drag it down and right by a tenth of the panel.
  const canvas = await box(page.locator('canvas'))
  const before = await box(cover)
  const dx = canvas.width * 0.1
  const dy = canvas.height * 0.12
  await drag(
    page,
    touch,
    { x: before.x + before.width / 2, y: before.y + before.height / 2 },
    { x: before.x + before.width / 2 + dx, y: before.y + before.height / 2 + dy },
  )
  const moved = await box(cover)
  expect(moved.x - before.x).toBeCloseTo(dx, -1)
  expect(moved.y - before.y).toBeCloseTo(dy, -1)
  await expect(page.getByRole('button', { name: 'Download', exact: true })).toBeEnabled({ timeout: 15_000 })
  await expect(page.getByRole('alert')).toHaveCount(0)

  // Resize from the bottom right corner.
  const se = page.locator('.added-handle[data-corner="se"]')
  const seBox = await box(se)
  await drag(
    page,
    touch,
    { x: seBox.x + seBox.width / 2, y: seBox.y + seBox.height / 2 },
    { x: seBox.x + seBox.width / 2 + 20, y: seBox.y + seBox.height / 2 + 10 },
  )
  const resized = await box(cover)
  expect(resized.width - moved.width).toBeCloseTo(20, -1)
  await expect(page.getByRole('alert')).toHaveCount(0)

  // Balloon: it paints an outline, so the pixels under it change.
  await expect(page.getByRole('button', { name: 'Download', exact: true })).toBeEnabled({ timeout: 15_000 })
  await snapshot(page, 'beforeBalloon')
  await page.getByRole('button', { name: 'Balloon', exact: true }).click()
  const balloon = page.getByRole('button', { name: 'Added bubble 2', exact: true })
  await expect(balloon).toHaveAttribute('aria-pressed', 'true')
  await expect(page.locator('.added-handle-tail')).toHaveCount(1)
  await page.keyboard.type('Any experience with customer service?')
  const region = await box(balloon)
  await expect.poll(async () => changed(page, 'beforeBalloon', region), { timeout: 15_000 }).toBeGreaterThan(50)
  await expect(page.getByRole('button', { name: 'Download', exact: true })).toBeEnabled({ timeout: 15_000 })
  await expect(page.getByRole('alert')).toHaveCount(0)

  // Remove the balloon with the keyboard: the panel returns to how it was.
  await balloon.focus()
  await page.keyboard.press('Shift+ArrowLeft')
  const nudged = await box(balloon)
  expect(nudged.x).toBeLessThan(region.x)
  await page.keyboard.press('Delete')
  await expect(page.getByRole('button', { name: 'Added bubble 2', exact: true })).toHaveCount(0)
  await expect(page.getByRole('button', { name: 'Added bubble 1', exact: true })).toHaveCount(1)
  await expect(page.getByRole('button', { name: 'Balloon', exact: true })).toBeFocused()
  await expect.poll(async () => changed(page, 'beforeBalloon', region), { timeout: 15_000 }).toBe(0)
  await expect(page.getByRole('button', { name: 'Download', exact: true })).toBeEnabled({ timeout: 15_000 })
})
