import { useCallback, useState } from 'react'
import type { ReactNode, RefObject } from 'react'
import { Link } from 'react-router'
import { usePaged } from '../../api/paged'
import type { Paged, PageOf } from '../../api/paged'
import {
  approve,
  decide,
  fetchModActions,
  fetchModAppeals,
  fetchModReports,
  fetchModSubmissions,
  hide,
  reject,
  removeByMod,
  restore,
  suspend,
  unfeature,
  unsuspend,
} from '../../api/moderation'
import type { ModActionItem, ModAppealItem, ModReportItem, ModSubmissionItem } from '../../api/moderation'
import type { ApiProblem, Outcome } from '../../api/saved'
import { EmptyState } from '../../shell/EmptyState'
import { useLoadMore } from '../../shell/useLoadMore'
import { useSignedImages } from '../../shell/useSignedImages'
import { accountAge, formatWhen } from './format'
import { ModMeme } from './ModMeme'
import { ReasonAction } from './ReasonAction'
import { modRefusal, staleLine } from './words'

const PAGE = 12

/** The log rows that name a meme taken down, which can be put back while it is still down. */
const RESTORABLE: readonly string[] = ['hide', 'remove', 'auto_hide']

/** What a queue tells the page: an item left, an item went stale, or a note to show. */
export interface QueueEvents {
  /** An action resolved an item, so counts may have changed. */
  onChanged: () => void
  /** A line for the status region. */
  say: (line: string) => void
}

function useQueue<T>(
  fetchPage: (cursor: string | null, limit: number, signal?: AbortSignal) => Promise<Outcome<PageOf<T>>>,
  keyOf: (item: T) => string,
) {
  const load = useCallback(
    async (cursor: string | null, signal?: AbortSignal) => {
      const out = await fetchPage(cursor, PAGE, signal)
      if (!out.ok) throw new Error('queue did not load')
      return out.data
    },
    [fetchPage],
  )
  const { state, more, refresh: refetch } = usePaged<T>(load)
  // Acted on here: out of the list at once, until the server's own list arrives. That list is the truth, so a
  // meme that is reported again after it was dismissed comes back instead of staying hidden by this set.
  const [gone, setGone] = useState<ReadonlySet<string>>(new Set())
  const sentinel = useLoadMore<HTMLDivElement>(state.status === 'ready' && state.next !== null && !state.loadingMore, more)
  const items = state.items.filter((i) => !gone.has(keyOf(i)))
  /** Fetches the pages on screen again and drops the optimistic exclusions once they are in. */
  const refresh = useCallback(async () => {
    await refetch()
    setGone(new Set())
  }, [refetch])
  const leave = (item: T) => {
    setGone((cur) => new Set(cur).add(keyOf(item)))
    void refresh()
  }
  // The images are signed and run out: fresh URLs after a long absence or when one fails.
  const onImageError = useSignedImages(() => {
    void refresh()
  })
  return { state, items, more, refresh, leave, sentinel, onImageError }
}

function Body<T>({
  state,
  items,
  empty,
  more,
  sentinel,
  list = true,
  children,
}: {
  state: Paged<T>
  items: T[]
  empty: string
  more: () => void
  sentinel: RefObject<HTMLDivElement | null>
  /** The children are queue items to put in a list; false for a table that brings its own markup. */
  list?: boolean
  children: ReactNode
}) {
  return (
    <>
      {state.status === 'loading' && (
        <p className="status" role="status">
          Loading…
        </p>
      )}
      {state.status === 'error' && <EmptyState title="The queue did not load">The server did not answer. Reload to try again.</EmptyState>}
      {state.status === 'ready' && items.length === 0 && !state.next && <EmptyState title="Nothing waiting">{empty}</EmptyState>}
      {items.length > 0 && (list ? <ol className="queue">{children}</ol> : children)}
      {state.status === 'ready' && state.next && (
        <div className="more" ref={sentinel}>
          {state.loadingMore ? (
            <p className="status">Loading more…</p>
          ) : (
            <button type="button" className="button" onClick={more}>
              More
            </button>
          )}
        </div>
      )}
    </>
  )
}

/** The props every action needs to report back. */
function actionProps(events: QueueEvents, refresh: () => Promise<void>, leaves: () => void) {
  return {
    onDone: () => {
      leaves()
      events.onChanged()
    },
    onStale: (problem: ApiProblem) => {
      events.say(staleLine(problem))
      void refresh()
      events.onChanged()
    },
    failure: modRefusal,
  }
}

function handleOf(h: string | null): string {
  return h ? `@${h}` : 'an account with no handle'
}

