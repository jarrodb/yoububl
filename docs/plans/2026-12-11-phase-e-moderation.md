# Phase E: moderation

Spec: `docs/specs/2026-12-08-yoububl-rebuild-design.md`, sections Sharing (Moderation) and Phases (3.E). Builds on the Phase B, C and D plans. Source takedown belongs to the uploads phase (4) and is not here.

## Data (`api/internal/migrations/sql/00008_moderation.sql`)

- `moderation_actions`: `id uuid`, `actor_id` (users, set null; null for the system), `action` in (`approve`, `reject`, `hide`, `restore`, `remove`, `unfeature`, `suspend`, `unsuspend`, `auto_hide`), `meme_id` (memes, set null), `target_user_id` (users, set null), `submission_id` (submissions, set null), `reason text`, `created_at`. Index `(created_at DESC, id DESC)` for the log. Index `(meme_id, created_at DESC)`.
- `appeals`: `id uuid`, `action_id` (moderation_actions, cascade), `author_id` (users, cascade), `note` (1 to 500 characters), `status` in (`pending`, `upheld`, `reversed`), `decision_reason`, `resolver_id` (users, set null), `resolved_at`, `created_at`. Unique `(action_id)`: one appeal per action. Index `(created_at) WHERE status = 'pending'`.
- `notifications`: `id uuid`, `user_id` (users, cascade), `kind` in (`submission_approved`, `submission_rejected`, `meme_hidden`, `meme_removed`, `meme_restored`, `meme_unfeatured`, `appeal_upheld`, `appeal_reversed`, `account_suspended`, `account_unsuspended`), `meme_id` (memes, set null), `action_id` (moderation_actions, set null), `reason text`, `read_at`, `created_at`. Index `(user_id, created_at DESC, id DESC)`. Partial index `(user_id) WHERE read_at IS NULL`.
- Down drops the three tables.

## Who

- Moderator endpoints need role `moderator` or `admin` from the token (`403 not_moderator`). A suspended moderator is refused like any suspended user (`403 suspended`).
- Moderators read every meme in the queue whatever its status or lane, board memes included; a board meme's image comes as a signed URL as for members.
- A moderator cannot suspend themselves, a moderator or an admin (`403 protected_user`).

## Queue (`/api/v1/mod/...`)

- `GET /mod/submissions?cursor=`: pending submissions, oldest first. Each item: submission id, created time, submitter handle and account age, the meme (detail as a moderator sees it).
- `GET /mod/reports?cursor=`: memes with open reports, ordered by open weight descending then oldest open report first. Each item: the meme, its status, the open reports (reason, note, reporter handle, time), the open weight.
- `GET /mod/appeals?cursor=`: pending appeals, oldest first. Each item: appeal id, note, the action appealed (action, reason, actor handle, time), the meme.
- `GET /mod/actions?cursor=`: the log, newest first. Each item: action, actor handle or null, meme short ID or null, target handle or null, reason, time.
- `GET /mod/counts`: `{submissions, reports, appeals}` pending counts, for the tab badges.

## Actions

Every action runs in one transaction, locks its target row `FOR UPDATE`, rechecks state, writes `moderation_actions`, writes the notification, and commits. A state that no longer allows the action is `409 stale` with the current state, so two moderators acting at once cannot double-apply.

- `POST /mod/submissions/{id}/approve`: the submission must be pending; the meme published, Link lane, source approved, author active (otherwise `409 stale`, and the submission stays pending). Sets `featured_at = now`, submission `approved`, reviewer and time. Notification `submission_approved`.
- `POST /mod/submissions/{id}/reject {reason}`: reason 1 to 300 characters (`422 bad_reason`). Submission `rejected` with reason. Notification `submission_rejected` with the reason.
- `POST /mod/memes/{id}/hide {reason}`: published to hidden, `hidden_reason` set, open reports closed. Keeps `featured_at`. Notification `meme_hidden`. Purge.
- `POST /mod/memes/{id}/remove {reason}`: published or hidden to removed. Open reports closed. Image objects stay (removal is reversible only by appeal). Notification `meme_removed`. Purge.
- `POST /mod/memes/{id}/restore {reason?}`: hidden or removed to published, `hidden_reason` cleared; or, on a published meme, dismisses its open reports. Either way open reports close, so new reports queue it without hiding it again until they reach the threshold anew. Notification `meme_restored` only when the status changed.
- `POST /mod/memes/{id}/unfeature {reason}`: clears `featured_at`. Notification `meme_unfeatured`. Purge.
- `POST /mod/users/{handle}/suspend {reason}` and `/unsuspend {reason?}`: sets `users.status`. Notification. Suspension does not hide the user's memes.
- Auto-hide by reports (Phase B) also writes an `auto_hide` action with a null actor and a `meme_hidden` notification with reason "Hidden after reports while a moderator looks at it."
- Reasons are trimmed, 1 to 300 characters where required, no control characters.

