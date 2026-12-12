// Messages between the page and render.worker.ts.

export interface RenderArea {
  seed: [number, number]
  tolerance: number
}

export interface RenderSpec {
  source_id: string
  areas: RenderArea[]
}

/**
 * A bubble the meme adds over the panel (render.Added). box and tail are
 * normalized to the image. "blend" paints the paper around it with no
 * outline; "balloon" paints the panel's balloon paper inside an outline in
 * the panel's ink. The tail is drawn for balloons only.
 */
export interface AddedBubble {
  kind: 'oval' | 'box'
  box: [number, number, number, number]
  tail?: [number, number]
  style: 'blend' | 'balloon'
  text: string
}

/** The renderer's limit on added bubbles per meme (render.MaxAdded). */
export const MAX_ADDED = 8

/** A balloon after clearing: its normalized box (x0, y0, x1, y1). */
export interface PreparedArea {
  box: [number, number, number, number]
  leak: boolean
}

/** Per-area lettering result from the renderer. */
export interface LetteredArea {
  size: number
  lines: string[] | null
  overflow: boolean
  leak: boolean
  /** An added blend bubble over art too varied to match; a balloon looks better. */
  busy?: boolean
}

export type WorkerRequest =
  | { kind: 'prepare'; seq: number; version: string; rgba: Uint8ClampedArray; width: number; height: number; spec: RenderSpec }
  | { kind: 'letter'; seq: number; version: string; id: number; texts: string[]; added: AddedBubble[] }
  | { kind: 'release'; seq: number; version: string; id: number }

export type WorkerResponse =
  | { kind: 'prepared'; seq: number; id: number; areas: PreparedArea[]; ms: number }
  | { kind: 'lettered'; seq: number; rgba: Uint8ClampedArray; areas: LetteredArea[]; ms: number }
  | { kind: 'error'; seq: number; message: string }
