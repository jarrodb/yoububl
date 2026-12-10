import { defineConfig, devices } from '@playwright/test'

// End-to-end against the kind cluster (`just up`). The dev CA is not in the
// browser's store, so certificate errors are ignored. Set YOUBUBL_GATEWAY_IP
// to map *.yoububl.test in the browser when hosts entries are absent.
const gateway = process.env.YOUBUBL_GATEWAY_IP

export default defineConfig({
  testDir: './e2e',
  timeout: 60_000,
  expect: { timeout: 15_000 },
  fullyParallel: false,
  workers: 1,
  reporter: [['list']],
  outputDir: process.env.PW_OUTPUT_DIR ?? 'test-results',
  use: {
    baseURL: process.env.YOUBUBL_WEB_URL ?? 'https://yoububl.test',
    ignoreHTTPSErrors: true,
    reducedMotion: 'reduce',
    launchOptions: {
      args: gateway ? [`--host-resolver-rules=MAP yoububl.test ${gateway},MAP *.yoububl.test ${gateway}`] : [],
    },
    trace: 'retain-on-failure',
  },
  projects: [
    { name: 'desktop', use: { ...devices['Desktop Chrome'], viewport: { width: 1280, height: 800 } } },
    { name: 'phone', use: { ...devices['Pixel 7'] } },
  ],
})