## Appeals

- `POST /api/v1/memes/{id}/appeal {note}`: the author, on a hidden or removed meme, against the latest `hide`, `remove` or `auto_hide` action on it. One per action (`409 already_appealed`). Note 1 to 500 characters (`422 bad_note`). A suspended author can appeal.
- `MemeDetail.moderation` for the author of a hidden or removed meme: `{action, reason, at, appeal: {status, decision_reason, created_at} | null, can_appeal}`. Null for everyone else.
- `POST /mod/appeals/{id}/decide {decision: 'uphold'|'reverse', reason}`: the appeal must be pending. Reverse restores the meme (as restore) and writes a `restore` action. Notification `appeal_upheld` or `appeal_reversed` with the reason. Final.

## Notifications

- `GET /api/v1/me/notifications?cursor=`: newest first. Each: id, kind, meme short ID or null, reason, created time, read.
- `GET /api/v1/me` gains `unread_notifications` (integer).
- `POST /api/v1/me/notifications/read {before}`: marks every notification created at or before `before` read. Idempotent.
- Account deletion: notifications, appeals cascade; actions keep their rows with the actor or target set null.

## Cache purge

- `internal/purge`: `Purger` interface with `Purge(ctx, urls []string) error`. The Cloudflare implementation posts to `zones/{zone}/purge_cache` with `files`, batched by 30, using `YOUBUBL_CLOUDFLARE_ZONE_ID` and `YOUBUBL_CLOUDFLARE_API_TOKEN` from an existing Secret (`api.cloudflare.existingSecret`). When unset, a logging no-op purger is used and `serve` logs it once at start.
- URLs for a meme: `/m/{id}`, its image URL and each width variant, and `/api/v1/memes/{id}`.
- Called after commit on hide, remove, unfeature, and account deletion of memes, with a detached context and a 10 second timeout. Failures are logged with the meme ID, not retried; images are `max-age=3600`, so a missed purge expires within the hour.

## Web

- Account menu: "Notifications" with the unread count, and "Moderation" for moderators.
- `/account/notifications`: the list, each linking to its meme where there is one; opening the page marks what it shows read.
- `/mod`: tabs Submissions, Reports, Appeals, Log, each with a count. Items show the meme image, its text, the author, and the context (reports with notes, the appealed action). Actions sit inline with a reason field where one is required. After an action the item leaves the list; a `409 stale` refreshes the item with the reason in a status line. Desktop first; usable on a phone.
- Meme page for the author of a hidden or removed meme: the reason, and Appeal with a note field (once); then the appeal state and decision.
- Non-moderators who open `/mod` see not found.

## Tests

- Go: migration up and down; each action's transitions and every refusal, including `409 stale` under two concurrent moderators; approval rechecks; reports closing on restore and re-queueing; appeal once per action, reverse restores; notifications written per action and read marking; suspend protection; purge called with the right URLs after commit and not on rollback (fake purger); Cloudflare purger request shape against `httptest`.
- Web unit: `/mod` tabs, each action with and without a reason, stale refresh; notifications list and unread badge; appeal form and states.
- e2e (moderator `moderator@yoububl.test`): submission approved appears in Funnies and the author gets a notification; rejected shows the reason in My memes and the meme page; three reports hide, moderator restores, author notified; hide, author appeals, moderator reverses, meme back; suspend blocks saving and unsuspend restores it; a plain account gets not found at `/mod`.

## Decisions

- Helm defaults `api.cloudflare.existingSecret` to `yoububl-cloudflare` with keys `zone-id` and `api-token`, both optional. Locally the Secret does not exist, so the logging purger runs.
- Purge URLs for a Link meme: `/m/{id}`, `/api/v1/memes/{id}`, the image with and without `?v=`, and each width variant with and without `v`. Board memes are never cached and never purged. A hide by reports and an author's own delete also purge.
- Restore on a published meme with no open reports is `409 stale` with state `published`.
- Appeal on a meme that is not hidden or removed is `422 not_appealable`. Reversing an appeal for a meme already restored resolves the appeal without a second restore. Reversing after the meme was deleted is `409 stale` with state `meme_gone`.
- The submission and appeal queues skip items whose meme is gone, and the counts match. Approval of a meme already featured is `409 stale`.
- A suspension notification names no meme.
- A width generated for a public image request is checked once more after it is made: if the meme lost public access meanwhile (a takedown and its purge came in between), the answer is 404 instead of a public cache lifetime. Plain public reads are not rechecked, to spare a database query on every image hit.
