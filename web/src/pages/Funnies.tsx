import { useState } from 'react'
import { Link } from 'react-router'
import { EmptyState } from '../shell/EmptyState'
import { usePageTitle } from '../shell/usePageTitle'

const orders = ['New', 'Top'] as const
type Order = (typeof orders)[number]

export function Funnies() {
  usePageTitle('Funnies')
  const [order, setOrder] = useState<Order>('New')
  return (
    <div className="column">
      <div className="page-head">
        <h1>Funnies</h1>
        <div className="segmented" role="radiogroup" aria-label="Order">
          {orders.map((o) => (
            <label key={o}>
              <input
                type="radio"
                name="order"
                value={o}
                checked={order === o}
                onChange={() => {
                  setOrder(o)
                }}
              />
              <span>{o}</span>
            </label>
          ))}
        </div>
      </div>
      <EmptyState
        title="No funnies yet"
        action={
          <Link to="/make" className="button button-primary">
            Make one
          </Link>
        }
      >
        Posted memes appear here.
      </EmptyState>
    </div>
  )
}
