/// <reference lib="webworker" />
// Runs the Go renderer (api/cmd/wasm) off the main thread. The API serves the
// module and Go's loader for its own render version, so the preview matches
// the server pixel for pixel.

import type { WorkerRequest, WorkerResponse } from './protocol'

declare const self: DedicatedWorkerGlobalScope

interface GoRuntime {
  importObject: WebAssembly.Imports
  run(instance: WebAssembly.Instance): Promise<void>
}

interface YoubublGlobals {
  Go: new () => GoRuntime
  youbublPrepare(rgba: Uint8ClampedArray, w: number, h: number, spec: string): { id: number; areas: string; ms: number } | { error: string }
  youbublLetter(id: number, texts: string, added: string): { rgba: Uint8ClampedArray; areas: string; ms: number } | { error: string }
  youbublRelease(id: number): void
}

const g = self as unknown as YoubublGlobals
let ready: Promise<void> | undefined

function load(version: string): Promise<void> {
  ready ??= (async () => {
    const base = `/api/v1/render/${encodeURIComponent(version)}`
    // wasm_exec.js is a plain script that sets globalThis.Go. Imported, it
    // runs the same way in the dev server's module workers and in the build.
    await import(/* @vite-ignore */ `${base}/wasm_exec.js`)
    const go = new g.Go()
    const { instance } = await WebAssembly.instantiateStreaming(fetch(`${base}/render.wasm`), go.importObject)
    void go.run(instance)
  })()
  return ready
}

function reply(msg: WorkerResponse, transfer: Transferable[] = []) {
  self.postMessage(msg, transfer)
}

self.onmessage = async (e: MessageEvent<WorkerRequest>) => {
  const req = e.data
  try {
    await load(req.version)
    switch (req.kind) {
      case 'prepare': {
        const out = g.youbublPrepare(req.rgba, req.width, req.height, JSON.stringify(req.spec))
        if ('error' in out) throw new Error(out.error)
        reply({ kind: 'prepared', seq: req.seq, id: out.id, areas: JSON.parse(out.areas) as never, ms: out.ms })
        break
      }
      case 'letter': {
        const out = g.youbublLetter(req.id, JSON.stringify(req.texts), JSON.stringify(req.added))
        if ('error' in out) throw new Error(out.error)
        reply({ kind: 'lettered', seq: req.seq, rgba: out.rgba, areas: JSON.parse(out.areas) as never, ms: out.ms }, [out.rgba.buffer])
        break
      }
      case 'release':
        g.youbublRelease(req.id)
        break
    }
  } catch (err) {
    reply({ kind: 'error', seq: req.seq, message: err instanceof Error ? err.message : String(err) })
  }
}
