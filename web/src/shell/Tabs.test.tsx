import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { describe, expect, it } from 'vitest'
import { Tabs } from './Tabs'

const specs = [
  { id: 'a', label: 'Submissions', count: 3 },
  { id: 'b', label: 'Reports', count: 0 },
  { id: 'c', label: 'Log' },
] as const

function Harness() {
  const [value, setValue] = useState<'a' | 'b' | 'c'>('a')
  return (
    <Tabs tabs={specs} value={value} onChange={setValue} label="Queues">
      <p>panel {value}</p>
    </Tabs>
  )
}

describe('Tabs', () => {
  it('shows each tab with its count, the selected one marked, and its panel', () => {
    render(<Harness />)
    expect(screen.getByRole('tablist', { name: 'Queues' })).toBeInTheDocument()
    expect(screen.getByRole('tab', { name: 'Submissions 3' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tab', { name: 'Reports 0' })).toHaveAttribute('aria-selected', 'false')
    expect(screen.getByRole('tab', { name: 'Log' })).toBeInTheDocument()
    expect(screen.getByRole('tabpanel')).toHaveTextContent('panel a')
    expect(screen.getByRole('tabpanel')).toHaveAccessibleName('Submissions 3')
  })

  it('selects on click', async () => {
    render(<Harness />)
    await userEvent.click(screen.getByRole('tab', { name: 'Log' }))
    expect(screen.getByRole('tab', { name: 'Log' })).toHaveAttribute('aria-selected', 'true')
    expect(screen.getByRole('tabpanel')).toHaveTextContent('panel c')
  })

  it('moves with the arrow keys, wraps, and jumps with Home and End, focus following', async () => {
    render(<Harness />)
    screen.getByRole('tab', { name: 'Submissions 3' }).focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(screen.getByRole('tab', { name: 'Reports 0' })).toHaveFocus()
    expect(screen.getByRole('tabpanel')).toHaveTextContent('panel b')
    await userEvent.keyboard('{End}')
    expect(screen.getByRole('tab', { name: 'Log' })).toHaveFocus()
    await userEvent.keyboard('{ArrowRight}')
    expect(screen.getByRole('tab', { name: 'Submissions 3' })).toHaveFocus()
    await userEvent.keyboard('{ArrowLeft}')
    expect(screen.getByRole('tab', { name: 'Log' })).toHaveFocus()
    await userEvent.keyboard('{Home}')
    expect(screen.getByRole('tab', { name: 'Submissions 3' })).toHaveFocus()
  })

  it('keeps only the selected tab in the tab order', () => {
    render(<Harness />)
    expect(screen.getByRole('tab', { name: 'Submissions 3' })).toHaveAttribute('tabindex', '0')
    expect(screen.getByRole('tab', { name: 'Reports 0' })).toHaveAttribute('tabindex', '-1')
  })
})
