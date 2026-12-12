package memes

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// modDetails reads memes by ID as a moderator sees them: every status, every
// lane, nothing restricted.
func modDetails(ctx context.Context, q querier, mod uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]Detail, error) {
	rows, err := q.Query(ctx, detailSelectAs("$1", true)+` WHERE m.id = ANY($2)`, mod, ids)
	if err != nil {
		return nil, err
	}
	items, err := pgx.CollectRows(rows, scanDetail)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Detail, len(items))
	for _, d := range items {
		out[d.ID] = d
	}
	return out, nil
}

// withMemes turns queue rows into items, each with its meme from details. A row
// whose meme is not there was deleted between the queue's query and the read
// of the memes: it is left out, not shown with an empty meme.
func withMemes[R, T any](rows []R, memeID func(R) uuid.UUID, details map[uuid.UUID]Detail, attach func(*R, Detail), item func(R) T) []T {
	var out []T
	for _, x := range rows {
		d, ok := details[memeID(x)]
		if !ok {
			continue
		}
		attach(&x, d)
		out = append(out, item(x))
	}
	return out
}

// ModSubmission is a pending submission in the queue.
type ModSubmission struct {
	ID        uuid.UUID
	CreatedAt time.Time
	// SubmitterHandle is nil while the submitter has none.
	SubmitterHandle *string
	// SubmitterJoined is when the submitter's account was made.
	SubmitterJoined time.Time
	Meme            Detail
}

// ModSubmissionPage is one page of ListModSubmissions.
type ModSubmissionPage struct {
	Items []ModSubmission
	Next  string
}

