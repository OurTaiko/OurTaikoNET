package dans

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"ourtaiko.dev/net/internal/netdb"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

const maxSongs = 3

// rewards.dan names the 段位 a course stands for: 五級 (6) .. 達人 (24). The numbering starts at
// 初級 (0), but the game does not offer 0–5.
const danFirst, danLast = 6, 24

var languages = map[string]bool{"ja": true, "en": true, "zh": true, "zh_tw": true, "ko": true}
var examTypes = map[string]bool{"gauge": true, "good": true, "ok": true, "bad": true, "hits": true, "score": true, "combo": true, "rolls": true}
var chartCourses = map[string]bool{"Easy": true, "Normal": true, "Hard": true, "Oni": true, "Edit": true}
var chartSides = map[string]bool{"single": true, "p1": true, "p2": true}

// Input is what the website sends to create or change a course.
type Input struct {
	Title map[string]string `json:"title"`
	Color int               `json:"color"`
	// Optional: left empty, creation draws one and an update keeps the course's.
	Code    string          `json:"code"`
	Songs   []SongInput     `json:"songs"`
	Exams   json.RawMessage `json:"exams"`
	Rewards json.RawMessage `json:"rewards"`
}

// Schema describes a course from the website as the document does (DanInput).
func (Input) Schema(huma.Registry) *huma.Schema { return operations.Ref("DanInput") }

// SongInput is a song of a course as the website sends it, and as a change request keeps it.
type SongInput struct {
	Source  string `json:"source" enum:"fanmade,official" doc:"The song source the chart is of."`
	ChartID string `json:"chartId" pattern:"^[0-9a-f]{32}$" doc:"A published chart of that source."`
	Course  string `json:"course" enum:"Easy,Normal,Hard,Oni,Edit" doc:"A course the chart has."`
	// The block's side (single, p1, p2): the maker picks one of those the course has.
	Side   string `json:"side" enum:"single,p1,p2" doc:"A side that course has on the chart."`
	Hidden bool   `json:"hidden" required:"false" default:"false" doc:"Keep secret which chart this is."`
}

func validNumber(v json.RawMessage, gauge bool) (int64, bool) {
	n, err := strconv.ParseInt(string(v), 10, 64)
	return n, err == nil && n >= 0 && n <= 1_000_000_000 && (!gauge || n <= 100)
}

// validLine is [red] or [red, gold]; a "less" red line must leave room (above 0).
func validLine(v json.RawMessage, gauge, less bool) bool {
	var line []json.RawMessage
	if json.Unmarshal(v, &line) != nil || len(line) < 1 || len(line) > 2 {
		return false
	}
	for i, n := range line {
		value, ok := validNumber(n, gauge)
		if !ok || (i == 0 && less && value == 0) {
			return false
		}
	}
	return true
}

// cleanExams checks the conditions as the game reads them: a gauge exam over the course,
// at most three others, each line [red] / [red, gold] or one item (or null) per song.
func cleanExams(raw json.RawMessage, songs int) (json.RawMessage, bool) {
	var exams []struct {
		Type  string          `json:"type"`
		Range string          `json:"range"`
		Value json.RawMessage `json:"value"`
	}
	if json.Unmarshal(raw, &exams) != nil || len(exams) == 0 {
		return nil, false
	}
	gauges, others := 0, 0
	for _, exam := range exams {
		gauge := exam.Type == "gauge"
		less := exam.Range == "less"
		if !examTypes[exam.Type] || (exam.Range != "more" && !less) {
			return nil, false
		}
		if gauge {
			gauges++
		} else {
			others++
		}
		var items []json.RawMessage
		if json.Unmarshal(exam.Value, &items) != nil || len(items) == 0 {
			return nil, false
		}
		if items[0][0] == '[' || string(items[0]) == "null" {
			// One per song; the game refuses a per-song gauge.
			if gauge || len(items) != songs {
				return nil, false
			}
			set := 0
			for _, item := range items {
				if string(item) == "null" {
					continue
				}
				if !validLine(item, false, less) {
					return nil, false
				}
				set++
			}
			if set == 0 {
				return nil, false
			}
		} else if !validLine(exam.Value, gauge, less) {
			return nil, false
		}
	}
	if gauges > 1 || others > 3 {
		return nil, false
	}
	clean, _ := json.Marshal(exams)
	return clean, true
}

