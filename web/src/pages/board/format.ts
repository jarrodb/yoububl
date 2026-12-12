export function formatDate(iso: string): string {
  return new Date(iso).toLocaleDateString(undefined, { dateStyle: 'medium' })
}

export function memberCount(n: number): string {
  return n === 1 ? '1 member' : `${String(n)} members`
}
