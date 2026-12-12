import { useEffect, useRef, useState } from 'react'
import { submissionLine, submitToFunnies } from '../../api/funnies'
import type { MemeSubmission } from '../../api/funnies'
import { Confirm } from '../board/Confirm'
import { STALE_CODES, submitRefusal } from './submitWords'

interface SubmitToFunniesProps {
  id: string
  /** The meme is in Funnies already. */
  featured: boolean
  submission: MemeSubmission | null
  /** The meme's own state changed on the server: fetch it again. */
  onStale: () => void
}

/**
 * The author's way into Funnies for a published Link meme: an inline question,
 * then the state of the submission in words. Parents key it on the state they
 * hold, so a fetch of the meme starts it afresh.
 */
export function SubmitToFunnies({ id, featured, submission, onStale }: SubmitToFunniesProps) {
  const [sent, setSent] = useState<MemeSubmission | null>(null)
  const line = useRef<HTMLParagraphElement>(null)
  const state = sent ?? submission

  // Focus follows the question that just went away.
  useEffect(() => {
    if (sent) line.current?.focus()
  }, [sent])

  if (featured || state) {
    return (
      <p ref={line} className="submission-state" role="status" tabIndex={-1}>
        {featured ? 'In Funnies' : state ? submissionLine(state) : null}
      </p>
    )
  }

  return (
    <Confirm
      label="Submit to Funnies"
      tone="primary"
      question="A moderator reviews every submission and may decline it. You can submit 3 memes a day, and each meme once."
      confirmLabel="Submit meme"
      busyLabel="Submitting"
      doneOn={[]}
      run={async () => {
        const out = await submitToFunnies(id)
        if (out.ok) setSent(out.data)
        else if (out.problem.code && STALE_CODES.includes(out.problem.code)) onStale()
        return out
      }}
      onDone={() => undefined}
      failure={submitRefusal}
    />
  )
}
