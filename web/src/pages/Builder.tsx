import { useEffect, useMemo, useReducer, useRef, useState } from 'react'
import { Link, useParams } from 'react-router'
import { useApiVersion } from '../api/useApiVersion'
import { creditLine, useSource } from '../api/sources'
import type { SourceView } from '../api/sources'
import type { AddedBubble, LetteredArea, PreparedArea } from '../render/protocol'
import { Renderer } from '../render/renderer'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'
import { AddBar, AddedFields } from './builder/AddedFields'
import { AddedOverlay } from './builder/AddedOverlay'
import { addedReducer, initAdded, toRenderer } from './builder/added'
import type { Preset } from './builder/added'
import { LetterQueue } from './builder/letterQueue'

export function Builder() {
  usePageTitle('Make')
  const { id = '' } = useParams()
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
  return <Editor key={source.source.id} source={source.source} renderVersion={version.info.render} />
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

function Editor({ source, renderVersion }: { source: SourceView; renderVersion: string }) {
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
  const [texts, setTexts] = useState<string[]>(() => areas.map(() => ''))
  const [added, dispatch] = useReducer(addedReducer, { w: source.width, h: source.height }, initAdded)
  // What the canvas shows; Download waits until it is the current state.
  const [shown, setShown] = useState<Shown | null>(null)
  const [active, setActive] = useState<number | null>(null)

  const snap = useMemo<Snapshot>(
    () => ({ texts, added: toRenderer(added.bubbles), ids: added.bubbles.map((b) => b.id) }),
    [texts, added.bubbles],
  )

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
        {phase.kind === 'failed' && (
          <p className="form-error" role="alert">
            {phase.message}
          </p>
        )}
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
        <div className="builder-actions">
          <button type="button" className="button button-primary" onClick={download} disabled={!hasText || !current || !ready}>
            Download
          </button>
          <button type="button" className="button" disabled title="Posting opens with sign-in.">
            Post
          </button>
        </div>
        <p className="field-note">Posting opens with sign-in. Download keeps a copy for now.</p>
      </div>
    </div>
  )
}
