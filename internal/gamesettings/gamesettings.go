// Package gamesettings keeps a player's own settings for the game (OurTaikoPlay) on their
// account, so that they follow the player to any device.
//
// A device has a default for each of these settings. A player's own setting, where they have
// set one, stands in for the device's default wherever they play signed in; one they have not
// set follows the device. So only what a player has set is kept (net.game_settings), and an
// answer names only that.
//
// The game reads the settings and never writes them: a player changes them on the website.
// A change names the settings it changes (Patch) and leaves the others as they are, so a page
// written before a setting was added does not undo it; of two changes to one setting the later
// stands. Nor does the package know how a request is signed in: Routes is given that.
package gamesettings

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// The ranges of a PlayOptions' values, as the game's option panel has them.
const (
	MinSpeed = 1
	MaxSpeed = 40
	// Mute is the hit sound that is silence.
	Mute = -1
	// MaxNeiro bounds the hit-sound sets a game may have; how many there are is the game's.
	MaxNeiro = 99
	// MaxBody is the largest request the routes read, in bytes.
	MaxBody = 4 << 10
)

// Courses are the choices of courses song select's score table counts a folder's bests on.
var Courses = []string{"oni_ura", "easy", "normal", "hard", "oni", "ura"}

// Scopes are the choices of what song select's score table counts: the folder the player is in
// (and the folders inside it), or every song whatever folder is open.
var Scopes = []string{"folder", "all"}

// Randoms are the choices of ランダム.
var Randoms = []string{"none", "kimagure", "detarame"}

// TimingDisplays are the choices of which pressed judgments show their early/late offset beside
// the lane while playing: 良 and 可, 可 only, or none.
var TimingDisplays = []string{"good_ok", "ok", "off"}

// Languages are the languages the game's interface is in, by the codes the game and a chart's
// translated titles call them.
var Languages = []string{"en", "ja", "zh"}

// SongLanguages are the choices of what song titles and subtitles are shown in: the
// interface's language, the original, or a language. A title without that translation is shown
// as the original.
var SongLanguages = []string{"interface", "origin", "en", "ja", "zh"}

// SongSecondLanguages are the choices of what the small title above a song's title is in: the
// original, a language, or none at all.
var SongSecondLanguages = []string{"origin", "en", "ja", "zh", "off"}

// The names of the settings that are about the player's presence (package presence), which
// reads them where they are kept.
const (
	PresenceVisibility = "presenceVisibility"
	FriendOnlineNotice = "friendOnlineNotice"
)

// Who may see whether a player is online and what they are doing: everyone, the players who
// follow them and whom they follow, or nobody.
const (
	VisibleToEveryone = "everyone"
	VisibleToMutual   = "mutual"
	VisibleToNobody   = "nobody"
)

// Visibilities are the choices of presenceVisibility, the one a player who has set none has
// first.
var Visibilities = []string{VisibleToEveryone, VisibleToMutual, VisibleToNobody}

// PlayOptions are the 演奏オプション every song starts with. オート is not among them: it is only
// ever chosen for the song at hand.
type PlayOptions struct {
	Speed   int    `json:"speed" minimum:"1" maximum:"40" doc:"The scroll speed in tenths: 10 is ×1.0."`
	Doron   bool   `json:"doron" doc:"ドロン: the notes are not drawn."`
	Abekobe bool   `json:"abekobe" doc:"あべこべ: don and ka are swapped."`
	Random  string `json:"random" enum:"none,kimagure,detarame" doc:"ランダム: きまぐれ, でたらめ or none."`
	Neiro   int    `json:"neiro" minimum:"-1" maximum:"99" doc:"The hit-sound set, from 0 in the game's order; -1 is silence. A game that has fewer sets treats one it lacks as it treats any it does not know."`
}

