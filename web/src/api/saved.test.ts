import { describe, expect, it } from 'vitest'
import { imageFallback, imageSrcSet } from './saved'

const img = '/api/v1/memes/m1/image?v=abc'

describe('imageSrcSet', () => {
  it.each([
    [1500, [[480, 480], [960, 960], [1200, 1200]]],
    [1000, [[480, 480], [960, 960], [1200, 1000]]],
    [700, [[480, 480], [960, 700]]],
    [348, [[480, 348]]],
  ])('for a %ipx panel lists each JPEG once at the width the API returns', (width, expected) => {
    const entries = expected.map(([w, actual]) => `${img}&w=${String(w)} ${String(actual)}w`)
    expect(imageSrcSet(img, width)).toBe(entries.join(', '))
  })

  it('never names the PNG', () => {
    expect(imageSrcSet(img, 2000)).not.toMatch(/image\?v=abc \d+w/)
  })

  it('adds the width with ? when the path has no query', () => {
    expect(imageSrcSet('/i', 300)).toBe('/i?w=480 300w')
  })

  it('falls back to the 960 JPEG', () => {
    expect(imageFallback(img)).toBe(`${img}&w=960`)
  })
})
