import { describe, expect, it } from 'vitest'
import { LetterQueue } from './letterQueue'

function deferred() {
  let done: () => void = () => undefined
  const promise = new Promise<void>((resolve) => {
    done = resolve
  })
  return { promise, done }
}

describe('LetterQueue', () => {
  it('runs one at a time, drops the ones between, and always runs the last', async () => {
    const gates = [deferred(), deferred(), deferred()]
    const started: number[] = []
    let finished = 0
    const queue = new LetterQueue<number>(
      async (v) => {
        started.push(v)
        await gates[started.length - 1]?.promise
        finished++
      },
      () => undefined,
    )
    queue.request(1)
    queue.request(2)
    queue.request(3)
    queue.request(4)
    expect(started).toEqual([1])
    gates[0]?.done()
    await expect.poll(() => started).toEqual([1, 4])
    expect(finished).toBe(1)
    gates[1]?.done()
    await expect.poll(() => finished).toBe(2)
    expect(started).toEqual([1, 4])
  })

  it('reports a failure and stops', async () => {
    const errors: unknown[] = []
    const queue = new LetterQueue<number>(
      () => Promise.reject(new Error('boom')),
      (e) => errors.push(e),
    )
    queue.request(1)
    await expect.poll(() => errors).toHaveLength(1)
  })

  it('runs nothing after dispose', async () => {
    const ran: number[] = []
    const gate = deferred()
    const queue = new LetterQueue<number>(
      async (v) => {
        ran.push(v)
        await gate.promise
      },
      () => undefined,
    )
    queue.request(1)
    queue.request(2)
    queue.dispose()
    gate.done()
    queue.request(3)
    await Promise.resolve()
    expect(ran).toEqual([1])
  })
})
