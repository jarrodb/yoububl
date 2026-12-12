import { createMeme, deleteMeme, getMeme, listMyMemes, reportMeme } from '../client'
import type {
  CreateMemeRequest,
  MemeBoard,
  MemeContent,
  MemeDetail,
  MemeDetailList,
  MyMemeItem,
  MyMemeList,
  ReportRequest,
  RestrictedMeme,
} from '../client'

// Saved memes: save, view, delete, report, and the signed-in user's own list.
// The pages talk to this module only. It folds the generated client's
// data-or-error results into one Outcome, with the refusal's code, status
// and Retry-After in one place.

export type { MemeContent, MemeDetail, ReportRequest }
export type SaveRequest = CreateMemeRequest
export type MemeDetailPage = MemeDetailList
export type { MemeBoard, MyMemeItem, MyMemeList, RestrictedMeme }
/** The board a meme belongs to. */
export type BoardRef = MemeBoard
export type MyMeme = MyMemeItem
export type MyMemesPage = MyMemeList
export type MemeStatus = MemeDetail['status']
export type ReportReason = ReportRequest['reason']

export function isRestricted(m: MyMeme): m is RestrictedMeme {
  return 'restricted' in m && m.restricted
}

/** The board a meme was saved to, or null for a link meme. */
export function memeBoard(m: MyMeme): BoardRef | null {
  return m.board
}

export const REPORT_REASONS: readonly ReportReason[] = ['hateful', 'sexual', 'harassment', 'spam', 'other']

/** A refusal. status is 0 when the request never reached the server. */
export interface ApiProblem {
  status: number
  code: string | null
  detail: string | null
  /** The 0-based index of the area or added bubble a text_overflow names. */
  area: number | null
  /** Seconds from the Retry-After header. */
  retryAfter: number | null
  /** With a 409 stale: what the target is now, such as hidden or pending. */
  state: string | null
}

export type Outcome<T> = { ok: true; data: T; created: boolean } | { ok: false; problem: ApiProblem }

function readProblem(error: unknown, response: Response | undefined): ApiProblem {
  const record = typeof error === 'object' && error !== null ? (error as Record<string, unknown>) : {}
  const retry = Number(response?.headers.get('Retry-After'))
  return {
    status: response?.status ?? 0,
    code: typeof record.code === 'string' ? record.code : null,
    detail: typeof record.detail === 'string' ? record.detail : null,
    area: typeof record.area === 'number' ? record.area : null,
    retryAfter: Number.isFinite(retry) && retry > 0 ? retry : null,
    state: typeof record.state === 'string' ? record.state : null,
  }
}

interface Raw<T> {
  data?: T
  error?: unknown
  response?: Response
}

export async function call<T>(run: () => Promise<Raw<T>>): Promise<Outcome<T>> {
  try {
    const res = await run()
    if (res.response?.ok && res.error === undefined) {
      return { ok: true, data: res.data as T, created: res.response.status === 201 }
    }
    return { ok: false, problem: readProblem(res.error, res.response) }
  } catch {
    return { ok: false, problem: { status: 0, code: null, detail: null, area: null, retryAfter: null, state: null } }
  }
}

/** Renders and stores a meme. A repeated idempotency key returns the first save. */
export function saveMeme(body: SaveRequest, signal?: AbortSignal): Promise<Outcome<MemeDetail>> {
  return call(() => createMeme({ body, signal }))
}

/** One meme. A signed-in author also sees their own hidden or removed ones. */
export function fetchMeme(id: string, signal?: AbortSignal): Promise<Outcome<MemeDetail>> {
  return call(() => getMeme({ path: { id }, signal }))
}

export function removeMeme(id: string): Promise<Outcome<void>> {
  return call(() => deleteMeme({ path: { id } }))
}

export function reportOne(id: string, body: ReportRequest): Promise<Outcome<void>> {
  return call(() => reportMeme({ path: { id }, body }))
}

export function fetchMyMemes(cursor: string | null, limit: number, signal?: AbortSignal): Promise<Outcome<MyMemesPage>> {
  return call(() => listMyMemes({ query: { cursor: cursor ?? undefined, limit }, signal }))
}

/** An image path at a width, for srcset. */
export function imageAt(image: string, width: 480 | 960 | 1200): string {
  const join = image.includes('?') ? '&' : '?'
  return `${image}${join}w=${String(width)}`
}

const WIDTHS = [480, 960, 1200] as const

/**
 * The srcset for a meme image: JPEGs only. The API never upscales, so w=480 on
 * a 348px panel is a JPEG 348 pixels wide; each descriptor is the width that
 * request returns, and requests that return the same width are listed once.
 * The PNG is for Download.
 */
export function imageSrcSet(image: string, width: number): string {
  const seen = new Set<number>()
  const entries: string[] = []
  for (const w of WIDTHS) {
    const actual = Math.min(w, width)
    if (seen.has(actual)) continue
    seen.add(actual)
    entries.push(`${imageAt(image, w)} ${String(actual)}w`)
  }
  return entries.join(', ')
}

/** The JPEG a browser without srcset support loads. */
export function imageFallback(image: string): string {
  return imageAt(image, 960)
}

const GUTTER = 32

/** The page column: the viewport less the gutters, at most 720px (Funnies and the meme page). */
export const COLUMN_SIZES = `(min-width: ${String(720 + GUTTER)}px) 720px, calc(100vw - ${String(GUTTER)}px)`

/** My memes: columns of at least 16rem with 1.5rem gaps in a page at most 72rem wide. */
export const GRID_SIZES = [
  '(min-width: 1184px) 270px',
  `(min-width: 1128px) calc((100vw - ${String(GUTTER + 72)}px) / 4)`,
  `(min-width: 848px) calc((100vw - ${String(GUTTER + 48)}px) / 3)`,
  `(min-width: 568px) calc((100vw - ${String(GUTTER + 24)}px) / 2)`,
  `calc(100vw - ${String(GUTTER)}px)`,
].join(', ')

/** Whether an image path is a signed one: a board meme's, or a hidden or removed one the caller may still read. */
export function isSignedImage(image: string): boolean {
  return new URL(image, 'https://placeholder.invalid').searchParams.has('sig')
}

/**
 * Whether the `image` URL in a response can be fetched by the reader who got
 * it: true for a public meme, and for a hidden or removed one the reader may
 * still read (the URL is signed then); false for a meme whose panel was
 * withdrawn, or one with no image. The server says so; the web does not guess
 * from the URL or from `available`.
 */
export function canShowImage(m: Pick<MemeDetail, 'image_available'>): boolean {
  return m.image_available
}

/** The path of a meme's page. */
export function memePath(id: string): string {
  return `/m/${id}`
}
