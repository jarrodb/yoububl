import '@testing-library/jest-dom/vitest'
import { cleanup } from '@testing-library/react'
import { afterEach, beforeAll } from 'vitest'
import { client } from '../client/client.gen'

beforeAll(() => {
  // Browsers resolve /api/v1 paths against the page; Node's Request needs an
  // absolute URL.
  client.setConfig({ baseUrl: window.location.origin })
})

afterEach(() => {
  cleanup()
})
