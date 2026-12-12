import '@testing-library/jest-dom/vitest'
import { cleanup, configure } from '@testing-library/react'
import { afterEach, beforeAll } from 'vitest'
import { client } from '../client/client.gen'

// The first full-app render in a file can pass the 1 s default under a loaded
// parallel run. A longer wait only slows a test that is already failing.
configure({ asyncUtilTimeout: 3000 })

beforeAll(() => {
  // Browsers resolve /api/v1 paths against the page; Node's Request needs an
  // absolute URL.
  client.setConfig({ baseUrl: window.location.origin })
})

afterEach(() => {
  cleanup()
})
