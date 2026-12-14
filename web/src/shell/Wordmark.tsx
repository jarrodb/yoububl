import { bubble, bubl, viewBox, you } from './wordmarkPaths'

// The yoububl wordmark (brand/wordmark.svg), outlined from Geist Bold. "you"
// takes the current text color; "bubl" is knocked out of the blue speech
// bubble, colored by the .wordmark-bubble and .wordmark-knock rules.
export function Wordmark({ className }: { className?: string }) {
  return (
    <svg className={className ? `wordmark ${className}` : 'wordmark'} viewBox={viewBox} role="img" aria-label="yoububl">
      <path fill="currentColor" d={you} />
      <path className="wordmark-bubble" d={bubble} />
      <path className="wordmark-knock" d={bubl} />
    </svg>
  )
}
