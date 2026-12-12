package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/files"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// Events are what the site holds for a time and players take part in (migration 0038_events).
// The catalog (net.events) is the site's; each event is of one source, whose managers keep it
// (POST, PUT and DELETE /events). The only kind yet is a charting event: a player enters it with
// a new chart as they upload it (POST /charts, field eventId), which chart_events records.
//
// An event may ask something of whoever enters. A requirement is a word in events.requirements;
// what it means is said here, in requirements, and nowhere else: the website shows what
// GET /events tells it and the upload is judged again when it arrives.
//
// An event may also take one chart of each uploader and no more (events.single_entry). Whoever
// has a chart entered enters no other until that chart is deleted: the entry of a deleted chart
// is kept with it, but counts for nothing (liveEntry).

// requireBilibili is met by an account with a bilibili account bound to it at the account center.
const requireBilibili = "bilibili_account"

// requirements is every requirement there is, each with the platform whose bound account meets
// it. The table's check (events_requirements) keeps to the same words.
var requirements = map[string]string{requireBilibili: "bilibili"}

// meets says whether the player meets a requirement. One this server does not know is not met.
func meets(u User, requirement string) bool {
	platform, known := requirements[requirement]
	return known && platformAccount(u, platform) != ""
}

// platformAccount is the platform's ID of the account of that platform the player has bound,
// "" without one.
func platformAccount(u User, platform string) string {
	for _, bound := range u.SocialAccounts {
		if bound.Provider == platform {
			return bound.ID
		}
	}
	return ""
}

// EventRequirement is one thing an event asks, and whether the viewer meets it (false for a
// visitor who is not signed in).
type EventRequirement struct {
	Kind string "json:\"kind\" enum:\"bilibili_account\" doc:\"`bilibili_account`: a bilibili account bound to the player's account at the account center.\""
	Met  bool   `json:"met" doc:"Whether the viewer meets it; false for a visitor."`
}

// Event is an event of this source as the viewer finds it.
type Event struct {
	ID   string `json:"id" pattern:"^[a-z0-9][a-z0-9-]{0,31}$"`
	Kind string "json:\"kind\" doc:\"The kind of event; the only one yet is `charting`.\""
	Name string `json:"name" maxLength:"80"`
	// Description is the holders' own words, Markdown as the website reads it.
	Description string `json:"description" maxLength:"4000" doc:"The holders' own words, in Markdown."`
	// StartsAt and EndsAt bound when the event can be entered; null for no limit on that side.
	StartsAt *time.Time `json:"startsAt" nullable:"true" doc:"From when the event can be entered; null for no limit."`
	EndsAt   *time.Time `json:"endsAt" nullable:"true" doc:"Until when (exclusive) the event can be entered; null for no limit."`
	// Open is whether the event can be entered now.
	Open         bool               `json:"open" doc:"Whether the event can be entered now."`
	Requirements []EventRequirement `json:"requirements"`
	// Eligible is whether the viewer meets every requirement. It says nothing of Open.
	Eligible bool "json:\"eligible\" doc:\"Whether the viewer is signed in and meets every requirement. Says nothing of `open`.\""
	// SingleEntry is whether the event takes one chart of each uploader and no more.
	SingleEntry bool `json:"singleEntry" doc:"Whether the event takes one chart of each uploader and no more (a deleted chart no longer counts)."`
	// Entered is whether the viewer has a chart entered in it.
	Entered bool `json:"entered" doc:"Whether the viewer has a chart that is not deleted entered in it."`
	// EntryCount is how many of the source's published charts are entered in it.
	EntryCount int `json:"entryCount" doc:"How many published charts are entered in it."`
}

// liveEntry selects the entries (chart_events ce) whose chart is not deleted.
const liveEntry = `EXISTS(SELECT 1 FROM charts lc WHERE lc.id=ce.chart_id AND lc.status<>'deleted')`

// eventSelect reads events as the player $1 finds them ("" for a visitor); see readEvent.
const eventSelect = `SELECT v.id,v.kind,v.name,v.description,v.starts_at,v.ends_at,
 (v.starts_at IS NULL OR v.starts_at<=now()) AND (v.ends_at IS NULL OR v.ends_at>now()),v.requirements,v.single_entry,
 EXISTS(SELECT 1 FROM chart_events ce WHERE ce.event_id=v.id AND ce.entered_by=$1 AND ` + liveEntry + `),
 (SELECT count(*) FROM chart_events ce JOIN charts c ON c.id=ce.chart_id WHERE ce.event_id=v.id AND c.status='published')
 FROM net.events v`

