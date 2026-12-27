package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"ourtaiko.dev/net/internal/web/operations"

	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
)

// Pointers distinguish required zero-valued counts from missing/null fields.
type scoreSubmission struct {
	// The chart_difficulties row of the block that was really played.
	DifficultyID int64  `json:"difficultyId"`
	Good         *int64 `json:"good"`
	OK           *int64 `json:"ok"`
	Bad          *int64 `json:"bad"`
	// Deprecated: the score is the site's, worked out from the counts (scores_shinuchi).
	// Released games still send theirs: it is read so the request is not refused, and
	// dropped (normalize). Clients leave it out.
	Score      *int64          `json:"score,omitempty"`
	Drumroll   *int64          `json:"drumroll"`
	MaxCombo   *int64          `json:"max_combo"`
	ReplayData json.RawMessage `json:"replay_data,omitempty"`
	// Omit zero from the digest to preserve retries of pre-ClearStatus requests.
	ClearStatus int `json:"ClearStatus,omitempty"`
	// Ad-Libs hit as [良, 可] and mines hit, outside good/ok/bad; optional, and left out of the
	// digest when zero for the same reason (normalize turns [0,0] into nil).
	AdLib []int64 `json:"adlib,omitempty"`
	Mines int64   `json:"mines,omitempty"`
}

type Score struct {
	ID     string `json:"id"`
	UserID string `json:"userId" doc:"The player."`
	SongID string `json:"songId" doc:"The chart's ID."`
	// The block that was played; Course and Side describe it.
	DifficultyID int64  "json:\"difficultyId\" doc:\"The chart block that was played; `course` and `side` describe it.\""
	Course       string `json:"course" enum:"Easy,Normal,Hard,Oni,Edit"`
	Side         string `json:"side" enum:"single,p1,p2"`
	Good         int64  `json:"good" doc:"良 count."`
	OK           int64  `json:"ok" doc:"可 count."`
	Bad          int64  `json:"bad" doc:"不可 count."`
	Score        int64  `json:"score" doc:"The site's score, worked out from the counts by the block's scoring."`
	Drumroll     int64  `json:"drumroll" doc:"Drumroll hits."`
	MaxCombo     int64  `json:"max_combo"`
	ClearStatus  int    `json:"ClearStatus" minimum:"0" maximum:"3" doc:"Clear status as the game sent it, 0–3 (higher is better)."`
	// [良, 可] of the Ad-Libs hit and the mines hit; zero for plays from before they were kept.
	AdLib [2]int64 `json:"adlib" doc:"Ad-Libs hit as [良, 可]; zeros for plays from before they were kept."`
	Mines int64    `json:"mines" doc:"Mines hit."`
	// False once the song's TJA or audio was replaced after this play.
	IsLatest    bool      `json:"isLatest" doc:"False once the song's TJA or audio was replaced after this play."`
	SubmittedAt time.Time `json:"submittedAt"`
	// The play's recording is kept: GET /api/scores/{id}/replay.
	HasReplay bool "json:\"hasReplay\" doc:\"The play's recording is kept (`GET /sources/{source}/scores/{id}/replay`).\""
	// ReplayPlayable: the recording can be shown, as the files it was made on are kept for it
	// (replay_files.go).
	ReplayPlayable bool "json:\"replayPlayable\" doc:\"The recording can be watched: the files it was played on are there (`files` of `GET /sources/{source}/scores/{id}/replay`). False without a recording, and for a play of files replaced before such files were kept.\""
	// ScoreRank is the rank against the block's kiwami line (net.score_rank): 0 none, 1–6 白粋 to
	// 紫雅, 7 極; nil for a score the site did not work out (block not scored, content replaced).
	ScoreRank *int `json:"scoreRank" nullable:"true" minimum:"0" maximum:"7" doc:"Rank against the block's kiwami line: 0 none, 1–6 白粋 to 紫雅, 7 極; null for a score the site did not work out (block not scored, or content replaced since the play)."`
	// TwoPlayer: the play is one of two (match_id); the other player's score may not have
	// arrived. Remote: the two played on a machine each.
	TwoPlayer bool `json:"twoPlayer" doc:"The play is one of a two-player play, on one machine or on two; the other player's score may not have arrived yet."`
	Remote    bool "json:\"remote\" doc:\"The two players of a two-player play were each on a machine of their own; false for one on one machine, and when `twoPlayer` is false.\""
}