func cleanRewards(raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{}`), true
	}
	var rewards Rewards
	if json.Unmarshal(raw, &rewards) != nil || (rewards.Dan != nil && (*rewards.Dan < danFirst || *rewards.Dan > danLast)) {
		return nil, false
	}
	clean, _ := json.Marshal(rewards)
	return clean, true
}

// cleanTexts trims a text given by language and drops the empty ones; false when a language is
// not one or a text is longer than limit characters.
func cleanTexts(in map[string]string, limit int) (map[string]string, bool) {
	out := map[string]string{}
	for language, text := range in {
		text = strings.TrimSpace(text)
		if !languages[language] || utf8.RuneCountInString(text) > limit {
			return nil, false
		}
		if text != "" {
			out[language] = text
		}
	}
	return out, true
}

// checkLook validates what a course's maker changes even when it is fixed: its name, colour
// and rewards, and that it has 1–3 songs.
func checkLook(in Input) (map[string]string, json.RawMessage, error) {
	title, ok := cleanTexts(in.Title, 40)
	if !ok {
		return nil, nil, web.NewProblem(422, "DAN_INVALID", "段位名称无效")
	}
	// color 0–6 is the Nijiiro skin's dan box; its 1 is the same wood as 0, so it is not offered.
	if len(title) == 0 || in.Color < 0 || in.Color > 6 || in.Color == 1 || len(in.Songs) == 0 || len(in.Songs) > maxSongs {
		return nil, nil, web.NewProblem(422, "DAN_INVALID", "段位需要名称和 1–3 首歌曲")
	}
	rewards, ok := cleanRewards(in.Rewards)
	if !ok {
		return nil, nil, web.NewProblem(422, "DAN_REWARDS_INVALID", "奖励设置无效")
	}
	return title, rewards, nil
}

// checkSongs validates a course's songs and conditions: 1–3 songs, each a block its chart has
// now, by course and side, and conditions the game reads. The songs are of one source, unless
// the site lets them mix or stored, the course's songs until now, already do.
func (s *Service) checkSongs(ctx context.Context, db querier, in []SongInput, rawExams json.RawMessage, stored []SongInput) (json.RawMessage, error) {
	if len(in) == 0 || len(in) > maxSongs {
		return nil, web.NewProblem(422, "DAN_INVALID", "段位需要名称和 1–3 首歌曲")
	}
	exams, ok := cleanExams(rawExams, len(in))
	if !ok {
		return nil, web.NewProblem(422, "DAN_EXAMS_INVALID", "合格条件无效")
	}
	for _, song := range in {
		if !netdb.IsSource(song.Source) || !chartCourses[song.Course] || !danID.MatchString(song.ChartID) {
			return nil, web.NewProblem(422, "DAN_INVALID", "歌曲或难度无效")
		}
		if !chartSides[song.Side] {
			return nil, web.NewProblem(422, "DAN_SIDE_REQUIRED", "请为每首歌选择要挑战的谱面块（单人／1P／2P）")
		}
		schema := pgx.Identifier{song.Source}.Sanitize()
		var hashed bool
		err := db.QueryRow(ctx, `SELECT d.content_hash IS NOT NULL FROM `+schema+`.charts c JOIN `+schema+`.chart_difficulties d ON d.chart_id=c.id
 WHERE c.id=$1 AND `+netdb.PublishedChart+` AND d.course=$2 AND d.side=$3`, song.ChartID, song.Course, song.Side).Scan(&hashed)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, web.NewProblem(422, "DAN_SONG_NOT_FOUND", "找不到歌曲或该难度的这个谱面块："+song.ChartID)
		}
		if err != nil {
			return nil, err
		}
		if !hashed {
			return nil, web.NewProblem(422, "DAN_SONG_NOT_FOUND", "这个谱面块还没有内容哈希，请稍后再试："+song.ChartID)
		}
	}
	if mixed(in) && !s.MixedSources && !mixed(stored) {
		return nil, web.NewProblem(422, "DAN_SOURCES_MIXED", "一个段位的歌曲暂时只能来自同一个曲源")
	}
	return exams, nil
}

// mixed says whether the songs are of more than one source.
func mixed(songs []SongInput) bool {
	for _, song := range songs {
		if song.Source != songs[0].Source {
			return true
		}
	}
	return false
}

// songsJSON is songs as a request keeps them.
func songsJSON(songs []SongInput) []byte {
	if songs == nil {
		songs = []SongInput{}
	}
	raw, _ := json.Marshal(songs)
	return raw
}

// storedSongs are a course's songs as they are kept.
func storedSongs(ctx context.Context, db querier, course string) ([]SongInput, error) {
	rows, err := db.Query(ctx, `SELECT source,chart_id,course,side,hidden FROM dan_course_songs WHERE course_id=$1 ORDER BY position`, course)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[SongInput])
}

// same says whether songs and exams name the course's songs (by block, in order) and conditions
// as they are kept: what a fixed course must be sent as.
func same(stored []SongInput, storedExams json.RawMessage, songs []SongInput, rawExams json.RawMessage) bool {
	if len(stored) != len(songs) {
		return false
	}
	for i := range stored {
		a, b := stored[i], songs[i]
		a.Hidden, b.Hidden = false, false
		if a != b {
			return false
		}
	}
	exams, ok := cleanExams(rawExams, len(songs))
	if !ok {
		return false
	}
	var a, b any
	return json.Unmarshal(exams, &a) == nil && json.Unmarshal(storedExams, &b) == nil && reflect.DeepEqual(a, b)
}

const codeAlphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789"

var errCodeTaken = web.NewProblem(http.StatusConflict, "DAN_CODE_TAKEN", "这个段位码已被使用")

// claimCode is the code a course is saved with: the one asked for, which must be free, or
// with none asked, current (a course's own) or else a random free one. Every code ever given
// stays taken while its course is deleted (the unique index covers them), so a code reaches
// one course only; a course that changes its code frees the old one, which another course may
// then take: players who kept the old code reach that one.
func claimCode(ctx context.Context, tx pgx.Tx, asked, current string) (string, error) {
	code := strings.ToUpper(strings.TrimSpace(asked))
	if current != "" && (code == "" || code == current) {
		return current, nil
	}
	if code != "" && !danPattern.MatchString(code) {
		return "", web.NewProblem(422, "DAN_CODE_INVALID", "段位码需为 6 位大写字母或数字")
	}
	// A random one is drawn until it is free. Two makers taking the same code at once trip the
	// unique index, which codeFailed answers.
	for {
		chosen := code != ""
		if !chosen {
			code = randomCode()
		}
		var taken bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM dan_courses WHERE code=$1)`, code).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return code, nil
		}
		if chosen {
			return "", errCodeTaken
		}
		code = ""
	}
}

// codeFailed is a failed save of a course: its code taken meanwhile is a conflict.
func codeFailed(err error) error {
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == "dan_courses_code" {
		return errCodeTaken
	}
	return err
}

// randomCode draws six characters evenly from the alphabet.
func randomCode() string {
	var raw [6]byte
	rand.Read(raw[:])
	code := make([]byte, 6)
	for i, b := range raw {
		code[i] = codeAlphabet[int(b)%len(codeAlphabet)]
	}
	return string(code)
}