// Settings are the settings a player has set. One left out follows the device the player is on;
// the two about the player's presence are of the account alone, and left out they are as their
// descriptions say.
type Settings struct {
	ScoreTableCourses    string       `json:"scoreTableCourses,omitempty" enum:"oni_ura,easy,normal,hard,oni,ura" doc:"The courses song select's score table counts the player's bests on: one course, or Oni and Ura together."`
	ScoreTableScope      string       `json:"scoreTableScope,omitempty" enum:"folder,all" doc:"What song select's score table counts: the folder the player is in, or every song whatever folder is open."`
	PlayOptions          *PlayOptions `json:"playOptions,omitempty" doc:"The 演奏オプション each of the player's songs starts with; set and cleared as a whole."`
	TimingDisplay        string       `json:"timingDisplay,omitempty" enum:"good_ok,ok,off" doc:"Which pressed judgments show their early/late offset beside the player's lane while playing: 良 and 可, 可 only, or none."`
	JudgeCounter         *bool        `json:"judgeCounter,omitempty" doc:"Whether the 良/可/不可/連打 counts and 良率 panel shows beside the player's lane while playing."`
	PracticeTimingReview *bool        `json:"practiceTimingReview,omitempty" doc:"Whether a paused or finished practice attempt shows each note's offset and the misses."`
	InterfaceLanguage    string       `json:"interfaceLanguage,omitempty" enum:"en,ja,zh" doc:"The language of the game's menus and messages. Not the website's, which is the account's own preference."`
	SongLanguage         string       `json:"songLanguage,omitempty" enum:"interface,origin,en,ja,zh" doc:"What the game shows song titles and subtitles in: the language of its interface, the original, or a language. A song without that translation is shown as the original."`
	SongSecondLanguage   string       `json:"songSecondLanguage,omitempty" enum:"origin,en,ja,zh,off" doc:"What the small title above a song's title is in: the original, a language, or none. It is left out where it says the same as the title."`
	PresenceVisibility   string       "json:\"presenceVisibility,omitempty\" enum:\"everyone,mutual,nobody\" doc:\"Who may see whether the player is online and what they are doing (`GET /presence`): everyone, the players who follow them and whom they follow, or nobody. Not a device's setting: absent is `everyone`.\""
	FriendOnlineNotice   *bool        `json:"friendOnlineNotice,omitempty" doc:"Whether the player is told when a player they follow, who follows them, comes online. Not a device's setting: absent is true."`
}

// Kept is what the routes answer: the settings as they are kept.
type Kept struct {
	Settings Settings `json:"settings"`
}

// validate says what is wrong with the options' values, or nil.
func (o PlayOptions) validate() error {
	if o.Speed < MinSpeed || o.Speed > MaxSpeed {
		return fmt.Errorf("playOptions.speed must be an integer from %d to %d", MinSpeed, MaxSpeed)
	}
	if !slices.Contains(Randoms, o.Random) {
		return errors.New("playOptions.random must be none, kimagure or detarame")
	}
	if o.Neiro < Mute || o.Neiro > MaxNeiro {
		return fmt.Errorf("playOptions.neiro must be an integer from %d to %d", Mute, MaxNeiro)
	}
	return nil
}

