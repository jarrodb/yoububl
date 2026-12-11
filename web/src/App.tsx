import { Route, Routes } from 'react-router'
import { MeProvider } from './auth/MeProvider'
import { RequireSignIn } from './auth/RequireSignIn'
import { Account } from './pages/Account'
import { Builder } from './pages/Builder'
import { Funnies } from './pages/Funnies'
import { Make } from './pages/Make'
import { Meme } from './pages/Meme'
import { MyMemes } from './pages/MyMemes'
import { NotFound } from './pages/NotFound'
import { Upload } from './pages/Upload'
import { Welcome } from './pages/Welcome'
import { Shell } from './shell/Shell'

export function App() {
  return (
    <MeProvider>
      <Routes>
        <Route element={<Shell />}>
          <Route index element={<Funnies />} />
          <Route path="make" element={<Make />} />
          <Route path="make/:id" element={<Builder />} />
          <Route path="upload" element={<Upload />} />
          <Route
            path="welcome"
            element={
              <RequireSignIn>
                <Welcome />
              </RequireSignIn>
            }
          />
          <Route
            path="account"
            element={
              <RequireSignIn>
                <Account />
              </RequireSignIn>
            }
          />
          <Route path="m/:id" element={<Meme />} />
          <Route
            path="account/memes"
            element={
              <RequireSignIn>
                <MyMemes />
              </RequireSignIn>
            }
          />
          <Route path="*" element={<NotFound />} />
        </Route>
      </Routes>
    </MeProvider>
  )
}
