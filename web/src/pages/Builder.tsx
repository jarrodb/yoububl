import { useAuth0 } from '@auth0/auth0-react'
import { useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { Link, useLocation, useNavigate, useParams, useSearchParams } from 'react-router'
import { memePath, saveMeme } from '../api/saved'
import type { ApiProblem, SaveRequest } from '../api/saved'
import { useApiVersion } from '../api/useApiVersion'
import { useAllBoards } from '../api/useBoards'
import { useSignIn } from '../auth/actions'
import { creditLine, useSource } from '../api/sources'
import type { SourceView } from '../api/sources'
import type { AddedBubble, LetteredArea, PreparedArea } from '../render/protocol'
import { Renderer } from '../render/renderer'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'
import { AddBar, AddedFields } from './builder/AddedFields'
import { AddedOverlay } from './builder/AddedOverlay'
import { SaveTo } from './builder/SaveTo'
import { addedReducer, initAdded, toRenderer, withBubbles } from './builder/added'
import type { Preset } from './builder/added'
import { clearDraft, stashDraft } from './builder/draft'
import { LetterQueue } from './builder/letterQueue'
import { useSeed } from './builder/remix'
import type { Seed } from './builder/remix'

export function Builder() {
  usePageTitle('Make')
  const { id = '' } = useParams()
  const [params] = useSearchParams()
  const from = params.get('from')
  const boardParam = params.get('board')
  const source = useSource(id)
  const version = useApiVersion()

  if (source.status === 'missing') {
    return (
      <EmptyState
        title="Panel not found"
        action={
          <Link to="/make" className="button">
            All panels
          </Link>
        }
      >
        It may have been taken down.
      </EmptyState>
    )
  }
  if (source.status === 'error' || version.status === 'error') {
    return <EmptyState title="The panel did not load">The server did not answer. Reload to try again.</EmptyState>
  }
  if (source.status === 'loading' || version.status === 'loading') {
    return <p className="status">Loading panel…</p>
  }
  return <Seeded
      key={`${source.source.id}|${from ?? ''}`}
      source={source.source}
      from={from}
      boardParam={boardParam}
      renderVersion={version.info.render}
    />
}

/** Waits for the starting point (a kept draft or a remixed meme), then opens the editor. */
function Seeded({
  source,
  from,
  boardParam,
  renderVersion,
}: {
  source: SourceView
  from: string | null
  boardParam: string | null
  renderVersion: string
}) {
  const seed = useSeed(source, from, boardParam)
  if (seed.status === 'loading') {
    return (
      <p className="status" role="status">
        Loading meme…
      </p>
    )
  }
  return <Editor source={source} from={from} boardParam={boardParam} renderVersion={renderVersion} seed={seed.seed} notice={seed.notice} />
}

type Phase = { kind: 'preparing' } | { kind: 'ready' } | { kind: 'failed'; message: string }

const LETTER_DELAY_MS = 120

/** Everything one letter call paints: the area texts and the added bubbles. */
interface Snapshot {
  texts: string[]
  added: AddedBubble[]
  /** Ids of the added bubbles, in order, to match results to bubbles. */
  ids: number[]
}

interface Shown {
  snap: Snapshot
  areas: LetteredArea[]
}

function sameText(a: Snapshot | null, b: Snapshot): boolean {
  if (a?.texts.length !== b.texts.length || a.added.length !== b.added.length) return false
  return a.texts.every((t, i) => t === b.texts[i]) && a.added.every((x, i) => x.text === b.added[i]?.text)
}

const SAVE_MESSAGES: Record<string, string> = {
  save_quota: 'You have saved as many memes as one day allows. Try again tomorrow.',
  save_in_flight: 'Another save is still running. Wait a moment, then save again.',
  busy: 'The server is busy. Try again in a moment.',
  empty: 'Type a line or add a bubble first.',
  text_too_long: 'A line is too long. Shorten it, then save again.',
  bad_added: 'An added bubble is not valid. Move or resize it, then save again.',
  bad_version: 'This page is out of date. Reload it, then save again.',
  bad_areas: 'This panel changed. Reload the page, then save again.',
}

const wait = (ms: number) =>
  new Promise<void>((resolve) => {
    setTimeout(resolve, ms)
  })

interface EditorProps {
  source: SourceView
  /** The ?from the page was opened with. */
  from: string | null
  /** The ?board the page was opened with. */
  boardParam: string | null
  renderVersion: string
  seed: Seed | null
  notice: string | null
}

function Editor({ source, from, boardParam, renderVersion, seed, notice }: EditorProps) {
  const { isAuthenticated, isLoading: authLoading } = useAuth0()
  const signIn = useSignIn()
  const navigate = useNavigate()
  const location = useLocation()
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const fieldRefs = useRef<(HTMLTextAreaElement | null)[]>([])
  const addedFieldRefs = useRef(new Map<number, HTMLTextAreaElement>())
  const addedButtonRefs = useRef(new Map<number, HTMLButtonElement>())
  const addFirstRef = useRef<HTMLButtonElement>(null)
  const rendererRef = useRef<Renderer | null>(null)
  const preparedRef = useRef<number | null>(null)
  const queueRef = useRef<LetterQueue<Snapshot> | null>(null)
  const lastSnapRef = useRef<Snapshot | null>(null)
  // Where focus goes once a bubble was added or removed and the page re-rendered.
  const focusAddedRef = useRef<number | null>(null)
  const focusAddRef = useRef(false)
  const areas = source.areas ?? []

  const [phase, setPhase] = useState<Phase>({ kind: 'preparing' })
  const [boxes, setBoxes] = useState<PreparedArea[]>([])
  const [texts, setTexts] = useState<string[]>(() => areas.map((_, i) => seed?.texts[i] ?? ''))
  const [added, dispatch] = useReducer(
    addedReducer,
    { w: source.width, h: source.height },
    (size: { w: number; h: number }) => withBubbles(initAdded(size), seed?.added ?? []),
  )
  // The meme this one remixes; dropped when the server says it is gone.
  const [parentId, setParentId] = useState<string | null>(seed?.parentId ?? null)
  const boards = useAllBoards(isAuthenticated)
  // Where it saves: a board's short ID, or null for a link. A draft or a board meme's remix decides first, then ?board.
  const [chosen, setChosen] = useState<string | null>(seed?.board !== undefined ? seed.board : boardParam)
  const boardLocked = seed?.boardLocked ?? false
  const boardKnown = boards.status === 'ready' && boards.boards.some((b) => b.id === chosen)
  // The destination stays what was chosen. When the list failed to load, or no longer has the board, saving waits
  // until the person retries or chooses another place: a meme meant for a board is never published as a link.
  const boardBlocked: 'error' | 'missing' | null =
    !isAuthenticated || chosen === null ? null : boards.status === 'error' ? 'error' : boards.status === 'ready' && !boardKnown ? 'missing' : null
  const board = chosen
  const [saving, setSaving] = useState(false)
  // Set when the draft could not be kept for sign-in; the content it was for.
  const [unkept, setUnkept] = useState<Snapshot | null>(null)
  // A refusal belongs to the content it was made for; an edit hides it.
  const [refusal, setRefusal] = useState<{ snap: Snapshot; message: string } | null>(null)
  const alive = useRef(true)
  // Focus that waits for the fields to unlock once a refused save settles.
  const afterSave = useRef<(() => void) | null>(null)
  const saveKey = useRef<{ snap: Snapshot; parentId: string | null; board: string | null; key: string } | null>(null)
  // What the canvas shows; Download waits until it is the current state.
  const [shown, setShown] = useState<Shown | null>(null)
  const [active, setActive] = useState<number | null>(null)

  const snap = useMemo<Snapshot>(
    () => ({ texts, added: toRenderer(added.bubbles), ids: added.bubbles.map((b) => b.id) }),
    [texts, added.bubbles],
  )

  // A kept draft is spent once the content changes; a save clears it too.
  const startSnap = useRef(snap)
  useEffect(() => {
    if (snap !== startSnap.current) clearDraft(source.id, from, boardParam)
  }, [snap, source.id, from, boardParam])

  useEffect(() => {
    alive.current = true
    return () => {
      alive.current = false
    }
  }, [])

  // Load the image, start the renderer, clear the balloons once.
  useEffect(() => {
    const abort = new AbortController()
    const renderer = new Renderer(renderVersion)
    rendererRef.current = renderer
    ;(async () => {
      const res = await fetch(source.image, { signal: abort.signal })
      if (!res.ok) throw new Error(`The image did not load (${res.status}).`)
      // No color management: the renderer must read the PNG's own values.
      const bitmap = await createImageBitmap(await res.blob(), { colorSpaceConversion: 'none', premultiplyAlpha: 'none' })
      const scratch = new OffscreenCanvas(bitmap.width, bitmap.height)
      const ctx = scratch.getContext('2d')
      if (!ctx) throw new Error('This browser cannot draw the panel.')
      ctx.drawImage(bitmap, 0, 0)
      const pixels = ctx.getImageData(0, 0, bitmap.width, bitmap.height)
      const canvas = canvasRef.current
      if (canvas) {
        canvas.width = bitmap.width
        canvas.height = bitmap.height
        canvas.getContext('2d')?.putImageData(pixels, 0, 0)
      }
      const prepared = await renderer.prepare(pixels, {
        source_id: source.id,
        areas: areas.map((a) => ({ seed: [a.seed?.[0] ?? 0, a.seed?.[1] ?? 0], tolerance: a.tolerance })),
      })
      if (abort.signal.aborted) {
        renderer.release(prepared.id)
        return
      }
      preparedRef.current = prepared.id
      setBoxes(prepared.areas)
      setPhase({ kind: 'ready' })
    })().catch((err: unknown) => {
      if (!abort.signal.aborted) setPhase({ kind: 'failed', message: err instanceof Error ? err.message : String(err) })
    })
    return () => {
      abort.abort()
      renderer.terminate()
      rendererRef.current = null
      preparedRef.current = null
    }
    // areas come with source; the effect reruns per panel via the key above.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [source.id, source.image, renderVersion])

  // One letter call in flight; newer requests replace each other and the last one always runs.
  useEffect(() => {
    if (phase.kind !== 'ready') return
    const renderer = rendererRef.current
    const id = preparedRef.current
    if (!renderer || id === null) return
    let alive = true
    const queue = new LetterQueue<Snapshot>(
      async (s) => {
        const { rgba, areas: result } = await renderer.letter(id, s.texts, s.added)
        if (!alive) return
        const canvas = canvasRef.current
        if (canvas) canvas.getContext('2d')?.putImageData(new ImageData(new Uint8ClampedArray(rgba), canvas.width, canvas.height), 0, 0)
        setShown({ snap: s, areas: result })
      },
      (err) => {
        if (alive) setPhase({ kind: 'failed', message: err instanceof Error ? err.message : String(err) })
      },
    )
    queueRef.current = queue
    return () => {
      alive = false
      queue.dispose()
      queueRef.current = null
    }
  }, [phase.kind])

  // Letter on every change. Typing waits for a short pause; moving and
  // resizing go straight to the queue, which drops the positions in between.
  useEffect(() => {
    const queue = queueRef.current
    if (!queue) return
    const typing = lastSnapRef.current !== null && !sameText(lastSnapRef.current, snap)
    lastSnapRef.current = snap
    const timer = setTimeout(
      () => {
        queue.request(snap)
      },
      typing ? LETTER_DELAY_MS : 0,
    )
    return () => {
      clearTimeout(timer)
    }
  }, [snap, phase.kind])

  useEffect(() => {
    const id = focusAddedRef.current
    if (id !== null) {
      focusAddedRef.current = null
      addedFieldRefs.current.get(id)?.focus()
    } else if (focusAddRef.current) {
      focusAddRef.current = false
      addFirstRef.current?.focus()
    }
  }, [added.bubbles.length])

  const ready = phase.kind === 'ready'
  const usable = areas.map((_, i) => ready && boxes[i] !== undefined && !boxes[i].leak)
  const hasText = snap.texts.some((t) => t.trim() !== '') || added.bubbles.length > 0
  const current = shown?.snap === snap

  // Results for the bubbles as they were when the canvas was last painted.
  const addedResult = (id: number): LetteredArea | undefined => {
    const at = shown?.snap.ids.indexOf(id) ?? -1
    return at < 0 ? undefined : shown?.areas[areas.length + at]
  }

  function addBubble(preset: Preset) {
    focusAddedRef.current = added.nextId
    dispatch({ type: 'add', preset })
  }

  function removeBubble(id: number) {
    focusAddRef.current = true
    dispatch({ type: 'remove', id })
  }

  function download() {
    canvasRef.current?.toBlob((blob) => {
      if (!blob) return
      const url = URL.createObjectURL(blob)
      const a = document.createElement('a')
      a.href = url
      a.download = `yoububl-${source.id.slice(0, 8)}.png`
      a.click()
      setTimeout(() => {
        URL.revokeObjectURL(url)
      }, 0)
    }, 'image/png')
  }

  // The fields are disabled while a save runs; focus moves once they are enabled again.
  useEffect(() => {
    if (saving) return
    afterSave.current?.()
    afterSave.current = null
  }, [saving])

  const shownRefusal = refusal?.snap === snap ? refusal.message : null

  /** Words for a refusal, and focus on the field it names. */
  function refuse(problem: ApiProblem) {
    let message = problem.code ? SAVE_MESSAGES[problem.code] : undefined
    if (problem.code === 'text_overflow') {
      const at = problem.area ?? -1
      if (at >= 0 && at < areas.length) {
        message = `Bubble ${String(at + 1)} is full. Shorten its line, then save again.`
        afterSave.current = () => fieldRefs.current[at]?.focus()
      } else if (at >= areas.length && at - areas.length < snap.ids.length) {
        const n = at - areas.length
        message = `Added bubble ${String(n + 1)} is full. Shorten its line or make it larger, then save again.`
        const id = snap.ids[n]
        afterSave.current = () => {
          if (id !== undefined) addedFieldRefs.current.get(id)?.focus()
        }
      } else {
        message = 'A bubble is full. Shorten its line, then save again.'
      }
    } else if (problem.code === 'bad_board') {
      message = 'You can no longer save to that board. Choose another place to save to.'
      // The list may be stale: ask again, and the picker says if the board is gone.
      boards.reload()
    } else if (problem.code === 'parent_board') {
      message = 'A remix of a board meme has to be saved to that same board.'
    } else if (problem.code === 'bad_parent') {
      message = 'The meme you are remixing is no longer available. Save again to post this as a new meme.'
      setParentId(null)
    } else if (problem.status === 401) {
      message = 'Your session ended. Sign in again, then save.'
    } else if (problem.status === 0) {
      message = 'The meme could not be saved. Check your connection and try again.'
    }
    setRefusal({ snap, message: message ?? problem.detail ?? 'The meme could not be saved. Try again.' })
  }

  function startSignIn() {
    signIn(location.pathname + location.search).catch(() => {
      setRefusal({ snap, message: 'Sign-in did not start. Try again.' })
    })
  }

  async function save() {
    if (saving || boardBlocked !== null) return
    if (!isAuthenticated) {
      // The draft rides through sign-in in this tab and is restored on return.
      // If the browser will not keep it, ask before leaving: sign-in would lose the work.
      if (!stashDraft(source.id, { texts, added: added.bubbles, parentId, from, entry: boardParam, board: chosen, boardLocked })) {
        setUnkept(snap)
        return
      }
      startSignIn()
      return
    }
    // One key per draft state, so a retry of the same content cannot save twice.
    // Saving elsewhere is a different save, so Save to changing makes a new key too.
    if (saveKey.current?.snap !== snap || saveKey.current.parentId !== parentId || saveKey.current.board !== board) {
      saveKey.current = { snap, parentId, board, key: crypto.randomUUID() }
    }
    const body: SaveRequest = {
      source_id: source.id,
      content: { version: 2, areas: areas.map((a, i) => ({ area_id: a.id, text: snap.texts[i] ?? '' })), added: snap.added },
      idempotency_key: saveKey.current.key,
      ...(parentId ? { parent_id: parentId } : {}),
      ...(board ? { board_id: board } : {}),
    }
    setSaving(true)
    setRefusal(null)
    let out = await saveMeme(body)
    if (!out.ok && out.problem.code === 'busy') {
      await wait((out.problem.retryAfter ?? 2) * 1000)
      if (!alive.current) return
      out = await saveMeme(body)
    }
    if (!alive.current) return
    setSaving(false)
    if (out.ok) {
      clearDraft(source.id, from, boardParam)
      void navigate(memePath(out.data.id), { state: { share: true } })
      return
    }
    refuse(out.problem)
  }

  return (
    <div
      className="builder"
      onKeyDown={(e) => {
        if (e.key === 'Escape' && added.selected !== null) dispatch({ type: 'select', id: null })
      }}
    >
      <div className="builder-panel">
        <div
          className="builder-stage"
          inert={saving}
          style={{ aspectRatio: `${source.width} / ${source.height}`, ['--ratio' as string]: source.width / source.height }}
          onPointerDown={(e) => {
            // A press on the bare panel clears the selection.
            if (e.target === e.currentTarget || e.target === canvasRef.current) dispatch({ type: 'select', id: null })
          }}
        >
          <canvas ref={canvasRef} className="builder-canvas" aria-label={`Panel: ${source.title}`} />
          {boxes.map((b, i) =>
            usable[i] ? (
              <button
                key={areas[i]?.id ?? i}
                type="button"
                className="bubble-hit"
                data-active={active === i || undefined}
                style={{
                  left: `${b.box[0] * 100}%`,
                  top: `${b.box[1] * 100}%`,
                  width: `${(b.box[2] - b.box[0]) * 100}%`,
                  height: `${(b.box[3] - b.box[1]) * 100}%`,
                }}
                aria-label={`Edit bubble ${i + 1}`}
                onClick={() => fieldRefs.current[i]?.focus()}
              />
            ) : null,
          )}
          <AddedOverlay
            bubbles={added.bubbles}
            selected={added.selected}
            dispatch={dispatch}
            onRemove={removeBubble}
            onActivate={(id) => addedFieldRefs.current.get(id)?.focus()}
            buttonRefs={addedButtonRefs}
          />
          {phase.kind === 'preparing' && <div className="builder-veil">Clearing the bubbles…</div>}
        </div>
        <p className="credit">
          {creditLine(source)}. {source.title}.{' '}
          {source.source_url && (
            <a href={source.source_url} target="_blank" rel="noreferrer">
              Source
            </a>
          )}{' '}
          Public domain.
        </p>
      </div>

      <div className="builder-side">
        {notice && (
          <p className="field-note" role="status">
            {notice}
          </p>
        )}
        {phase.kind === 'failed' && (
          <p className="form-error" role="alert">
            {phase.message}
          </p>
        )}
        {/* Nothing here changes while a save runs, so the saved content is what is on screen. */}
        <fieldset className="builder-fields" disabled={saving}>
          <AddBar count={added.bubbles.length} disabled={!ready} onAdd={addBubble} firstRef={addFirstRef} />
          <ol className="bubble-fields">
            {areas.map((a, i) => (
              <li key={a.id}>
                <label htmlFor={`bubble-${i}`}>Bubble {i + 1}</label>
                <textarea
                  id={`bubble-${i}`}
                  ref={(el) => {
                    fieldRefs.current[i] = el
                  }}
                  rows={2}
                  maxLength={2000}
                  value={texts[i] ?? ''}
                  disabled={!usable[i]}
                  placeholder={usable[i] ? 'Type a line' : undefined}
                  onFocus={() => {
                    setActive(i)
                    dispatch({ type: 'select', id: null })
                  }}
                  onBlur={() => {
                    setActive((cur) => (cur === i ? null : cur))
                  }}
                  onChange={(e) => {
                    const v = e.target.value
                    setTexts((cur) => cur.map((t, j) => (j === i ? v : t)))
                  }}
                />
                {shown?.areas[i]?.overflow && <p className="field-note">This bubble is full.</p>}
              </li>
            ))}
          </ol>
          <AddedFields
            bubbles={added.bubbles}
            selected={added.selected}
            resultFor={addedResult}
            dispatch={dispatch}
            onRemove={removeBubble}
            fieldRefs={addedFieldRefs}
            onFieldFocus={(id) => {
              dispatch({ type: 'select', id })
            }}
          />
        </fieldset>
        <fieldset className="builder-fields" disabled={saving}>
          <SaveTo
            boards={boards}
            signedIn={isAuthenticated}
            value={board}
            blocked={boardBlocked}
            onRetry={boards.reload}
            locked={boardLocked}
            lockedName={boards.boards.find((b) => b.id === chosen)?.name ?? null}
            onChange={setChosen}
          />
        </fieldset>
        <div className="builder-actions">
          <button
            type="button"
            className="button button-primary"
            onClick={() => {
              void save()
            }}
            disabled={!hasText || !ready || saving || authLoading || boardBlocked !== null}
          >
            {saving ? 'Saving' : 'Save and share'}
          </button>
          <button type="button" className="button" onClick={download} disabled={!hasText || !current || !ready}>
            Download
          </button>
        </div>
        {saving && (
          <p className="field-note" role="status">
            Saving your meme
          </p>
        )}
        {unkept === snap && (
          <div className="confirm" role="alert">
            <p>This browser cannot keep your draft through sign-in, so it would be lost. Download a copy first, or sign in anyway.</p>
            <div className="form-actions">
              <button type="button" className="button" onClick={download} disabled={!current || !ready}>
                Download a copy
              </button>
              <button type="button" className="button" onClick={startSignIn}>
                Sign in anyway
              </button>
            </div>
          </div>
        )}
        {shownRefusal && (
          <p className="form-error" role="alert">
            {shownRefusal}
          </p>
        )}
        {!isAuthenticated && !authLoading && (
          <p className="field-note">Sign in to save and share. Download needs no account.</p>
        )}
      </div>
    </div>
  )
}
