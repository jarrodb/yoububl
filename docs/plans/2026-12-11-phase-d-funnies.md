# Phase D: Funnies lane

Spec: `docs/specs/2026-12-08-yoububl-rebuild-design.md`, sections Sharing and Phases (3.D). Builds on `docs/plans/2026-12-10-phase-b-save-share.md` and `docs/plans/2026-12-11-phase-c-boards.md`. The moderator queue that approves or rejects submissions is Phase E; in this phase a submission stays `pending` unless a test or a seed sets it.

## Data (`api/internal/migrations/sql/00007_funnies.sql`)

- `submissions`: `id uuid`, `meme_id uuid REFERENCES memes ON DELETE SET NULL`, `submitter_id` (users, cascade), `status` in (`pending`, `approved`, `rejected`), `reason text` (set on reject), `reviewer_id` (users, set null), `reviewed_at`, `created_at`. Unique `(meme_id)`: one submission per meme, ever. Index `(submitter_id, created_at)` for the quota. Index `(created_at) WHERE status = 'pending'` for the Phase E queue. `meme_id` is set null on meme deletion so deleting a meme frees no quota (as `meme_saves`).
- `likes`: `user_id` (users, cascade), `meme_id` (memes, cascade), `created_at`. Primary key `(user_id, meme_id)`. Index `(meme_id, created_at)` for counts and Top. Index `(user_id, created_at)` for the quota.
- Down drops both tables.

## Rules

- Submit: `POST /api/v1/memes/{id}/submission`, no body. Checks in order: signed in (401); suspended (`403 suspended`); account under `MinSubmitterAge` = 24 h (`403 account_too_new`); meme not visible to the caller (`404`); caller is not the author (`403 not_author`); board meme (`422 board_meme`); not `published` (`422 not_published`); already featured (`409 already_featured`); a submission exists (`409 already_submitted` when pending or approved, `409 rejected` when rejected); word filter hit (`422 filtered`, detail "Funnies does not take that wording. Change it and save a new meme."); quota of 3 per 24 h counted in the insert transaction under a per-user advisory lock (`429 submit_limit`). Success is `201` with the submission.
- Approval and rejection are Phase E. Approval sets `featured_at`; a rejected meme stays a Link meme and cannot be resubmitted.
- `MemeDetail.submission`: `{status, reason, created_at}` or null. Present only when the viewer is the author; null for everyone else.
- Likes: `PUT /api/v1/memes/{id}/like` and `DELETE /api/v1/memes/{id}/like`, both idempotent, both `200 {likes, liked}`. Only Funnies memes (featured, published, Link lane, approved source, has image); anything else is `404`. Suspended `403 suspended`. Own meme `403 own_meme` (seed memes belong to the system user, so anyone can like them). Like quota 1000 per 24 h counted from `likes.created_at` under the per-user advisory lock (`429 like_limit`). Unlike has no quota and works while suspended (it only reduces).
- `MemeDetail.likes` (integer, all time) and `MemeDetail.liked` (bool, false when signed out) on every meme read, list items included. Computed per row; no counter column.
- Top: `GET /api/v1/memes?order=top`. Ranks Funnies memes by likes created in `(anchor - 7 days, anchor]`, then `featured_at DESC`, then `id DESC`. Every Funnies meme is listed; memes with no likes in the window follow in time order. The first page fixes `anchor` to now; the cursor carries `anchor`, the last score, `featured_at` and `id`, so scores do not shift while scrolling. A like or unlike after `anchor` does not move anything on later pages.
- Word filter (`api/internal/wordfilter`): embedded `words.txt`, one term per line, `#` comments, a `Version` constant bumped on every list change. Folding: NFKC, lowercase, strip combining marks, map `0→o 1→i 3→e 4→a 5→s 7→t @→a $→s !→i`, collapse runs of the same letter to at most two. Match whole words and multi-word phrases on word boundaries after folding; also match each term against the text with separators removed between single letters (`s l u r` style). The filter runs on every area's and every added bubble's text. Unit tests use a test list, not the shipped one, so the tests carry no slurs.
- Account deletion: submissions and likes cascade with the user.
- Suspended users can unlike but not like or submit.

## Web

- Funnies tabs: Mix, New, Top. Top is always shown.
- Like: a heart button with the count on Funnies cards and on the meme page for Funnies memes. Signed out, it opens sign-in. On one's own meme the count shows without the button. Optimistic toggle, rolled back on refusal with the reason in a status line. `aria-pressed` reflects `liked`.
- Submit: on the meme page, the author of a published Link meme sees "Submit to Funnies". It opens an inline confirm (not a modal) that says a moderator reviews it, it may be declined, and 3 submissions a day. States after: "In review for Funnies", "In Funnies", "Not accepted for Funnies: {reason}". Refusals show their reason. Board memes never show it.
- My memes shows the submission state on each item that has one.

## Tests

- Go: migration up and down; repository tests for submit (every refusal, quota of 3 under concurrency, one submission per meme under concurrency, deleted meme keeps quota), likes (idempotent, own meme, non-Funnies 404, quota, unlike while suspended), Top order and cursor stability across a like after the anchor; wordfilter folding table with a test list; handler tests for every status code above.
- Web unit: like toggle and rollback, signed-out like, submit states and refusals, Top tab.
- e2e: like and unlike a seed meme and see Top order change; a new account cannot submit (`account_too_new`); an account backdated past 24 h submits, sees "In review", a second submit is refused, a filtered caption is refused; board memes and other people's memes show no Submit.

## Decisions

- Folding runs twice: look-alike symbols mapped to letters, and look-alike symbols read as separators. A term found in either fold refuses.
- A word with a run of three or more of one letter also matches a listed term when both are equal once every run is one letter, so stretched spellings match and `as` does not match `ass`.
- Top: a like after the anchor moves nothing, and a meme featured after the anchor does not appear on later pages. An unlike deletes its row, so it can lower a shown meme's score; a soft delete would fix that and is not worth it at this scale.
- An unlike frees its place in the like quota. Liking a meme already liked costs nothing.
- `likes` and `liked` are on every meme view, list items included. `GET /memes` is sent `no-store` because `liked` depends on the caller.
- e2e ages a fixed account with `just e2e-age` on the host, against the kind database only. The account `e2eaged` is created on the first run and never deleted; the first run skips the submit cases.