// viewerID is the $1 of eventSelect for u, nil for a visitor.
func viewerID(u *User) string {
	if u == nil {
		return ""
	}
	return u.ID
}

// readEvent reads a row of eventSelect as u finds it; a nil u is a visitor, who meets nothing.
func readEvent(row pgx.Row, u *User) (Event, error) {
	var v Event
	var asked []string
	if e := row.Scan(&v.ID, &v.Kind, &v.Name, &v.Description, &v.StartsAt, &v.EndsAt, &v.Open, &asked, &v.SingleEntry, &v.Entered, &v.EntryCount); e != nil {
		return v, e
	}
	v.Requirements = make([]EventRequirement, len(asked))
	v.Eligible = u != nil
	for i, kind := range asked {
		v.Requirements[i] = EventRequirement{Kind: kind, Met: u != nil && meets(*u, kind)}
		v.Eligible = v.Eligible && v.Requirements[i].Met
	}
	return v, nil
}

// eventViewer is who asks about events, nil for a visitor.
func (s *Server) eventViewer(ctx context.Context) (*User, error) {
	v, e := s.current(operations.Request(ctx))
	switch {
	case e == nil:
		// What a viewer meets is theirs alone and changes as they bind an account.
		operations.Header(ctx).Set("Cache-Control", "private, no-store")
		return &v.User, nil
	case errors.Is(e, pgx.ErrNoRows):
		operations.Header(ctx).Set("Cache-Control", "private, no-store")
		return nil, nil
	}
	return nil, e
}

// eventList answers GET /events: this source's events, the newest first, with what each asks
// and whether the viewer meets it. Past events are listed too, since charts name theirs by ID.
func (s *Server) eventList(ctx context.Context, _ *struct{}) (*operations.Answer[listEventsResponse], error) {
	viewer, e := s.eventViewer(ctx)
	if e != nil {
		return nil, e
	}
	rows, e := s.DB.Query(ctx, eventSelect+` WHERE v.source=$2 ORDER BY v.created_at DESC,v.id`, viewerID(viewer), s.source().schema())
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []Event{}
	for rows.Next() {
		item, e := readEvent(rows, viewer)
		if e != nil {
			return nil, e
		}
		items = append(items, item)
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	return operations.With(listEventsResponse{items}), nil
}

// eventOf reads this source's event of that ID as u finds it; pgx.ErrNoRows without one.
func (s *Server) eventOf(ctx context.Context, id string, u *User) (Event, error) {
	return readEvent(s.DB.QueryRow(ctx, eventSelect+` WHERE v.id=$2 AND v.source=$3`, viewerID(u), id, s.source().schema()), u)
}

// eventDetail answers GET /events/{event}: one event of this source, as the list has it.
func (s *Server) eventDetail(ctx context.Context, in *EventRef) (*operations.Answer[Event], error) {
	viewer, e := s.eventViewer(ctx)
	if e != nil {
		return nil, e
	}
	event, e := s.eventOf(ctx, in.Event, viewer)
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, errNoEvent
	}
	if e != nil {
		return nil, e
	}
	return operations.With(event), nil
}

// EventRef is a route's event: path parameter event.
type EventRef struct {
	Event string `path:"event" doc:"The event's ID."`
}

var errNoEvent = web.NewProblem(http.StatusNotFound, "EVENT_NOT_FOUND", "活动不存在")

type listEventsResponse struct {
	Items []Event `json:"items"`
}

type listEventEntriesResponse struct {
	Items []EventEntry `json:"items"`
}

// eventHolder is who a request for the work of an event's holders is from, as an operation's
// error: 401 or 403 for anyone but the source's managers, who hold the events.
func (s *Server) eventHolder(r *http.Request, csrf bool) (session, error) {
	v, e := s.signedIn(r, csrf)
	if e == nil && !v.User.IsAdmin {
		e = web.NewProblem(http.StatusForbidden, "FORBIDDEN", "只有曲库管理员可以管理活动")
	}
	return v, e
}

