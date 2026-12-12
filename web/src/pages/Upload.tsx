import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'

export function Upload() {
  usePageTitle('Upload')
  return (
    <>
      <div className="page-head">
        <h1>Upload</h1>
      </div>
      <EmptyState title="No uploads yet">
        Upload a comic panel, mark its speech bubbles, and record its credit. A moderator reviews it before it is
        public.
      </EmptyState>
    </>
  )
}
