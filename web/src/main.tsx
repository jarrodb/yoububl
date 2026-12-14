import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { BrowserRouter } from 'react-router'
import { App } from './App'
import { AuthProvider } from './auth/AuthProvider'
import { loadConfig } from './config'
import { ConfigContext } from './config-context'
import '@fontsource-variable/geist'
import './styles/tokens.css'
import './styles/base.css'
import './styles/app.css'

const root = document.getElementById('root')
if (!root) throw new Error('missing #root element')

try {
  const config = await loadConfig()
  createRoot(root).render(
    <StrictMode>
      <ConfigContext value={config}>
        <BrowserRouter>
          <AuthProvider>
            <App />
          </AuthProvider>
        </BrowserRouter>
      </ConfigContext>
    </StrictMode>,
  )
} catch (err) {
  // No config, no sign-in: say so plainly instead of a blank page.
  const main = document.createElement('main')
  main.className = 'startup-error'
  const h1 = document.createElement('h1')
  h1.textContent = 'yoububl could not start'
  const p = document.createElement('p')
  p.textContent = err instanceof Error ? err.message : String(err)
  main.append(h1, p)
  root.replaceChildren(main)
}