// ListModSubmissions returns the pending submissions of memes that still exist,
// oldest first.
func (r *Repo) ListModSubmissions(ctx context.Context, mod uuid.UUID, cursor string, limit int) (ModSubmissionPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return ModSubmissionPage{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT s.id, s.created_at, s.meme_id, u.handle, u.created_at
		FROM submissions s JOIN users u ON u.id = s.submitter_id
		WHERE s.status = 'pending' AND s.meme_id IS NOT NULL
		  AND ($1::timestamptz IS NULL OR (s.created_at, s.id) > ($1, $2))
		ORDER BY s.created_at, s.id LIMIT $3`, after, id, limit+1)
	if err != nil {
		return ModSubmissionPage{}, fmt.Errorf("list submissions: %w", err)
	}
	type row struct {
		sub  ModSubmission
		meme uuid.UUID
	}
	list, err := pgx.CollectRows(rows, func(rw pgx.CollectableRow) (row, error) {
		var x row
		err := rw.Scan(&x.sub.ID, &x.sub.CreatedAt, &x.meme, &x.sub.SubmitterHandle, &x.sub.SubmitterJoined)
		return x, err
	})
	if err != nil {
		return ModSubmissionPage{}, fmt.Errorf("list submissions: %w", err)
	}
	var page ModSubmissionPage
	if len(list) > limit {
		list = list[:limit]
		page.Next = encodeCursor(list[limit-1].sub.CreatedAt, list[limit-1].sub.ID)
	}
	ids := make([]uuid.UUID, len(list))
	for i, x := range list {
		ids[i] = x.meme
	}
	memes, err := modDetails(ctx, r.pool, mod, ids)
	if err != nil {
		return ModSubmissionPage{}, fmt.Errorf("list submissions: %w", err)
	}
	page.Items = withMemes(list, func(x row) uuid.UUID { return x.meme }, memes, func(x *row, d Detail) { x.sub.Meme = d },
		func(x row) ModSubmission { return x.sub })
	return page, nil
}

// OpenReport is a report not yet closed.
type OpenReport struct {
	Reason string
	Note   *string
	// ReporterHandle is nil while the reporter has none.
	ReporterHandle *string
	CreatedAt      time.Time
}

// ModReport is a meme with open reports in the queue.
type ModReport struct {
	Meme Detail
	// Weight is the sum of the open reports' weights.
	Weight  int
	Reports []OpenReport
}

// ModReportPage is one page of ListModReports.
type ModReportPage struct {
	Items []ModReport
	Next  string
}

type reportCursor struct {
	Weight int       `json:"w"`
	Oldest time.Time `json:"o"`
	ID     uuid.UUID `json:"i"`
}

// ListModReports returns the memes with open reports: the heaviest first, then
// the one whose oldest open report is oldest.
func (r *Repo) ListModReports(ctx context.Context, mod uuid.UUID, cursor string, limit int) (ModReportPage, error) {
	var weight *int
	var oldest *time.Time
	var after uuid.UUID
	if strings.TrimSpace(cursor) != "" {
		b, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil {
			return ModReportPage{}, ErrBadCursor
		}
		var c reportCursor
		if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
			return ModReportPage{}, ErrBadCursor
		}
		weight, oldest, after = &c.Weight, &c.Oldest, c.ID
	}
	rows, err := r.pool.Query(ctx, `
		WITH open AS (
		    SELECT meme_id, sum(weight)::int AS w, min(created_at) AS oldest FROM reports WHERE status = 'open' GROUP BY meme_id
		)
		SELECT meme_id, w, oldest FROM open
		WHERE $1::int IS NULL OR w < $1 OR (w = $1 AND (oldest > $2 OR (oldest = $2 AND meme_id > $3)))
		ORDER BY w DESC, oldest, meme_id LIMIT $4`, weight, oldest, after, limit+1)
	if err != nil {
		return ModReportPage{}, fmt.Errorf("list reports: %w", err)
	}
	type row struct {
		meme   uuid.UUID
		weight int
		oldest time.Time
	}
	list, err := pgx.CollectRows(rows, func(rw pgx.CollectableRow) (row, error) {
		var x row
		err := rw.Scan(&x.meme, &x.weight, &x.oldest)
		return x, err
	})
	if err != nil {
		return ModReportPage{}, fmt.Errorf("list reports: %w", err)
	}
	var page ModReportPage
	if len(list) > limit {
		list = list[:limit]
		last := list[limit-1]
		b, _ := json.Marshal(reportCursor{Weight: last.weight, Oldest: last.oldest, ID: last.meme}) //nolint:errchkjson // fixed struct
		page.Next = base64.RawURLEncoding.EncodeToString(b)
	}
	ids := make([]uuid.UUID, len(list))
	for i, x := range list {
		ids[i] = x.meme
	}
	memes, err := modDetails(ctx, r.pool, mod, ids)
	if err != nil {
		return ModReportPage{}, fmt.Errorf("list reports: %w", err)
	}
	reports := map[uuid.UUID][]OpenReport{}
	rrows, err := r.pool.Query(ctx, `
		SELECT r.meme_id, r.reason, r.note, u.handle, r.created_at
		FROM reports r LEFT JOIN users u ON u.id = r.reporter_id
		WHERE r.meme_id = ANY($1) AND r.status = 'open' ORDER BY r.created_at, r.id`, ids)
	if err != nil {
		return ModReportPage{}, fmt.Errorf("list reports: %w", err)
	}
	defer rrows.Close()
	for rrows.Next() {
		var meme uuid.UUID
		var o OpenReport
		if err := rrows.Scan(&meme, &o.Reason, &o.Note, &o.ReporterHandle, &o.CreatedAt); err != nil {
			return ModReportPage{}, fmt.Errorf("list reports: %w", err)
		}
		reports[meme] = append(reports[meme], o)
	}
	if err := rrows.Err(); err != nil {
		return ModReportPage{}, fmt.Errorf("list reports: %w", err)
	}
	page.Items = withMemes(list, func(x row) uuid.UUID { return x.meme }, memes, func(*row, Detail) {},
		func(x row) ModReport {
			return ModReport{Meme: memes[x.meme], Weight: x.weight, Reports: reports[x.meme]}
		})
	return page, nil
}

// ActionRef is a logged action, as an appeal shows the one it appeals.
type ActionRef struct {
	ID          uuid.UUID
	Action      string
	Reason      *string
	ActorHandle *string
	CreatedAt   time.Time
}

// ModAppeal is a pending appeal in the queue.
type ModAppeal struct {
	ID        uuid.UUID
	Note      string
	CreatedAt time.Time
	Action    ActionRef
	Meme      Detail
}

// ModAppealPage is one page of ListModAppeals.
type ModAppealPage struct {
	Items []ModAppeal
	Next  string
}

// ListModAppeals returns the pending appeals of memes that still exist, oldest
// first.
func (r *Repo) ListModAppeals(ctx context.Context, mod uuid.UUID, cursor string, limit int) (ModAppealPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return ModAppealPage{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT a.id, a.note, a.created_at, ma.id, ma.action, ma.reason, au.handle, ma.created_at, ma.meme_id
		FROM appeals a
		JOIN moderation_actions ma ON ma.id = a.action_id
		LEFT JOIN users au ON au.id = ma.actor_id
		WHERE a.status = 'pending' AND ma.meme_id IS NOT NULL
		  AND ($1::timestamptz IS NULL OR (a.created_at, a.id) > ($1, $2))
		ORDER BY a.created_at, a.id LIMIT $3`, after, id, limit+1)
	if err != nil {
		return ModAppealPage{}, fmt.Errorf("list appeals: %w", err)
	}
	type row struct {
		appeal ModAppeal
		meme   uuid.UUID
	}
	list, err := pgx.CollectRows(rows, func(rw pgx.CollectableRow) (row, error) {
		var x row
		err := rw.Scan(&x.appeal.ID, &x.appeal.Note, &x.appeal.CreatedAt, &x.appeal.Action.ID, &x.appeal.Action.Action,
			&x.appeal.Action.Reason, &x.appeal.Action.ActorHandle, &x.appeal.Action.CreatedAt, &x.meme)
		return x, err
	})
	if err != nil {
		return ModAppealPage{}, fmt.Errorf("list appeals: %w", err)
	}
	var page ModAppealPage
	if len(list) > limit {
		list = list[:limit]
		page.Next = encodeCursor(list[limit-1].appeal.CreatedAt, list[limit-1].appeal.ID)
	}
	ids := make([]uuid.UUID, len(list))
	for i, x := range list {
		ids[i] = x.meme
	}
	memes, err := modDetails(ctx, r.pool, mod, ids)
	if err != nil {
		return ModAppealPage{}, fmt.Errorf("list appeals: %w", err)
	}
	page.Items = withMemes(list, func(x row) uuid.UUID { return x.meme }, memes, func(x *row, d Detail) { x.appeal.Meme = d },
		func(x row) ModAppeal { return x.appeal })
	return page, nil
}