export function SubmissionsQueue({ events }: { events: QueueEvents }) {
  const q = useQueue<ModSubmissionItem>(fetchModSubmissions, (i) => i.id)
  return (
    <Body state={q.state} items={q.items} empty="No submissions are waiting for review." more={q.more} sentinel={q.sentinel}>
      {q.items.map((s) => {
        const props = actionProps(events, q.refresh, () => {
          q.leave(s)
        })
        return (
          <ModMeme
            key={s.id}
            meme={s.meme}
            onImageError={q.onImageError}
            actions={
              <>
                <ReasonAction
                  label="Approve"
                  ariaLabel={`Approve ${s.meme.id}`}
                  confirmLabel="Approve"
                  busyLabel="Approving"
                  reason="none"
                  tone="primary"
                  run={() => approve(s.id)}
                  {...props}
                />
                <ReasonAction
                  label="Reject"
                  ariaLabel={`Reject ${s.meme.id}`}
                  confirmLabel="Reject submission"
                  busyLabel="Rejecting"
                  reason
                  prompt="Reason, shown to the author"
                  tone="danger"
                  run={(reason) => reject(s.id, reason)}
                  {...props}
                />
                {s.meme.status === 'published' && (
                  <ReasonAction
                    label="Hide"
                    ariaLabel={`Hide ${s.meme.id}`}
                    confirmLabel="Hide meme"
                    busyLabel="Hiding"
                    reason
                    prompt="Reason, shown to the author"
                    run={(reason) => hide(s.meme.id, reason)}
                    // The submission stays until it is decided; the meme is down, so the item shows that.
                    onDone={() => {
                      events.say('Hidden. Reject the submission when you are done with it.')
                      events.onChanged()
                      void q.refresh()
                    }}
                    onStale={props.onStale}
                    failure={modRefusal}
                  />
                )}
              </>
            }
          >
            <p className="queue-facts">
              Submitted {formatWhen(s.created_at)} by {handleOf(s.submitter.handle)}, account {accountAge(s.submitter.account_created_at)}
            </p>
          </ModMeme>
        )
      })}
    </Body>
  )
}

/** Hide, remove, restore or dismiss, unfeature, and suspend the author: what a report or an appeal can lead to. */
function MemeActions({
  meme,
  events,
  refresh,
  leave,
}: {
  meme: ModReportItem['meme']
  events: QueueEvents
  refresh: () => Promise<void>
  /** Takes the item out of this queue. */
  leave: () => void
}) {
  const id = meme.id
  const author = meme.author.handle
  // Hiding, removing and restoring close the meme's open reports, so it leaves the queue.
  const resolving = actionProps(events, refresh, leave)
  // Unfeaturing and suspending change the meme or its author but leave the item where it is.
  const staying = {
    ...resolving,
    onDone: () => {
      events.say('Done.')
      events.onChanged()
    },
  }
  return (
    <>
      {meme.status === 'published' && (
        <ReasonAction
          label="Hide"
          ariaLabel={`Hide ${id}`}
          confirmLabel="Hide meme"
          busyLabel="Hiding"
          reason
          prompt="Reason, shown to the author"
          run={(reason) => hide(id, reason)}
          {...resolving}
        />
      )}
      {meme.status !== 'removed' && (
        <ReasonAction
          label="Remove"
          ariaLabel={`Remove ${id}`}
          confirmLabel="Remove meme"
          busyLabel="Removing"
          reason
          prompt="Reason, shown to the author"
          tone="danger"
          run={(reason) => removeByMod(id, reason)}
          {...resolving}
        />
      )}
      <ReasonAction
        label={meme.status === 'published' ? 'Dismiss reports' : 'Restore'}
        ariaLabel={`${meme.status === 'published' ? 'Dismiss reports on' : 'Restore'} ${id}`}
        confirmLabel={meme.status === 'published' ? 'Dismiss reports' : 'Restore meme'}
        busyLabel="Working"
        reason={false}
        run={(reason) => restore(id, meme.status, reason)}
        {...resolving}
      />
      {meme.featured && (
        <ReasonAction
          label="Unfeature"
          ariaLabel={`Unfeature ${id}`}
          confirmLabel="Take out of Funnies"
          busyLabel="Working"
          reason
          prompt="Reason, shown to the author"
          run={(reason) => unfeature(id, reason)}
          {...staying}
        />
      )}
      {author && (
        <ReasonAction
          label="Suspend author"
          ariaLabel={`Suspend @${author}`}
          confirmLabel={`Suspend @${author}`}
          busyLabel="Suspending"
          reason
          prompt="Reason, shown to the account"
          tone="danger"
          run={(reason) => suspend(author, reason)}
          {...staying}
        />
      )}
    </>
  )
}

export function ReportsQueue({ events }: { events: QueueEvents }) {
  const q = useQueue<ModReportItem>(fetchModReports, (i) => i.meme.id)
  return (
    <Body state={q.state} items={q.items} empty="No memes have open reports." more={q.more} sentinel={q.sentinel}>
      {q.items.map((r) => {
        return (
          <ModMeme
            key={r.meme.id}
            meme={r.meme}
            onImageError={q.onImageError}
            actions={
              <MemeActions
                meme={r.meme}
                events={events}
                refresh={q.refresh}
                leave={() => {
                  q.leave(r)
                }}
              />
            }
          >
            <p className="queue-facts">Open reports weigh {r.open_weight}. Three hide a meme.</p>
            <ul className="queue-lines" aria-label={`Reports on ${r.meme.id}`}>
              {(r.reports ?? []).map((e) => (
                <li key={`${e.created_at}-${e.reporter ?? ''}`}>
                  <strong>{e.reason}</strong>
                  {e.note ? `: ${e.note}` : ''} by {handleOf(e.reporter)}, {formatWhen(e.created_at)}
                </li>
              ))}
            </ul>
          </ModMeme>
        )
      })}
    </Body>
  )
}

