import { useCallback, useEffect, useState } from 'react'
import { useSearchParams } from 'react-router'
import { fetchModCounts, isModeratorRole } from '../api/moderation'
import type { ModCounts } from '../api/moderation'
import { useMe } from '../auth/me-context'
import { Tabs } from '../shell/Tabs'
import type { TabSpec } from '../shell/Tabs'
import { usePageTitle } from '../shell/usePageTitle'
import { AppealsQueue, LogList, ReportsQueue, SubmissionsQueue } from './mod/Queues'
import { NotFound } from './NotFound'

type TabId = 'submissions' | 'reports' | 'appeals' | 'log'

const TAB_IDS: readonly TabId[] = ['submissions', 'reports', 'appeals', 'log']

function asTab(value: string | null): TabId {
  return TAB_IDS.find((t) => t === value) ?? 'submissions'
}

/** Only moderators and admins see the queue; everyone else gets the page that does not exist. */
export function Mod() {
  const { me, loading } = useMe()
  usePageTitle('Moderation')
  if (loading && !me) {
    return (
      <p className="status status-fill" role="status">
        Loading…
      </p>
    )
  }
  if (!me || !isModeratorRole(me.role)) return <NotFound />
  return <Queue />
}

function Queue() {
  const [params, setParams] = useSearchParams()
  const tab = asTab(params.get('tab'))
  const [counts, setCounts] = useState<ModCounts | null>(null)
  // The latest thing the page has to say: an item went stale, or an action went through.
  const [line, setLine] = useState('')

  const reload = useCallback(() => {
    void fetchModCounts().then((out) => {
      if (out.ok) setCounts(out.data)
    })
  }, [])

  useEffect(() => {
    reload()
  }, [reload])

  const tabs: TabSpec<TabId>[] = [
    { id: 'submissions', label: 'Submissions', count: counts?.submissions },
    { id: 'reports', label: 'Reports', count: counts?.reports },
    { id: 'appeals', label: 'Appeals', count: counts?.appeals },
    { id: 'log', label: 'Log' },
  ]
  const events = { onChanged: reload, say: setLine }

  return (
    <div>
      <div className="page-head">
        <h1>Moderation</h1>
      </div>
      <Tabs
        tabs={tabs}
        value={tab}
        label="Moderation queues"
        onChange={(id) => {
          setLine('')
          setParams({ tab: id }, { replace: true })
        }}
      >
        <p className="queue-status" role="status">
          {line}
        </p>
        {tab === 'submissions' && <SubmissionsQueue events={events} />}
        {tab === 'reports' && <ReportsQueue events={events} />}
        {tab === 'appeals' && <AppealsQueue events={events} />}
        {tab === 'log' && <LogList events={events} />}
      </Tabs>
    </div>
  )
}