// ModAction is one entry of the log.
type ModAction struct {
	ID          uuid.UUID
	Action      string
	ActorHandle *string
	// MemeShortID and TargetHandle are nil when the action names none, or
	// what it named is gone.
	MemeShortID  *string
	TargetHandle *string
	// MemeStatus is the meme's status now, nil when there is no meme: the log
	// row can offer to restore a hidden one.
	MemeStatus *string
	Reason     *string
	CreatedAt  time.Time
}

// ModActionPage is one page of ListModActions.
type ModActionPage struct {
	Items []ModAction
	Next  string
}

// ListModActions returns the log, newest first.
func (r *Repo) ListModActions(ctx context.Context, cursor string, limit int) (ModActionPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return ModActionPage{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT ma.id, ma.action, au.handle, m.short_id, tu.handle, m.status, ma.reason, ma.created_at
		FROM moderation_actions ma
		LEFT JOIN users au ON au.id = ma.actor_id
		LEFT JOIN memes m ON m.id = ma.meme_id
		LEFT JOIN users tu ON tu.id = ma.target_user_id
		WHERE $1::timestamptz IS NULL OR (ma.created_at, ma.id) < ($1, $2)
		ORDER BY ma.created_at DESC, ma.id DESC LIMIT $3`, after, id, limit+1)
	if err != nil {
		return ModActionPage{}, fmt.Errorf("list actions: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(rw pgx.CollectableRow) (ModAction, error) {
		var a ModAction
		err := rw.Scan(&a.ID, &a.Action, &a.ActorHandle, &a.MemeShortID, &a.TargetHandle, &a.MemeStatus, &a.Reason, &a.CreatedAt)
		return a, err
	})
	if err != nil {
		return ModActionPage{}, fmt.Errorf("list actions: %w", err)
	}
	var page ModActionPage
	if len(items) > limit {
		items = items[:limit]
		page.Next = encodeCursor(items[limit-1].CreatedAt, items[limit-1].ID)
	}
	page.Items = items
	return page, nil
}

// ModCounts are the sizes of the queues, for the tab badges.
type ModCounts struct {
	Submissions int
	Reports     int
	Appeals     int
}

// ModCounts counts what waits for a moderator.
func (r *Repo) ModCounts(ctx context.Context) (ModCounts, error) {
	var c ModCounts
	err := r.pool.QueryRow(ctx, `
		SELECT
		  (SELECT count(*) FROM submissions WHERE status = 'pending' AND meme_id IS NOT NULL),
		  (SELECT count(DISTINCT meme_id) FROM reports WHERE status = 'open'),
		  (SELECT count(*) FROM appeals a JOIN moderation_actions ma ON ma.id = a.action_id
		   WHERE a.status = 'pending' AND ma.meme_id IS NOT NULL)`).Scan(&c.Submissions, &c.Reports, &c.Appeals)
	if err != nil {
		return ModCounts{}, fmt.Errorf("mod counts: %w", err)
	}
	return c, nil
}

// Notification is something a moderator did that a user is told about.
type Notification struct {
	ID          uuid.UUID
	Kind        string
	MemeShortID *string
	Reason      *string
	CreatedAt   time.Time
	Read        bool
}

// NotificationPage is one page of ListNotifications.
type NotificationPage struct {
	Items []Notification
	Next  string
}

// ListNotifications returns a user's notifications, newest first.
func (r *Repo) ListNotifications(ctx context.Context, user uuid.UUID, cursor string, limit int) (NotificationPage, error) {
	after, id, err := decodeCursor(cursor)
	if err != nil {
		return NotificationPage{}, err
	}
	rows, err := r.pool.Query(ctx, `
		SELECT n.id, n.kind, m.short_id, n.reason, n.created_at, n.read_at IS NOT NULL
		FROM notifications n LEFT JOIN memes m ON m.id = n.meme_id
		WHERE n.user_id = $1 AND ($2::timestamptz IS NULL OR (n.created_at, n.id) < ($2, $3))
		ORDER BY n.created_at DESC, n.id DESC LIMIT $4`, user, after, id, limit+1)
	if err != nil {
		return NotificationPage{}, fmt.Errorf("list notifications: %w", err)
	}
	items, err := pgx.CollectRows(rows, func(rw pgx.CollectableRow) (Notification, error) {
		var n Notification
		err := rw.Scan(&n.ID, &n.Kind, &n.MemeShortID, &n.Reason, &n.CreatedAt, &n.Read)
		return n, err
	})
	if err != nil {
		return NotificationPage{}, fmt.Errorf("list notifications: %w", err)
	}
	var page NotificationPage
	if len(items) > limit {
		items = items[:limit]
		page.Next = encodeCursor(items[limit-1].CreatedAt, items[limit-1].ID)
	}
	page.Items = items
	return page, nil
}

// UnreadNotifications counts a user's unread notifications.
func (r *Repo) UnreadNotifications(ctx context.Context, user uuid.UUID) (int, error) {
	var n int
	if err := r.pool.QueryRow(ctx, `SELECT count(*) FROM notifications WHERE user_id = $1 AND read_at IS NULL`, user).Scan(&n); err != nil {
		return 0, fmt.Errorf("unread notifications: %w", err)
	}
	return n, nil
}

// MaxMarkRead is the most notifications one call marks read.
const MaxMarkRead = 100

// MarkNotificationsRead marks the user's notifications with the IDs read. An ID
// that is not the user's, or not there, is ignored, so the answer says nothing
// of other users' notifications; doing it again changes nothing.
func (r *Repo) MarkNotificationsRead(ctx context.Context, user uuid.UUID, ids []uuid.UUID) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE notifications SET read_at = $3 WHERE user_id = $1 AND id = ANY($2) AND read_at IS NULL`,
		user, ids, r.now())
	if err != nil {
		return fmt.Errorf("mark notifications read: %w", err)
	}
	return nil
}