func (v *scoreSubmission) valid() bool {
	if v.DifficultyID <= 0 {
		return false
	}
	for _, count := range []*int64{v.Good, v.OK, v.Bad, v.Drumroll, v.MaxCombo} {
		if count == nil || *count < 0 || *count > 2147483647 {
			return false
		}
	}
	if v.AdLib != nil && (len(v.AdLib) != 2 || v.AdLib[0] < 0 || v.AdLib[0] > 2147483647 || v.AdLib[1] < 0 || v.AdLib[1] > 2147483647) {
		return false
	}
	if v.Mines < 0 || v.Mines > 2147483647 {
		return false
	}
	return v.ClearStatus >= 0 && v.ClearStatus <= 3
}

// normalize drops the game's score, which the site does not use, and an all-zero adlib, so
// each digests as a request without it.
func (v *scoreSubmission) normalize() {
	v.Score = nil
	if len(v.AdLib) == 2 && v.AdLib[0] == 0 && v.AdLib[1] == 0 {
		v.AdLib = nil
	}
}

// adLibValue is the adlib column for a submission: [0,0] when it sent none.
func (v *scoreSubmission) adLibValue() []int64 {
	if v.AdLib == nil {
		return []int64{0, 0}
	}
	return v.AdLib
}

// scoreSelect reads scores, aliased sc, with the block each was played on.
const scoreColumns = `sc.id,sc.user_id,d.chart_id,sc.difficulty_id,d.course,d.side,sc.good,sc.ok,sc.bad,sc.score,sc.drumroll,sc.max_combo,sc.clear_status,sc.is_latest,sc.submitted_at,sc.adlib,sc.mines,sc.replay_data IS NOT NULL,sc.score_rank,sc.match_id IS NOT NULL,sc.match_remote,` + replayPlayable
const scoreSelect = `SELECT ` + scoreColumns + ` FROM scores sc JOIN chart_difficulties d ON d.id=sc.difficulty_id`

func readScore(row pgx.Row) (Score, error) {
	var v Score
	err := row.Scan(v.fields()...)
	return v, err
}

// fields are the scan targets of scoreColumns, in order.
func (v *Score) fields() []any {
	return []any{&v.ID, &v.UserID, &v.SongID, &v.DifficultyID, &v.Course, &v.Side, &v.Good, &v.OK, &v.Bad, &v.Score, &v.Drumroll, &v.MaxCombo, &v.ClearStatus, &v.IsLatest, &v.SubmittedAt, &v.AdLib, &v.Mines, &v.HasReplay, &v.ScoreRank, &v.TwoPlayer, &v.Remote, &v.ReplayPlayable}
}

