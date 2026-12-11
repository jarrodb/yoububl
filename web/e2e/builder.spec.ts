import { expect, test } from '@playwright/test'

// Needs seeded panels (just seed <bundle>); skipped on an empty library.
test('types into a bubble and letters the panel', async ({ page, request }) => {
  const list = await request.get('/api/v1/sources?limit=1')
  expect(list.ok()).toBeTruthy()
  const { items } = (await list.json()) as { items: { id: string; areas: unknown[] }[] }
  test.skip(items.length === 0 || items[0]?.areas.length === 0, 'no seeded panels')

  await page.goto('/make')
  await page.locator('.panel-tile').first().click()
  await expect(page).toHaveURL(/\/make\/[A-Za-z0-9_-]{8}$/)

  const field = page.getByLabel('Bubble 1', { exact: true })
  await expect(field).toBeEnabled({ timeout: 30_000 })
  const before = await page.locator('canvas').evaluate((c: HTMLCanvasElement) => c.toDataURL())

  await field.fill('Any experience with customer service?')
  await expect
    .poll(async () => page.locator('canvas').evaluate((c: HTMLCanvasElement) => c.toDataURL()), { timeout: 15_000 })
    .not.toBe(before)
  await expect(page.getByRole('button', { name: 'Download' })).toBeEnabled({ timeout: 15_000 })
})