// What the managers write of an event must keep to the table's checks.
var eventIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,31}$`)

const (
	maxEventName        = 80
	maxEventDescription = 4000
)

// EventInput is what a manager says of an event; the ID is told apart, since it never changes.
type EventInput struct {
	Name         string     `json:"name" minLength:"1" maxLength:"80" doc:"Trimmed; 1–80 characters."`
	Description  string     `json:"description" required:"false" maxLength:"4000" default:"" doc:"Markdown; trimmed, line endings normalised, at most 4000 characters."`
	StartsAt     *time.Time "json:\"startsAt\" required:\"false\" nullable:\"true\" doc:\"Null or absent for no limit; must be before `endsAt` when both are set.\""
	EndsAt       *time.Time `json:"endsAt" required:"false" nullable:"true"`
	Requirements []string   `json:"requirements" required:"false" enum:"bilibili_account" default:"[]" doc:"What entrants must meet; duplicates are dropped."`
	SingleEntry  bool       `json:"singleEntry" required:"false" default:"false" doc:"Take one chart of each uploader and no more."`
}

// clean puts the input as it is kept, or says what is wrong with it.
func (in *EventInput) clean() error {
	invalid := func(message string) error {
		return web.NewProblem(http.StatusUnprocessableEntity, "EVENT_INVALID", message)
	}
	in.Name = strings.TrimSpace(in.Name)
	in.Description = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(in.Description, "\r\n", "\n"), "\r", "\n"))
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > maxEventName || utf8.RuneCountInString(in.Description) > maxEventDescription {
		return invalid("活动名称需要 1–80 个字符，说明最多 4000 个字符")
	}
	if in.StartsAt != nil && in.EndsAt != nil && !in.StartsAt.Before(*in.EndsAt) {
		return invalid("开始时间必须早于结束时间")
	}
	asked := []string{}
	for _, kind := range in.Requirements {
		if _, known := requirements[kind]; !known {
			return invalid("没有这种参与要求")
		}
		if !slices.Contains(asked, kind) {
			asked = append(asked, kind)
		}
	}
	in.Requirements = asked
	return nil
}

// createEventRequest is a new event: its ID and what a manager says of it.
type createEventRequest struct {
	ID string `json:"id" pattern:"^[a-z0-9][a-z0-9-]{0,31}$" doc:"The event's ID, unique across the site."`
	EventInput
}

type createEventInput struct {
	Body createEventRequest
}

type updateEventInput struct {
	EventRef
	Body EventInput
}

// createEvent answers POST /events {"id","name","description","startsAt","endsAt","requirements","singleEntry"},
// for the source's managers: a new charting event of this source.
func (s *Server) createEvent(ctx context.Context, in *createEventInput) (*operations.Answer[Event], error) {
	v, e := s.eventHolder(operations.Request(ctx), true)
	if e != nil {
		return nil, e
	}
	body := in.Body
	if !eventIDPattern.MatchString(body.ID) {
		return nil, web.NewProblem(http.StatusUnprocessableEntity, "EVENT_INVALID", "活动 ID 只能用小写字母、数字和连字符，最多 32 个字符")
	}
	if e = body.clean(); e != nil {
		return nil, e
	}
	_, e = s.DB.Exec(ctx, `INSERT INTO net.events(id,kind,source,name,description,starts_at,ends_at,requirements,single_entry) VALUES($1,'charting',$2,$3,$4,$5,$6,$7,$8)`,
		body.ID, s.source().schema(), body.Name, body.Description, body.StartsAt, body.EndsAt, body.Requirements, body.SingleEntry)
	var taken *pgconn.PgError
	if errors.As(e, &taken) && taken.Code == "23505" {
		return nil, web.NewProblem(http.StatusConflict, "EVENT_EXISTS", "已经有这个 ID 的活动")
	}
	if e != nil {
		return nil, e
	}
	event, e := s.eventOf(ctx, body.ID, &v.User)
	if e != nil {
		return nil, e
	}
	return operations.With(event), nil
}

// saveEvent answers PUT /events/{event} {"name","description","startsAt","endsAt","requirements","singleEntry"},
// for the source's managers: the whole of what an event says. Charts already entered stay
// entered, whatever the event asks afterwards and however many of them are one uploader's.
func (s *Server) saveEvent(ctx context.Context, in *updateEventInput) (*operations.Answer[Event], error) {
	v, e := s.eventHolder(operations.Request(ctx), true)
	if e != nil {
		return nil, e
	}
	body := in.Body
	if e = body.clean(); e != nil {
		return nil, e
	}
	id := in.Event
	done, e := s.DB.Exec(ctx, `UPDATE net.events SET name=$3,description=$4,starts_at=$5,ends_at=$6,requirements=$7,single_entry=$8 WHERE id=$1 AND source=$2`,
		id, s.source().schema(), body.Name, body.Description, body.StartsAt, body.EndsAt, body.Requirements, body.SingleEntry)
	if e != nil {
		return nil, e
	}
	if done.RowsAffected() == 0 {
		return nil, errNoEvent
	}
	event, e := s.eventOf(ctx, id, &v.User)
	if e != nil {
		return nil, e
	}
	return operations.With(event), nil
}

// deleteEvent answers DELETE /events/{event}, for the source's managers. An event charts were
// entered in stays: its entries are what happened.
func (s *Server) deleteEvent(ctx context.Context, in *EventRef) (*struct{}, error) {
	if _, e := s.eventHolder(operations.Request(ctx), true); e != nil {
		return nil, e
	}
	done, e := s.DB.Exec(ctx, `DELETE FROM net.events WHERE id=$1 AND source=$2`, in.Event, s.source().schema())
	var held *pgconn.PgError
	if errors.As(e, &held) && held.Code == "23503" {
		return nil, web.NewProblem(http.StatusConflict, "EVENT_HAS_ENTRIES", "已经有谱面参与的活动不能删除")
	}
	if e != nil {
		return nil, e
	}
	if done.RowsAffected() == 0 {
		return nil, errNoEvent
	}
	return nil, nil
}

// EventEntryChart is the chart of an event's entry.
type EventEntryChart struct {
	ID                string            `json:"id"`
	Title             string            `json:"title"`
	Subtitle          string            `json:"subtitle"`
	TitleTranslations map[string]string `json:"titleTranslations" doc:"The title in other languages, by language code."`
	Status            string            `json:"status" enum:"published,hidden"`
}

// EventEntry is one chart entered in an event, as the event's holders see it.
type EventEntry struct {
	Chart EventEntryChart `json:"chart"`
	// Player is who entered it, nil when the account is gone.
	Player *NotificationActor `json:"player" null:"true" doc:"Who entered it; null when the account is gone."`
	// Accounts is the platform accounts the event asked for, as the player had them bound when
	// they entered: the platform's ID of each by platform ("bilibili": the UID).
	Accounts  map[string]string "json:\"accounts\" doc:\"The platform accounts the event asked for, as the player had them bound when they entered: the platform's own ID of each, by platform (`bilibili`: the UID).\""
	EnteredAt time.Time         `json:"enteredAt"`
}

// eventEntries answers GET /events/{event}/entries, for the source's managers: every chart
// entered in the event, the first entered first, with who entered it and the platform accounts
// the event asked of them. Deleted charts are left out; hidden ones are told as such.
func (s *Server) eventEntries(ctx context.Context, in *EventRef) (*operations.Answer[listEventEntriesResponse], error) {
	if _, e := s.eventHolder(operations.Request(ctx), false); e != nil {
		return nil, e
	}
	id := in.Event
	known, e := knownEvent(ctx, s.DB, s.source().schema(), id)
	if e != nil {
		return nil, e
	}
	if !known {
		return nil, errNoEvent
	}
	rows, e := s.DB.Query(ctx, `SELECT c.id,c.title,c.subtitle,c.title_translations,c.status,COALESCE(ce.entered_by,''),ce.accounts,ce.entered_at
 FROM chart_events ce JOIN charts c ON c.id=ce.chart_id WHERE ce.event_id=$1 AND c.status<>'deleted' ORDER BY ce.entered_at,c.id`, id)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	items := []EventEntry{}
	players := []string{}
	by := []string{}
	for rows.Next() {
		var item EventEntry
		var player string
		var accounts []byte
		if e = rows.Scan(&item.Chart.ID, &item.Chart.Title, &item.Chart.Subtitle, &item.Chart.TitleTranslations, &item.Chart.Status, &player, &accounts, &item.EnteredAt); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(accounts, &item.Accounts); e != nil {
			return nil, e
		}
		items = append(items, item)
		by = append(by, player)
		if player != "" {
			players = append(players, player)
		}
	}
	if e = rows.Err(); e != nil {
		return nil, e
	}
	rows.Close()
	profiles := s.publicProfiles(ctx, players)
	for i, player := range by {
		if player != "" {
			p := profiles[player]
			items[i].Player = &NotificationActor{ID: player, Nickname: p.Nickname, AvatarPath: files.Path(p.AvatarURL)}
		}
	}
	// The platform accounts are the players' own: for the holders, and kept nowhere on the way.
	operations.Header(ctx).Set("Cache-Control", "private, no-store")
	return operations.With(listEventEntriesResponse{items}), nil
}

// knownEvent says whether this source has an event of that ID.
func knownEvent(ctx context.Context, db tagQuerier, source, id string) (bool, error) {
	var known bool
	e := db.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM net.events WHERE id=$1 AND source=$2)`, id, source).Scan(&known)
	return known, e
}

