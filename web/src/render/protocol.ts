// Messages between the page and render.worker.ts.

export interface RenderArea {
  seed: [number, number]
  tolerance: number
}

export interface RenderSpec {
  source_id: string
  areas: RenderArea[]
}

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
}

export type WorkerRequest =
  | { kind: 'prepare'; seq: number; version: string; rgba: Uint8ClampedArray; width: number; height: number; spec: RenderSpec }
  | { kind: 'letter'; seq: number; version: string; id: number; texts: string[] }
  | { kind: 'release'; seq: number; version: string; id: number }

export type WorkerResponse =
  | { kind: 'prepared'; seq: number; id: number; areas: PreparedArea[]; ms: number }
  | { kind: 'lettered'; seq: number; rgba: Uint8ClampedArray; areas: LetteredArea[]; ms: number }
  | { kind: 'error'; seq: number; message: string }