// The settings by the names a Patch and the kept document call them, each with how its value
// is read from a change: the value as it is kept, or what is wrong with it.
var readers = map[string]func(json.RawMessage) (any, error){
	"scoreTableCourses":    readChoice("scoreTableCourses", Courses),
	"scoreTableScope":      readChoice("scoreTableScope", Scopes),
	"timingDisplay":        readChoice("timingDisplay", TimingDisplays),
	"interfaceLanguage":    readChoice("interfaceLanguage", Languages),
	"songLanguage":         readChoice("songLanguage", SongLanguages),
	"songSecondLanguage":   readChoice("songSecondLanguage", SongSecondLanguages),
	PresenceVisibility:     readChoice(PresenceVisibility, Visibilities),
	FriendOnlineNotice:     readSwitch(FriendOnlineNotice),
	"judgeCounter":         readSwitch("judgeCounter"),
	"practiceTimingReview": readSwitch("practiceTimingReview"),
	"playOptions": func(raw json.RawMessage) (any, error) {
		// Every option is sent: the options are set as a whole.
		var sent struct {
			Speed   *int    `json:"speed"`
			Doron   *bool   `json:"doron"`
			Abekobe *bool   `json:"abekobe"`
			Random  *string `json:"random"`
			Neiro   *int    `json:"neiro"`
		}
		d := json.NewDecoder(bytes.NewReader(raw))
		d.DisallowUnknownFields()
		if d.Decode(&sent) != nil || sent.Speed == nil || sent.Doron == nil || sent.Abekobe == nil || sent.Random == nil || sent.Neiro == nil {
			return nil, errors.New("playOptions must be an object of speed, doron, abekobe, random and neiro, and nothing else")
		}
		options := PlayOptions{*sent.Speed, *sent.Doron, *sent.Abekobe, *sent.Random, *sent.Neiro}
		return options, options.validate()
	},
}

// readChoice reads the value of a setting that is one of choices.
func readChoice(name string, choices []string) func(json.RawMessage) (any, error) {
	last := len(choices) - 1
	return func(raw json.RawMessage) (any, error) {
		var choice string
		if json.Unmarshal(raw, &choice) != nil || !slices.Contains(choices, choice) {
			return nil, fmt.Errorf("%s must be %s or %s", name, strings.Join(choices[:last], ", "), choices[last])
		}
		return choice, nil
	}
}

// readSwitch reads the value of a setting that is on or off: true or false, and nothing else.
func readSwitch(name string) func(json.RawMessage) (any, error) {
	return func(raw json.RawMessage) (any, error) {
		var on bool
		if json.Unmarshal(raw, &on) != nil {
			return nil, fmt.Errorf("%s must be true or false", name)
		}
		return on, nil
	}
}

// Patch is a change to a player's settings: {"<setting>": value | null, …}. A setting with a
// value is set to it, one with null is cleared (it follows the device again), and one left out
// stays as it is.
type Patch map[string]json.RawMessage

// UnmarshalJSON reads a change; a setting there is none of is an error, as an unknown field of
// any request body is.
func (p *Patch) UnmarshalJSON(data []byte) error {
	var sent map[string]json.RawMessage
	if err := json.Unmarshal(data, &sent); err != nil {
		return err
	}
	if sent == nil {
		return errors.New("not an object")
	}
	for name := range sent {
		if readers[name] == nil {
			return fmt.Errorf("unknown field %q", name)
		}
	}
	*p = sent
	return nil
}

// Schema describes a change: every setting, or null.
func (Patch) Schema(r huma.Registry) *huma.Schema {
	settings := r.Schema(reflect.TypeFor[Settings](), false, "")
	options := r.Schema(reflect.TypeFor[PlayOptions](), true, "")
	// nullable is the setting's schema that also takes null, which clears it.
	nullable := func(name string) *huma.Schema {
		schema := *settings.Properties[name]
		schema.Nullable = true
		if schema.Enum != nil {
			schema.Enum = append(slices.Clone(schema.Enum), nil)
		}
		return &schema
	}
	return &huma.Schema{
		Type:                 "object",
		Description:          "A change to the player's settings. A setting with a value is set to it, one that is `null` is cleared and follows the device again, and one left out stays as it is.",
		AdditionalProperties: false,
		Properties: map[string]*huma.Schema{
			"scoreTableCourses": nullable("scoreTableCourses"),
			"scoreTableScope":   nullable("scoreTableScope"),
			"playOptions": {Description: settings.Properties["playOptions"].Description,
				OneOf: []*huma.Schema{options, {Type: "null"}}},
			"timingDisplay":        nullable("timingDisplay"),
			"judgeCounter":         nullable("judgeCounter"),
			"practiceTimingReview": nullable("practiceTimingReview"),
			"interfaceLanguage":    nullable("interfaceLanguage"),
			"songLanguage":         nullable("songLanguage"),
			"songSecondLanguage":   nullable("songSecondLanguage"),
			PresenceVisibility:     nullable(PresenceVisibility),
			FriendOnlineNotice:     nullable(FriendOnlineNotice),
		},
	}
}