// uploadEvent judges the event a new chart is to be entered in: one of this source's, open
// now, whose every requirement the uploader meets, and in which they have no chart yet when it
// takes one of each (enterEvent judges that again). It answers the event with the platform
// accounts it asks for as the uploader has them bound now, which the entry keeps. No ID is no
// event. key is the request's idempotency key: what the same request entered before is no
// second entry, so that sending it again is answered with its chart. It reports false after
// answering.
func (s *Server) uploadEvent(w http.ResponseWriter, r *http.Request, id, key string, u User) (string, map[string]string, bool) {
	if id == "" {
		return "", nil, true
	}
	event, e := s.eventOf(r.Context(), id, &u)
	if errors.Is(e, pgx.ErrNoRows) {
		problem(w, 422, "EVENT_INVALID", "活动不存在")
		return "", nil, false
	}
	if e != nil {
		internal(w, e)
		return "", nil, false
	}
	if !event.Open {
		problem(w, 409, "EVENT_CLOSED", "活动不在投稿时间内")
		return "", nil, false
	}
	if !event.Eligible {
		problem(w, 403, "EVENT_REQUIREMENTS_UNMET", "你还不满足这个活动的参与要求")
		return "", nil, false
	}
	if event.SingleEntry && event.Entered {
		var another bool
		if e = s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM chart_events ce WHERE ce.event_id=$1 AND ce.entered_by=$2 AND `+liveEntry+`
 AND NOT EXISTS(SELECT 1 FROM upload_requests q WHERE q.user_id=$2 AND q.idempotency_key=$3 AND q.chart_id=ce.chart_id))`, event.ID, u.ID, key).Scan(&another); e != nil {
			internal(w, e)
			return "", nil, false
		}
		if another {
			problem(w, 409, "EVENT_ALREADY_ENTERED", eventEnteredMessage)
			return "", nil, false
		}
	}
	accounts := map[string]string{}
	for _, asked := range event.Requirements {
		if platform := requirements[asked.Kind]; platform != "" {
			accounts[platform] = platformAccount(u, platform)
		}
	}
	return event.ID, accounts, true
}

const eventEnteredMessage = "每位上传者只能有一份谱面参与这个活动，你已经有谱面参与了"

// errEventEntered is an entry refused because its uploader has a chart in the event already.
var errEventEntered = errors.New("the uploader has a chart entered in the event")

// enterEvent records, in the transaction that publishes a new chart, the event it was entered
// in and the platform accounts its uploader met the event's requirements with. It answers
// errEventEntered for a second chart in an event that takes one of each uploader: an upload
// accepted while another was still processed is found out here.
func enterEvent(ctx context.Context, tx pgx.Tx, chart, event, user string, accounts map[string]string) error {
	if event == "" {
		return nil
	}
	if accounts == nil {
		accounts = map[string]string{}
	}
	// Entries of one event wait for each other here, so that each sees the ones before it.
	var single bool
	if e := tx.QueryRow(ctx, `SELECT single_entry FROM net.events WHERE id=$1 FOR NO KEY UPDATE`, event).Scan(&single); e != nil {
		return e
	}
	if single {
		var entered bool
		if e := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM chart_events ce WHERE ce.event_id=$1 AND ce.entered_by=$2 AND `+liveEntry+`)`, event, user).Scan(&entered); e != nil {
			return e
		}
		if entered {
			return errEventEntered
		}
	}
	_, e := tx.Exec(ctx, `INSERT INTO chart_events(chart_id,event_id,entered_by,accounts) VALUES($1,$2,$3,$4)`, chart, event, user, accounts)
	return e
}

