import type { AddedBubble, LetteredArea, PreparedArea, RenderSpec, WorkerRequest, WorkerResponse } from './protocol'
import RenderWorker from './render.worker?worker'

// Omit distributed over the union, so each request keeps its own fields.
type Outgoing = WorkerRequest extends infer R ? (R extends WorkerRequest ? Omit<R, 'seq' | 'version'> : never) : never

interface Pending {
  resolve: (r: WorkerResponse) => void
  reject: (e: Error) => void
}

/** One renderer worker for the page. Requests resolve in the order sent. */
export class Renderer {
  private worker = new RenderWorker()
  private seq = 0
  private pending = new Map<number, Pending>()

  constructor(private version: string) {
    this.worker.onmessage = (e: MessageEvent<WorkerResponse>) => {
      const p = this.pending.get(e.data.seq)
      if (!p) return
      this.pending.delete(e.data.seq)
      if (e.data.kind === 'error') p.reject(new Error(e.data.message))
      else p.resolve(e.data)
    }
    this.worker.onerror = (e) => {
      for (const p of this.pending.values()) p.reject(new Error(e.message || 'The renderer stopped.'))
      this.pending.clear()
    }
  }

  private send(req: Outgoing, transfer: Transferable[] = []): Promise<WorkerResponse> {
    const seq = ++this.seq
    return new Promise((resolve, reject) => {
      this.pending.set(seq, { resolve, reject })
      const msg: WorkerRequest = { ...req, seq, version: this.version }
      this.worker.postMessage(msg, transfer)
    })
  }

  /** Clears the panel's balloons once. */
  async prepare(image: ImageData, spec: RenderSpec): Promise<{ id: number; areas: PreparedArea[] }> {
    const rgba = new Uint8ClampedArray(image.data)
    const r = await this.send({ kind: 'prepare', rgba, width: image.width, height: image.height, spec }, [rgba.buffer])
    if (r.kind !== 'prepared') throw new Error('unexpected renderer reply')
    return { id: r.id, areas: r.areas }
  }

  /**
   * Letters texts into a prepared panel and paints the added bubbles over it.
   * areas lists the panel's areas, then the added bubbles.
   */
  async letter(id: number, texts: string[], added: AddedBubble[] = []): Promise<{ rgba: Uint8ClampedArray; areas: LetteredArea[] }> {
    const r = await this.send({ kind: 'letter', id, texts, added })
    if (r.kind !== 'lettered') throw new Error('unexpected renderer reply')
    return { rgba: r.rgba, areas: r.areas }
  }

  release(id: number): void {
    void this.send({ kind: 'release', id }).catch(() => undefined)
  }

  terminate(): void {
    this.worker.terminate()
  }
}