export function AppealsQueue({ events }: { events: QueueEvents }) {
  const q = useQueue<ModAppealItem>(fetchModAppeals, (i) => i.id)
  return (
    <Body state={q.state} items={q.items} empty="No appeals are waiting." more={q.more} sentinel={q.sentinel}>
      {q.items.map((a) => {
        const props = actionProps(events, q.refresh, () => {
          q.leave(a)
        })
        return (
          <ModMeme
            key={a.id}
            meme={a.meme}
            onImageError={q.onImageError}
            actions={
              <>
                <ReasonAction
                  label="Reverse"
                  ariaLabel={`Reverse the ${a.action.action} on ${a.meme.id}`}
                  confirmLabel="Reverse and restore"
                  busyLabel="Working"
                  reason
                  prompt="Reason, shown to the author"
                  tone="primary"
                  run={(reason) => decide(a.id, 'reverse', reason)}
                  {...props}
                />
                <ReasonAction
                  label="Uphold"
                  ariaLabel={`Uphold the ${a.action.action} on ${a.meme.id}`}
                  confirmLabel="Uphold the decision"
                  busyLabel="Working"
                  reason
                  prompt="Reason, shown to the author"
                  run={(reason) => decide(a.id, 'uphold', reason)}
                  {...props}
                />
              </>
            }
          >
            <p className="queue-facts">
              Appeal of a {a.action.action.replace('_', ' ')} by {a.action.actor_handle ? `@${a.action.actor_handle}` : 'the system'},{' '}
              {formatWhen(a.action.created_at)}
              {a.action.reason ? `: ${a.action.reason}` : ''}
            </p>
            <p>
              <strong>Author&apos;s note:</strong> {a.note}
            </p>
          </ModMeme>
        )
      })}
    </Body>
  )
}

export function LogList({ events }: { events: QueueEvents }) {
  const q = useQueue<ModActionItem>(fetchModActions, (i) => i.id)
  return (
    <Body state={q.state} items={q.items} empty="Nothing has been done yet." more={q.more} sentinel={q.sentinel} list={false}>
      <table className="log">
          <thead>
            <tr>
              <th scope="col">When</th>
              <th scope="col">Who</th>
              <th scope="col">Action</th>
              <th scope="col">Meme</th>
              <th scope="col">Account</th>
              <th scope="col">Reason</th>
              <th scope="col">
                <span className="visually-hidden">Undo</span>
              </th>
            </tr>
          </thead>
          <tbody>
            {q.items.map((a) => (
              <tr key={a.id}>
                <td>{formatWhen(a.created_at)}</td>
                <td>{a.actor_handle ? `@${a.actor_handle}` : 'System'}</td>
                <td>{a.action.replace('_', ' ')}</td>
                <td>{a.meme_id ? <Link to={`/m/${a.meme_id}`}>{a.meme_id}</Link> : ''}</td>
                <td>{a.target_handle ? `@${a.target_handle}` : ''}</td>
                <td>{a.reason ?? ''}</td>
                <td>
                  {RESTORABLE.includes(a.action) && a.meme_id && (a.meme_status === 'hidden' || a.meme_status === 'removed') && (
                    <ReasonAction
                      label="Restore"
                      ariaLabel={`Restore ${a.meme_id}`}
                      confirmLabel="Restore meme"
                      busyLabel="Working"
                      reason={false}
                      run={(reason) => restore(a.meme_id ?? '', a.meme_status === 'removed' ? 'removed' : 'hidden', reason)}
                      onDone={() => {
                        events.say(`${a.meme_id ?? ''} is back.`)
                        events.onChanged()
                        void q.refresh()
                      }}
                      onStale={(problem) => {
                        events.say(staleLine(problem))
                        void q.refresh()
                      }}
                      failure={modRefusal}
                    />
                  )}
                  {a.action === 'suspend' && a.target_handle && (
                    <ReasonAction
                      label="Unsuspend"
                      ariaLabel={`Unsuspend @${a.target_handle}`}
                      confirmLabel={`Unsuspend @${a.target_handle}`}
                      busyLabel="Working"
                      reason={false}
                      run={(reason) => unsuspend(a.target_handle ?? '', reason)}
                      onDone={() => {
                        events.say(`@${a.target_handle ?? ''} can use the site again.`)
                        void q.refresh()
                      }}
                      onStale={(problem) => {
                        events.say(staleLine(problem))
                        void q.refresh()
                      }}
                      failure={modRefusal}
                    />
                  )}
                </td>
              </tr>
            ))}
          </tbody>
      </table>
    </Body>
  )
}