func (s *Server) submitScore(ctx context.Context, in *submitGameScoreInput) (*submitGameScoreOutput, error) {
	u, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	input, key := in.Body, in.Key
	if !input.valid() {
		return nil, web.NewProblem(422, "SCORE_INVALID", "需要有效的谱面块 ID 和全部五项计数（good、ok、bad、drumroll、max_combo），均为非负整数，上限 2147483647；ClearStatus 必须为 0–3；adlib 若有须为两个非负整数，mines 须为非负整数")
	}
	input.ReplayData = normalizeScoreReplay(input.ReplayData)
	input.normalize()
	match := readScoreMatch(input.Match)
	payload, _ := json.Marshal(input.scoreSubmission)
	digest := web.Hash(string(payload))
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Serialize submissions against resource replacement on the same song.
	// A replacement may have removed the block together with this very score.
	var published, scorable bool
	err = tx.QueryRow(ctx, `SELECT `+publishedChart+`,d.good_points IS NOT NULL FROM chart_difficulties d JOIN charts c ON c.id=d.chart_id WHERE d.id=$1 FOR SHARE OF c`, input.DifficultyID).Scan(&published, &scorable)
	found := err == nil
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return nil, err
	}
	if key != "" {
		if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1,0))`, "score:"+u.User.ID+":"+key); err != nil {
			return nil, err
		}
		var retired bool
		if err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM retired_score_requests WHERE user_id=$1 AND idempotency_key=$2)`, u.User.ID, key).Scan(&retired); err != nil {
			return nil, err
		}
		if retired {
			return nil, web.NewProblem(409, "SCORE_REMOVED", "歌曲文件已替换，此成绩已清除")
		}
		var oldDigest string
		err = tx.QueryRow(ctx, `SELECT payload_digest FROM scores WHERE user_id=$1 AND idempotency_key=$2`, u.User.ID, key).Scan(&oldDigest)
		if err == nil {
			if oldDigest != digest {
				// Requests digested before the score was dropped (normalize) differ only by it.
				var same bool
				err = tx.QueryRow(ctx, `SELECT jsonb_strip_nulls(jsonb_build_object('difficultyId',difficulty_id,'good',good,'ok',ok,'bad',bad,'drumroll',drumroll,'max_combo',max_combo,'replay_data',replay_data,'ClearStatus',NULLIF(clear_status,0),'adlib',CASE WHEN adlib='{0,0}' THEN NULL ELSE to_jsonb(adlib) END,'mines',NULLIF(mines,0)))=$3::jsonb FROM scores WHERE user_id=$1 AND idempotency_key=$2`, u.User.ID, key, string(payload)).Scan(&same)
				if err != nil {
					return nil, err
				}
				if !same {
					return nil, web.NewProblem(409, "IDEMPOTENCY_CONFLICT", "此请求标识已用于不同成绩")
				}
			}
			result, err := readScore(tx.QueryRow(ctx, scoreSelect+` WHERE sc.user_id=$1 AND sc.idempotency_key=$2`, u.User.ID, key))
			if err != nil {
				return nil, err
			}
			// The score kept the first time may have come without its match (a game that did not
			// know yet that the site takes one): the retry says it. A match once kept stays.
			if match != nil && !result.TwoPlayer {
				if err = s.linkMatch(ctx, tx, &result, match); err != nil {
					return nil, err
				}
				if err = tx.Commit(ctx); err != nil {
					return nil, err
				}
			}
			return &submitGameScoreOutput{http.StatusOK, result}, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
	}
	if !found {
		return nil, web.NewProblem(404, "DIFFICULTY_NOT_FOUND", "谱面块不存在")
	}
	if !published {
		return nil, web.NewProblem(404, "CHART_NOT_FOUND", "歌曲不存在或已下架")
	}
	// The site works the score out by the block's scoring; a block TJAParser cannot score (its
	// file no longer reads) takes no new scores.
	if !scorable {
		return nil, web.NewProblem(422, "DIFFICULTY_NOT_SCORABLE", "这个谱面块无法计分，请重新上传谱面")
	}
	// score and score_rank are worked out by the trigger scores_shinuchi.
	result, err := readScore(tx.QueryRow(ctx, `WITH sc AS (INSERT INTO scores
	 (id,user_id,difficulty_id,good,ok,bad,drumroll,max_combo,idempotency_key,payload_digest,replay_data,clear_status,adlib,mines)
	 VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10,$11,$12,$13,$14) RETURNING *)
	 SELECT `+scoreColumns+` FROM sc JOIN chart_difficulties d ON d.id=sc.difficulty_id`,
		web.NewID(), u.User.ID, input.DifficultyID, *input.Good, *input.OK, *input.Bad, *input.Drumroll, *input.MaxCombo, key, digest, input.ReplayData, input.ClearStatus, input.adLibValue(), input.Mines))
	if err != nil {
		return nil, err
	}
	if match != nil {
		if err = s.linkMatch(ctx, tx, &result, match); err != nil {
			return nil, err
		}
	}
	// A 段位 attempt of a game that uploads its songs' scores on their own comes between them:
	// one that is still missing a score looks again now (dan_attempt_scores reaches half a
	// minute past the attempt).
	if _, err = tx.Exec(ctx, `UPDATE dan_attempts a SET songs_played=dan_attempt_scores(a.id)
	 WHERE a.user_id=$1 AND a.submitted_at>now()-interval '30 seconds' AND array_position(a.songs_played,NULL) IS NOT NULL`, u.User.ID); err != nil {
		return nil, err
	}
	s.rulesAfterScore(ctx, tx, u.User.ID, result)
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return &submitGameScoreOutput{http.StatusCreated, result}, nil
}

type submitGameScoreInput struct {
	Key  string `header:"Idempotency-Key" pattern:"^[a-zA-Z0-9-]{16,80}$" doc:"The game's own name for this play, kept per player. 16–80 letters, digits or hyphens."`
	Body gameScoreSubmission
}

