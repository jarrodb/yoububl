import { Route, Routes } from 'react-router'
import { MeProvider } from './auth/MeProvider'
import { RequireSignIn } from './auth/RequireSignIn'
import { Account } from './pages/Account'
import { Board } from './pages/Board'
import { Boards } from './pages/Boards'
import { Builder } from './pages/Builder'
import { Funnies } from './pages/Funnies'
import { Join } from './pages/Join'
import { Make } from './pages/Make'
import { Meme } from './pages/Meme'
import { Mod } from './pages/Mod'
import { Notifications } from './pages/Notifications'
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
            path="mod"
            element={
              <RequireSignIn>
                <Mod />
              </RequireSignIn>
            }
          />
          <Route path="join/:token" element={<Join />} />
          <Route
            path="boards"
            element={
              <RequireSignIn>
                <Boards />
              </RequireSignIn>
            }
          />
          <Route
            path="b/:id"
            element={
              <RequireSignIn>
                <Board />
              </RequireSignIn>
            }
          />
          <Route
            path="account/notifications"
            element={
              <RequireSignIn>
                <Notifications />
              </RequireSignIn>
            }
          />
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
