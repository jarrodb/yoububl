/**
 * Runs at most one render at a time. Requests that arrive meanwhile replace
 * each other, so only the newest waits; the final request always runs.
 */
export class LetterQueue<T> {
  private next: { value: T } | null = null
  private running = false
  private disposed = false

  constructor(
    private run: (value: T) => Promise<void>,
    private fail: (err: unknown) => void,
  ) {}

  request(value: T): void {
    if (this.disposed) return
    this.next = { value }
    if (!this.running) void this.drain()
  }

  dispose(): void {
    this.disposed = true
    this.next = null
  }

  private async drain(): Promise<void> {
    this.running = true
    try {
      while (this.next && !this.disposed) {
        const { value } = this.next
        this.next = null
        await this.run(value)
      }
    } catch (err) {
      if (!this.disposed) this.fail(err)
    } finally {
      this.running = false
    }
  }
}
