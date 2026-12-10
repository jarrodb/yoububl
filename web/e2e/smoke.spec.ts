import { expect, test } from '@playwright/test'

test('shell renders and routes between screens', async ({ page }) => {
  await page.goto('/')
  await expect(page.getByRole('banner').getByRole('img', { name: 'yoububl' })).toBeVisible()
  await expect(page.getByRole('heading', { level: 1, name: 'Funnies' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Sign in' })).toBeDisabled()

  await page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: 'Make' }).click()
  await expect(page).toHaveURL(/\/make$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Make' })).toBeVisible()

  await page.getByRole('navigation', { name: 'Primary' }).getByRole('link', { name: 'Upload' }).click()
  await expect(page).toHaveURL(/\/upload$/)
  await expect(page.getByRole('heading', { level: 1, name: 'Upload' })).toBeVisible()
})

test('footer shows the tagline, not build versions', async ({ page }) => {
  await page.goto('/')
  const footer = page.getByRole('contentinfo')
  await expect(footer).toContainText('Old comics, new jokes.')
  await expect(footer).not.toContainText('renderer')
})

test('unknown paths show the not found page', async ({ page }) => {
  await page.goto('/no-such-page')
  await expect(page.getByRole('heading', { level: 1, name: 'Page not found' })).toBeVisible()
})

test('serves a health check and runtime config', async ({ request }) => {
  const health = await request.get('/healthz')
  expect(health.status()).toBe(200)

  const config = await request.get('/config.json')
  expect(config.status()).toBe(200)
  expect(Object.keys((await config.json()) as Record<string, unknown>).sort()).toEqual([
    'authAudience',
    'authClientId',
    'authDomain',
  ])
})
