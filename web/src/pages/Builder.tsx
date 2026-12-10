import { useEffect, useRef, useState } from 'react'
import { Link, useParams } from 'react-router'
import { useApiVersion } from '../api/useApiVersion'
import { creditLine, useSource } from '../api/sources'
import type { SourceView } from '../api/sources'
import type { LetteredArea, PreparedArea } from '../render/protocol'
import { Renderer } from '../render/renderer'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'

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

function Editor({ source, renderVersion }: { source: SourceView; renderVersion: string }) {
  const canvasRef = useRef<HTMLCanvasElement>(null)
  const fieldRefs = useRef<(HTMLTextAreaElement | null)[]>([])
  const rendererRef = useRef<Renderer | null>(null)
  const preparedRef = useRef<number | null>(null)
  const areas = source.areas ?? []

  const [phase, setPhase] = useState<Phase>({ kind: 'preparing' })
  const [boxes, setBoxes] = useState<PreparedArea[]>([])
  const [texts, setTexts] = useState<string[]>(() => areas.map(() => ''))
  const [lettered, setLettered] = useState<LetteredArea[]>([])
  // The texts the canvas shows; Download waits until they are the current ones.
  const [shown, setShown] = useState<string[] | null>(null)
  const [active, setActive] = useState<number | null>(null)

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

  // Letter on every change, after a short pause in typing.
  useEffect(() => {
    if (phase.kind !== 'ready') return
    const renderer = rendererRef.current
    const id = preparedRef.current
    if (!renderer || id === null) return
    let stale = false
    const timer = setTimeout(() => {
      renderer
        .letter(id, texts)
        .then(({ rgba, areas: result }) => {
          if (stale) return
          const canvas = canvasRef.current
          if (canvas) canvas.getContext('2d')?.putImageData(new ImageData(new Uint8ClampedArray(rgba), canvas.width, canvas.height), 0, 0)
          setLettered(result)
          setShown(texts)
        })
        .catch((err: unknown) => {
          if (!stale) setPhase({ kind: 'failed', message: err instanceof Error ? err.message : String(err) })
        })
    }, LETTER_DELAY_MS)
    return () => {
      stale = true
      clearTimeout(timer)
    }
  }, [texts, phase.kind])

  const usable = areas.map((_, i) => phase.kind === 'ready' && boxes[i] !== undefined && !boxes[i].leak)
  const hasText = texts.some((t) => t.trim() !== '')
  const current = shown === texts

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
    <div className="builder">
      <div className="builder-panel">
        <div className="builder-stage" style={{ aspectRatio: `${source.width} / ${source.height}` }}>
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
                }}
                onBlur={() => {
                  setActive((cur) => (cur === i ? null : cur))
                }}
                onChange={(e) => {
                  const v = e.target.value
                  setTexts((cur) => cur.map((t, j) => (j === i ? v : t)))
                }}
              />
              {lettered[i]?.overflow && <p className="field-note">This bubble is full.</p>}
            </li>
          ))}
        </ol>
        <div className="builder-actions">
          <button type="button" className="button button-primary" onClick={download} disabled={!hasText || !current || phase.kind !== 'ready'}>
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
