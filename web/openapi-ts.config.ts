import { defineConfig } from '@hey-api/openapi-ts'

// The client is generated from the API contract and committed, so the image
// builds from web/ alone. Regenerate with `npm run gen` after api/openapi.yaml
// changes.
export default defineConfig({
  input: '../api/openapi.yaml',
  output: 'src/client',
  // Same origin: the gateway or tunnel sends /api/* to the API on every host.
  plugins: [{ name: '@hey-api/client-fetch', baseUrl: false }],
})