// Resolve refuses a key that is not one with its own code.
func (in *submitGameScoreInput) Resolve(huma.Context) []error {
	if in.Key != "" && !keyPattern.MatchString(in.Key) {
		return []error{web.NewProblem(400, "IDEMPOTENCY_KEY_INVALID", "成绩请求标识需要 16–80 位字母、数字或短横线")}
	}
	return nil
}

type submitGameScoreOutput struct {
	Status int
	Body   Score
}

func init() {
	operations.Describe(Score{}, "One play of a chart block.")
	operations.Describe(UserScore{}, "One row of a player's score list.")
	operations.Describe(LeaderboardEntry{}, "A leaderboard row, a play with its player and place.")
	operations.Describe(ScoreChart{}, "What a play's page says of its song.")
	operations.Describe(ReplayListing{}, "One recorded play on the public replay list.")
}

// scoreOperations declares what is read of plays.
func (s *Server) scoreOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listUserScores",
		Method:      http.MethodGet,
		Path:        "/users/{id}/scores",
		Tags:        []string{"Scores"},
		Summary:     "List a player's scores in this source",
		Description: "Anyone may call it. The player's plays on published charts of this source, 50 rows a page. `view=best` gives one row per chart block: the highest score among the plays of the song's current files (or of replaced files while the block has none of the current ones), with the best clear status of those plays and their count. `view=all` gives every play.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the player's scores."},
			"400": operations.Problem("`QUERY_INVALID` unknown `view`, `sort` or `course`, or a bad `difficultyId` or `page`"),
			"404": operations.Problem("`USER_NOT_FOUND` the ID does not have the form of a player ID"),
		},
	}, s.userScores)
	operations.Register(api, huma.Operation{
		OperationID: "getChartLeaderboard",
		Method:      http.MethodGet,
		Path:        "/charts/{id}/leaderboard",
		Tags:        []string{"Scores"},
		Summary:     "Get a chart block's leaderboard",
		Description: "Anyone may call it. Each block (course and side) of a published chart ranks on its own: every player appears once with their best play on the song's current files, 20 rows a page. Without `difficultyId` the hardest block is ranked (Oni, then Edit, Hard, Normal, Easy; within a course single, then p1, p2). Equal scores share a rank.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of the block's leaderboard."},
			"400": operations.Problem("`QUERY_INVALID` `difficultyId` is not a positive integer, or a bad `page`"),
			"404": operations.Problem("`CHART_NOT_FOUND`, `DIFFICULTY_NOT_FOUND` the chart has no such block"),
		},
	}, s.leaderboard)
	operations.Register(api, huma.Operation{
		OperationID: "getScore",
		Method:      http.MethodGet,
		Path:        "/scores/{id}",
		Tags:        []string{"Scores"},
		Summary:     "Get one play and its standing",
		Description: "Anyone may call it. A play on a published chart with its player, the song, the play options of its recording and its place on the block's leaderboard (plays of the song's current files, each player's best).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The play and where it stands."},
			"404": operations.Problem("`SCORE_NOT_FOUND` no such play, or its chart is not published"),
		},
	}, s.scoreDetailOf)
	operations.Register(api, huma.Operation{
		OperationID: "listReplays",
		Method:      http.MethodGet,
		Path:        "/replays",
		Tags:        []string{"Replays"},
		Summary:     "List plays that have a recording",
		Description: "Anyone may call it. The plays whose recording is kept, on the current files of published charts, so each can be played back over the chart as it is now; 20 rows a page. `GET /sources/{source}/scores/{id}/replay` gives a row's recording.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of recorded plays."},
			"400": operations.Problem("`QUERY_INVALID` unknown `sort`, `course` or `categoryId`, or a bad `page`"),
		},
	}, s.replayList)
	operations.Register(api, huma.Operation{
		OperationID: "getScoreReplay",
		Method:      http.MethodGet,
		Path:        "/scores/{id}/replay",
		Tags:        []string{"Replays"},
		Summary:     "Get a play's recording",
		Description: "Anyone may call it. The play and its input recording. Play the inputs back over `files`, the ones the play was made on, which are kept for as long as it is, and not over the chart's current ones: once the play is no longer of the latest files (`score.isLatest`), those play differently. Where `files` is null the recording cannot be played back.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The play, its player and the recording."},
			"404": operations.Problem("`REPLAY_NOT_FOUND` no such play, no recording kept for it, or its chart is not published"),
		},
	}, s.scoreReplay)
}
