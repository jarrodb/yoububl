import { Route, Routes } from 'react-router'
import { Funnies } from './pages/Funnies'
import { Make } from './pages/Make'
import { NotFound } from './pages/NotFound'
import { Upload } from './pages/Upload'
import { Shell } from './shell/Shell'

export function App() {
  return (
    <Routes>
      <Route element={<Shell />}>
        <Route index element={<Funnies />} />
        <Route path="make" element={<Make />} />
        <Route path="upload" element={<Upload />} />
        <Route path="*" element={<NotFound />} />
      </Route>
    </Routes>
  )
}
