// Runtime config, served at /config.json. The image entrypoint writes it from
// env, so one image runs in every environment.
export interface AppConfig {
  authDomain: string
  authClientId: string
  authAudience: string
}

const keys = ['authDomain', 'authClientId', 'authAudience'] as const

export function parseConfig(value: unknown): AppConfig {
  if (typeof value !== 'object' || value === null) {
    throw new Error('config.json is not an object')
  }
  const record = value as Record<string, unknown>
  const missing = keys.filter((k) => {
    const v = record[k]
    return typeof v !== 'string' || v === ''
  })
  if (missing.length > 0) {
    throw new Error(`config.json is missing ${missing.join(', ')}`)
  }
  return {
    authDomain: String(record.authDomain),
    authClientId: String(record.authClientId),
    authAudience: String(record.authAudience),
  }
}

export async function loadConfig(): Promise<AppConfig> {
  const res = await fetch('/config.json', { cache: 'no-store' })
  if (!res.ok) throw new Error(`config.json answered ${res.status}`)
  return parseConfig(await res.json())
}