// eventOperations declares the source's events.
func (s *Server) eventOperations(api huma.API) {
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createEvent",
		Method:        http.MethodPost,
		Path:          "/events",
		DefaultStatus: http.StatusCreated,
		Tags:          []string{"Events"},
		Summary:       "Create an event",
		Description:   "Only a manager of the source. Creates a charting event of this source under an ID that never changes.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The event as the caller finds it"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"409": operations.Problem("`EVENT_EXISTS` the ID is taken"),
			"422": operations.Problem("`EVENT_INVALID` ID, name or description length, start not before end, or unknown requirement"),
		},
	}, true), s.createEvent)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateEvent",
		Method:      http.MethodPut,
		Path:        "/events/{event}",
		Tags:        []string{"Events"},
		Summary:     "Replace an event",
		Description: "Only a manager of the source. Replaces everything the event says but its ID; a field left out is cleared. Charts already entered stay entered, whatever the event asks afterwards.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The event as saved"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`EVENT_NOT_FOUND`"),
			"422": operations.Problem("`EVENT_INVALID`"),
		},
	}, true), s.saveEvent)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "deleteEvent",
		Method:        http.MethodDelete,
		Path:          "/events/{event}",
		DefaultStatus: http.StatusNoContent,
		Tags:          []string{"Events"},
		Summary:       "Delete an event",
		Description:   "Only a manager of the source. An event that charts were entered in cannot be deleted.",
		Responses: map[string]*huma.Response{
			"204": {Description: "Deleted"},
			"403": operations.Problem("`FORBIDDEN` not a manager, `CSRF_INVALID`"),
			"404": operations.Problem("`EVENT_NOT_FOUND`"),
			"409": operations.Problem("`EVENT_HAS_ENTRIES`"),
		},
	}, true), s.deleteEvent)
	operations.Register(api, huma.Operation{
		OperationID: "listEvents",
		Method:      http.MethodGet,
		Path:        "/events",
		Tags:        []string{"Events"},
		Summary:     "List events",
		Description: "The source's events, the newest first, past ones included, each with what it asks of entrants. A signed-in viewer also learns which requirements they meet and whether they have a chart entered. The only kind of event yet is a charting event, entered with a new chart as it is uploaded (field `eventId` of the chart upload).",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The events"},
		},
	}, s.eventList)
	operations.Register(api, huma.Operation{
		OperationID: "getEvent",
		Method:      http.MethodGet,
		Path:        "/events/{event}",
		Tags:        []string{"Events"},
		Summary:     "Get an event",
		Description: "One event of this source, as the list has it.",
		Security:    operations.MaybeSession,
		Responses: map[string]*huma.Response{
			"200": {Description: "The event"},
			"404": operations.Problem("`EVENT_NOT_FOUND`"),
		},
	}, s.eventDetail)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listEventEntries",
		Method:      http.MethodGet,
		Path:        "/events/{event}/entries",
		Tags:        []string{"Events"},
		Summary:     "List an event's entries",
		Description: "Only a manager of the source. Every chart entered in the event, the first entered first, with who entered it and the platform accounts the event asked of them. Deleted charts are left out; hidden ones are listed with their status.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The entries"},
			"403": operations.Problem("`FORBIDDEN` not a manager"),
			"404": operations.Problem("`EVENT_NOT_FOUND`"),
		},
	}, false), s.eventEntries)
}

func init() {
	operations.Describe(Event{}, "An event of the source as the viewer finds it.")
	operations.Describe(EventRequirement{}, "One thing an event asks of whoever enters.")
	operations.Describe(EventEntry{}, "One chart entered in an event, as the event's holders see it.")
	operations.Describe(EventInput{}, "What a manager says of an event.")
}