// read is the change as the store makes it: the values to set, as they are kept, and the names
// of the settings to clear. Its error says which value is wrong.
func (p Patch) read() (set map[string]any, clear []string, err error) {
	set = map[string]any{}
	for name, raw := range p {
		if string(bytes.TrimSpace(raw)) == "null" {
			clear = append(clear, name)
			continue
		}
		if set[name], err = readers[name](raw); err != nil {
			return nil, nil, err
		}
	}
	return set, clear, nil
}

// DB is a pool, a connection or a transaction that reads net.
type DB interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// Store reads and writes net.game_settings.
type Store struct {
	DB DB
}

// Load is the settings the player has set; none for a player who has set nothing.
func (s Store) Load(ctx context.Context, user string) (Settings, error) {
	var kept []byte
	err := s.DB.QueryRow(ctx, `SELECT settings FROM net.game_settings WHERE user_id=$1`, user).Scan(&kept)
	if errors.Is(err, pgx.ErrNoRows) {
		return Settings{}, nil
	}
	if err != nil {
		return Settings{}, err
	}
	var settings Settings
	return settings, json.Unmarshal(kept, &settings)
}

// Change sets and clears settings of the player in one step and returns the settings as they
// are kept after it. The settings it does not name stay as another change left them.
func (s Store) Change(ctx context.Context, user string, set map[string]any, clear []string) (Settings, error) {
	text, err := json.Marshal(set)
	if err != nil {
		return Settings{}, err
	}
	if clear == nil {
		clear = []string{}
	}
	var kept []byte
	err = s.DB.QueryRow(ctx, `INSERT INTO net.game_settings AS kept (user_id,settings) VALUES($1,$2::jsonb)
 ON CONFLICT(user_id) DO UPDATE SET settings=(kept.settings || $2::jsonb) - $3::text[], updated_at=now()
 RETURNING settings`, user, string(text), clear).Scan(&kept)
	if err != nil {
		return Settings{}, err
	}
	var settings Settings
	return settings, json.Unmarshal(kept, &settings)
}

// Auth says who a request is from: a *web.Problem (401, or with write 403 for a request that may
// not change anything, such as a website's request without its CSRF token) when nobody may ask.
type Auth func(r *http.Request, write bool) (user string, err error)

// The routes' paths: the game's, which only reads, and the website's.
const (
	GamePath = "/api/game/settings"
	SitePath = "/api/me/game-settings"
)

// Routes serves the settings' API on mux, for players auth signs in: for the game (with its
// token) when game, for the website (with its session) when not. The site mounts it once for
// each.
//
//	GET   /api/game/settings     → {"settings": {…}}, only what the player has set
//	GET   /api/me/game-settings  → the same
//	PATCH /api/me/game-settings  {"<setting>": value | null, …} → the settings after the change
//
// Every answer is the request's own (begin).
func (s Store) Routes(mux *http.ServeMux, game bool, auth Auth) {
	inner := http.NewServeMux()
	s.Operations(game, auth)(operations.New(inner, operations.Config{}))
	if game {
		mux.Handle("GET "+GamePath, begin(inner))
		return
	}
	mux.Handle("GET "+SitePath, begin(inner))
	mux.Handle("PATCH "+SitePath, begin(inner))
}

// begin marks an answer as this request's own: a player's settings are never served from a
// cache.
func begin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Request-ID", web.NewID())
		w.Header().Set("Cache-Control", "no-store")
		next.ServeHTTP(w, r)
	})
}

type updateMyGameSettingsInput struct {
	Body Patch
}

// Operations declares the settings' API for the game or the website (Routes).
func (s Store) Operations(game bool, auth Auth) func(huma.API) {
	get := func(ctx context.Context, _ *struct{}) (*operations.Answer[Kept], error) {
		user, err := auth(operations.Request(ctx), false)
		if err != nil {
			return nil, err
		}
		settings, err := s.Load(ctx, user)
		if err != nil {
			return nil, err
		}
		return operations.With(Kept{settings}), nil
	}
	update := func(ctx context.Context, in *updateMyGameSettingsInput) (*operations.Answer[Kept], error) {
		user, err := auth(operations.Request(ctx), true)
		if err != nil {
			return nil, err
		}
		set, clear, err := in.Body.read()
		if err != nil {
			return nil, web.NewProblem(400, "GAME_SETTINGS_INVALID", err.Error())
		}
		// A change that names nothing changes nothing, and keeps nothing for a player who has
		// set nothing.
		if len(set) == 0 && len(clear) == 0 {
			return get(ctx, nil)
		}
		settings, err := s.Change(ctx, user, set, clear)
		if err != nil {
			return nil, err
		}
		return operations.With(Kept{settings}), nil
	}
	const follows = "Only the settings the player has set are named: one that is absent follows the default of the device the player is on. The answer is `Cache-Control: no-store`."
	if game {
		return func(api huma.API) {
			operations.Register(api, huma.Operation{
				OperationID: "getGameSettings",
				Method:      http.MethodGet,
				Path:        "/game/settings",
				Tags:        []string{"Game"},
				Summary:     "Get the player's game settings",
				Description: "The signed-in player's own settings for the game, which stand in for the device's defaults wherever they play signed in. " + follows + "\n\nThe game only reads them; a player changes them on the website (`PATCH /me/game-settings`).",
				Security:    operations.GameToken,
				Responses: map[string]*huma.Response{
					"200": {Description: "The settings the player has set."},
					"401": operations.Unauthorized,
				},
			}, get)
		}
	}
	return func(api huma.API) {
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID: "getMyGameSettings",
			Method:      http.MethodGet,
			Path:        "/me/game-settings",
			Tags:        []string{"Game settings"},
			Summary:     "Get your game settings",
			Description: "Requires sign-in. The caller's own settings for the game, which stand in for a device's defaults wherever they play signed in. " + follows,
			Responses:   map[string]*huma.Response{"200": {Description: "The settings the caller has set."}},
		}, false), get)
		operations.Register(api, operations.WithSession(huma.Operation{
			OperationID:  "updateMyGameSettings",
			Method:       http.MethodPatch,
			Path:         "/me/game-settings",
			Tags:         []string{"Game settings"},
			MaxBodyBytes: MaxBody,
			Summary:      "Change your game settings",
			Description:  "Requires sign-in. Sets the settings the body names to their values and clears the ones it names as `null`, which follow the device again; the settings it leaves out stay as they are. `playOptions` is set and cleared as a whole: all five options are sent. The answer is the settings after the change. The game takes a change up the next time it reads the settings. The body is at most 4 KiB.",
			RequestBody: &huma.RequestBody{Content: map[string]*huma.MediaType{"application/json": {
				Example: map[string]any{"scoreTableCourses": "oni", "playOptions": nil},
			}}},
			Responses: map[string]*huma.Response{
				"200": {Description: "The settings the caller has set, after the change."},
				"400": operations.Problem("`GAME_SETTINGS_INVALID` a value is not one its setting takes (the message names it), `REQUEST_INVALID` the body is not a JSON object or names a setting there is none of"),
			},
		}, true), update)
	}
}

func init() {
	operations.Named(Settings{}, "GameSettings")
	operations.Named(PlayOptions{}, "GamePlayOptions")
	operations.Named(Kept{}, "GameSettingsKept")
	operations.Describe(Settings{}, "A player's own settings for the game. Each stands in for the device's default; one that is absent follows the device.")
	operations.Describe(PlayOptions{}, "The 演奏オプション a song starts with. オート is not among them: it is chosen for one song only and never kept.")
	operations.Describe(Kept{}, "A player's game settings as they are kept.")
}
