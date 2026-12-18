// Package tja is the upload gate both chart sites share: it checks a TJA's headers and
// structure (the repository's contracts/validation.json holds the cases, which the website
// runs too), then reads its blocks through TJAParser as the game does. It accepts what
// official charts contain: single and double blocks in one file, scoring headers, and
// repeated or unknown headers.
package tja

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
	"ourtaiko.dev/net/internal/kit/audio"
	"ourtaiko.dev/net/internal/kit/charthash"
	"ourtaiko.dev/net/internal/kit/constants"
	"ourtaiko.dev/net/internal/kit/video"
)

const Version = "tja-v13"

// ScoringVersion is the scoring rule TJAParser's scoring is read under
// (chart_difficulties.scoring_version): 1 is ShinuchiScoring of v0.17.0; 2 that of v0.22.0, where
// a balloon counts at most the hits a drumroll of its length reserves. A newer rule bumps it,
// and blocks read under an older one are read again at startup (RunScoringBackfill).
const ScoringVersion = 2
const MaxTJA = 2 * 1024 * 1024
const MaxAudio = 100 * 1024 * 1024

type Issue struct {
	Code     string `json:"code"`
	Message  string `json:"message"`
	Line     int    `json:"line,omitempty"`
	Expected string `json:"expected,omitempty"`
	Actual   string `json:"actual,omitempty"`
}

func (e *Issue) Error() string { return e.Message }
func fail(code, message string, line int) *Issue {
	return &Issue{Code: code, Message: message, Line: line}
}

// Difficulty is one chart block: a slot of course × side, as the arcade machine keeps a
// single, a 1P and a 2P chart per course. Side follows the block's #START: plain is
// "single", #START P1 "p1", #START P2 "p2". Branching reports a #BRANCHSTART inside the
// block, so song select can mark branch charts before the TJA is downloaded.
type Difficulty struct {
	// ID is the chart_difficulties row; zero for a file not yet stored.
	ID        int64  `json:"id,omitempty" doc:"The block's ID, which scores and leaderboards refer to. Left out for a file not yet stored (a replacement preview)."`
	Course    string "json:\"course\" enum:\"Easy,Normal,Hard,Oni,Edit\" doc:\"The course; `Edit` is ura.\""
	Side      string "json:\"side\" enum:\"single,p1,p2\" doc:\"`single` for a plain `#START`, `p1` / `p2` for `#START P1` / `#START P2`.\""
	Level     int    `json:"level" doc:"Star level."`
	Maker     string `json:"maker" doc:"The block's chart maker (NOTESDESIGNER, else the TJA's MAKER, or as typed on the website); may be empty."`
	Branching bool   "json:\"branching\" doc:\"Whether the block has branches (`#BRANCHSTART`).\""
	// Hash is the block's content hash from TJAParser ("v1:" + 64 hex): what the block plays
	// as, whatever its headers say. Scores and 段位 songs follow it (chart_difficulties.content_hash).
	Hash string "json:\"chartHash,omitempty\" doc:\"The block's content hash, `v1:` followed by 64 hex digits: what the block plays as, whatever its headers say. Scores follow it. Left out when not computed.\""
	// HashWithoutOffset is the hash the block would have were its OFFSET 0, and OffsetUS that
	// OFFSET in microseconds (chart_difficulties.hash_without_offset, offset_us): a slot whose
	// new content has the same HashWithoutOffset only moved against the audio, and keeps its
	// scores. Empty and nil from a tool that does not say.
	HashWithoutOffset string `json:"-"`
	OffsetUS          *int64 `json:"-"`
	// Routes are the raw values of the difficulty constants (定数) TJAParser's notes give, by
	// route (difficulty_constants); nil when the tool reported no notes.
	Routes constants.Routes `json:"-"`
	// Scoring is the block's 真打 scoring TJAParser gives (chart_difficulties.good_points…);
	// nil from a tool that does not say.
	Scoring *charthash.Scoring `json:"-"`
	// Constants are the block's published constants by route, in a chart's detail only.
	Constants []constants.Shown "json:\"constants,omitempty\" doc:\"The block's published difficulty constants, one entry per rated route (the one `unbranched`, or `normal`, `expert`, `master` in that order). In a single chart's answer, and in list items with `with=constants`; left out when the block is not rated yet.\""
	Line      int               `json:"-"`
}

// Metadata is what a site stores from a TJA. Maker is the MAKER header: the credit of every
// block without its own NOTESDESIGNERn.
type Metadata struct {
	Title                string            `json:"title" doc:"The song's title as the site shows it (from the TJA's TITLE, editable afterwards)."`
	Subtitle             string            `json:"subtitle"`
	TitleTranslations    map[string]string "json:\"titleTranslations\" doc:\"The title in other languages, by locale (`en`, `ja`, `zh`, `ko`); empty when there are none.\""
	SubtitleTranslations map[string]string "json:\"subtitleTranslations\" doc:\"The subtitle in other languages, by locale (`en`, `ja`, `zh`, `ko`).\""
	Maker                string            "json:\"maker\" doc:\"The distinct makers of the chart's blocks in block order, joined with ` | `; empty when no block names one.\""
	BPM                  float64           `json:"bpm" doc:"The song's BPM; 0 for unknown (a song without files)."`
	Offset               float64           `json:"offset" doc:"The TJA's OFFSET in seconds."`
	DemoStart            float64           `json:"demoStart" doc:"Start of the preview range in seconds, within the audio."`
	Wave                 string            "json:\"wave\" doc:\"The name the stored TJA's WAVE gives the audio, `<audioHash>.<extension>`; empty for a song without files.\""
	// Movie is the BGMOVIE file name as declared; empty when the chart has none.
	Movie        string       `json:"-"`
	MovieOffset  float64      `json:"movieOffset" doc:"MOVIEOFFSET in seconds."`
	Difficulties []Difficulty `json:"difficulties" doc:"The chart's blocks, Easy to Edit, each course as single, p1, p2. Empty for a song without files."`
	// ScenePreset is the stage preset the chart names (SCENEPRESET), as TJAParser reads it:
	// empty when it names none or a name ScenePresetName does not take, nil when the tool
	// does not report it.
	ScenePreset *string `json:"-"`
	// PreImage is the cover picture the chart names (PREIMAGE), as TJAParser reads it: as
	// written, empty when it names none, nil when the tool does not report it.
	PreImage *string `json:"-"`
	// BgImage is the background picture the chart names (BGIMAGE), the same way.
	BgImage *string `json:"-"`
}

func SafeFilename(s string) bool {
	if s == "" || s == "." || s == ".." || len(s) > 240 || strings.TrimSpace(s) != s {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) || strings.ContainsRune(`/\:"<>|?*`, r) {
			return false
		}
	}
	return true
}

var number = regexp.MustCompile(`^[+-]?(?:[0-9]+(?:\.[0-9]*)?|\.[0-9]+)$`)
var localizedFields = map[string]string{"TITLEEN": "en", "SUBTITLEEN": "en", "TITLEJA": "ja", "TITLEZH": "zh", "TITLEKO": "ko", "SUBTITLEJA": "ja", "SUBTITLEZH": "zh", "SUBTITLEKO": "ko"}
var courses = map[string]string{"0": "Easy", "1": "Normal", "2": "Hard", "3": "Oni", "4": "Edit", "easy": "Easy", "normal": "Normal", "hard": "Hard", "oni": "Oni", "edit": "Edit", "ura": "Edit"}
var courseNames = [...]string{"Easy", "Normal", "Hard", "Oni", "Edit"}

func numeric(s string) (float64, bool) {
	n, e := strconv.ParseFloat(s, 64)
	return n, e == nil && number.MatchString(s) && !math.IsNaN(n) && !math.IsInf(n, 0)
}

// NormalizeUTF8 checks that a TJA is UTF-8 and returns it without a BOM. The sites take
// UTF-8 only: the browser converts other encodings before it uploads a file.
func NormalizeUTF8(data []byte) ([]byte, *Issue) {
	if len(data) == 0 || len(data) > MaxTJA {
		return nil, fail("FILE_SIZE_INVALID", "TJA 不能为空且不能超过 2 MiB", 0)
	}
	if !utf8.Valid(data) {
		return nil, fail("TJA_ENCODING_INVALID", "TJA 不是有效 UTF-8，请转存为 UTF-8 后重新上传", 0)
	}
	if bytes.Contains(data, []byte("\uFFFD")) || bytes.IndexByte(data, 0) >= 0 {
		return nil, fail("TJA_ENCODING_INVALID", "文本包含无法识别或损坏的字符", 0)
	}
	data = bytes.TrimPrefix(data, []byte("\uFEFF"))
	if len(data) == 0 {
		return nil, fail("FILE_SIZE_INVALID", "TJA 不能为空且不能超过 2 MiB", 0)
	}
	return data, nil
}

// Inspector is the TJAParser tool that reads chart bodies: the game's own parser, built into
// the image at the tag the game references. The header checks in scan are the upload gate; the
// blocks, their hashes, the titles as the game reads them and the notes of the difficulty
// constants come from here. InspectDir holds the file it reads (the staging directory in
// production).
var Inspector charthash.Inspector = charthash.CLI{Bin: os.Getenv("TJAPARSER_BIN")}
var InspectDir = os.TempDir()

// Available reports whether the tool can be run, for tests that need it.
func Available() bool {
	cli, ok := Inspector.(charthash.CLI)
	if !ok {
		return Inspector != nil
	}
	bin := cli.Bin
	if bin == "" {
		bin = "tjaparser"
	}
	_, err := exec.LookPath(bin)
	return err == nil
}

// Parse validates an upload and reads it as the game does. audioName, when not empty, must be
// the file the WAVE header names (empty when a replacement keeps the stored audio). The header
// and structure checks of scan come first; the blocks as the game lists them, their content
// hashes, the titles by locale (origin + en/ja/ko/zh/zh_tw), each block's maker
// (NOTESDESIGNERn, else MAKER) and the raw difficulty constants then come from TJAParser. A
// block the game cannot play is refused.
func Parse(data []byte, audioName string) (Metadata, *Issue) {
	data, issue := NormalizeUTF8(data)
	if issue != nil {
		return Metadata{Difficulties: []Difficulty{}, TitleTranslations: map[string]string{}, SubtitleTranslations: map[string]string{}}, issue
	}
	m, issue := scan(data, audioName)
	if issue != nil {
		return m, issue
	}
	result, err := charthash.InspectBytes(context.Background(), Inspector, InspectDir, data)
	var unreadable *charthash.Unreadable
	if errors.As(err, &unreadable) {
		return m, fail("TJA_STRUCTURE_INVALID", "游戏无法读取这个谱面文件："+unreadable.Message, issueLine(unreadable.Message))
	}
	if err != nil {
		return m, fail("TJA_PARSER_UNAVAILABLE", "谱面解析服务暂时不可用，请稍后重试", 0)
	}
	if len(result.Blocks) != len(m.Difficulties) {
		return m, fail("TJA_STRUCTURE_INVALID", fmt.Sprintf("谱面块数量不一致（校验 %d，解析 %d）", len(m.Difficulties), len(result.Blocks)), 0)
	}
	for i := range m.Difficulties {
		d, b := &m.Difficulties[i], result.Blocks[i]
		if d.Course != b.Name || d.Side != b.Side {
			return m, fail("TJA_STRUCTURE_INVALID", fmt.Sprintf("第 %d 个谱面块不一致（校验 %s/%s，解析 %s/%s）", i+1, d.Course, d.Side, b.Name, b.Side), b.Line)
		}
		if b.Error != "" {
			return m, fail("TJA_CHART_UNPLAYABLE", fmt.Sprintf("%s/%s 游戏无法播放：%s", b.Name, b.Side, b.Error), b.Line)
		}
		if b.Hash == "" {
			return m, fail("TJA_PARSER_UNAVAILABLE", "谱面解析服务没有给出内容哈希", b.Line)
		}
		d.Hash, d.Line = b.Hash, b.Line
		if hash, us, ok := b.OffsetMicroseconds(); ok {
			d.HashWithoutOffset, d.OffsetUS = hash, &us
		}
		d.Routes = constants.OfRoutes(b.Notes)
		d.Scoring = b.Scoring
		if b.Maker != "" {
			d.Maker = b.Maker
		}
	}
	m.ScenePreset = ScenePresetName(result.ScenePreset)
	m.PreImage = result.PreImage
	m.BgImage = result.BgImage
	m.TitleTranslations = result.Titles
	m.SubtitleTranslations = result.Subtitles
	if title, ok := result.Titles["origin"]; ok {
		m.Title = title
	}
	if subtitle, ok := result.Subtitles["origin"]; ok {
		m.Subtitle = subtitle
	}
	return m, nil
}

var lineInMessage = regexp.MustCompile(`\(lines? (\d+)`)

func issueLine(message string) int {
	if match := lineInMessage.FindStringSubmatch(message); match != nil {
		n, _ := strconv.Atoi(match[1])
		return n
	}
	return 0
}

// scan is the header and structure gate over BOM-free UTF-8 text. Header names are read in any
// case. A song header may repeat, and as in the game its last declaration counts, even one
// after the charts; WAVE, BGMOVIE and MOVIEOFFSET, which the servers rewrite or read back,
// must be declared once before the first #START.
func scan(data []byte, audioName string) (Metadata, *Issue) {
	m := Metadata{Difficulties: []Difficulty{}, TitleTranslations: map[string]string{}, SubtitleTranslations: map[string]string{}}
	waveLine := 0
	started, inBlock, hasNotes := false, false, false
	course, level := "Oni", 0
	style := "Single"
	// NOTESDESIGNER0–4 credit one course each; MAKER credits every other block.
	designers := map[string]string{}
	seen := map[string]bool{}
	seenSlots := map[string]int{}
	for i, raw := range strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n") {
		line := i + 1
		if len(raw) > 65536 {
			return m, fail("TJA_STRUCTURE_INVALID", "单行内容超过 64 KiB", line)
		}
		s := strings.TrimSpace(strings.SplitN(raw, "//", 2)[0])
		if s == "" {
			continue
		}
		if strings.HasPrefix(s, "#NEXTSONG") {
			return m, fail("TJA_COURSE_UNSUPPORTED", "不支持段位（Dan）等多曲谱面", line)
		}
		if strings.HasPrefix(s, "#START") {
			player := strings.TrimSpace(strings.TrimPrefix(s, "#START"))
			if (player != "" && player != "P1" && player != "P2") || inBlock || level == 0 {
				return m, fail("TJA_STRUCTURE_INVALID", "每个谱面需要 LEVEL:1–10 和独立的 #START / #END", line)
			}
			started, inBlock, hasNotes = true, true, false
			side := "single"
			if player != "" {
				side = strings.ToLower(player)
			} else if style == "Double" {
				return m, fail("TJA_PLAYER_REQUIRED", "双人谱面必须使用 #START P1 或 #START P2", line)
			}
			slot := course + " " + side
			if first, exists := seenSlots[slot]; exists {
				return m, fail("TJA_DIFFICULTY_DUPLICATE", fmt.Sprintf("%s 难度重复，第 %d 行已声明", slot, first), line)
			}
			seenSlots[slot] = line
			m.Difficulties = append(m.Difficulties, Difficulty{Course: course, Side: side, Level: level})
			continue
		}
		if inBlock && len(s) >= 12 && strings.EqualFold(s[:12], "#BRANCHSTART") {
			m.Difficulties[len(m.Difficulties)-1].Branching = true
			continue
		}
		if s == "#END" {
			if !inBlock || !hasNotes {
				return m, fail("TJA_STRUCTURE_INVALID", "谱面块为空或 #END 没有对应的 #START", line)
			}
			inBlock = false
			continue
		}
		key, value, ok := strings.Cut(s, ":")
		if !ok || strings.HasPrefix(s, "#") {
			if inBlock && !strings.HasPrefix(s, "#") && strings.ContainsAny(s, "0123456789") {
				hasNotes = true
			}
			continue
		}
		written := strings.TrimSpace(key)
		key = strings.ToUpper(written)
		value = strings.TrimSpace(value)
		if len(value) > 500 && !strings.HasPrefix(key, "BALLOON") {
			return m, fail("TJA_STRUCTURE_INVALID", "元数据字段过长", line)
		}
		if locale, ok := localizedFields[key]; ok {
			if strings.HasPrefix(key, "SUBTITLE") {
				m.SubtitleTranslations[locale] = value
			} else {
				m.TitleTranslations[locale] = value
			}
			continue
		}
		switch key {
		case "STYLE":
			if inBlock {
				return m, fail("TJA_STRUCTURE_INVALID", "STYLE 必须位于谱面块之外", line)
			}
			// As OpenTaiko reads it: 1 or Single is one player, 2 or Double (Couple) two.
			switch strings.ToLower(value) {
			case "single", "0", "1":
				style = "Single"
			case "double", "duet", "couple", "2":
				style = "Double"
			default:
				return m, fail("TJA_STRUCTURE_INVALID", "STYLE 需要 Single / Double（或 1 / 2）", line)
			}
		case "WAVE":
			if started {
				return m, fail("TJA_WAVE_SCOPE_INVALID", "WAVE 必须位于第一个 #START 之前", line)
			}
			if seen[key] {
				return m, fail("TJA_WAVE_DUPLICATE", "只能声明一次 WAVE", line)
			}
			seen[key] = true
			waveLine = line
			m.Wave = value
		case "BGMOVIE", "MOVIEOFFSET":
			if written != key || started || seen[key] {
				return m, fail("TJA_MOVIE_INVALID", "请使用大写 "+key+":，位于第一个 #START 之前且只声明一次", line)
			}
			seen[key] = true
			if key == "BGMOVIE" {
				if value != "" && (!SafeFilename(value) || !video.ValidExtension(value)) {
					return m, fail("TJA_MOVIE_PATH_INVALID", "BGMOVIE 必须为不带路径、引号的 .mp4、.webm 或 .mov 文件名", line)
				}
				m.Movie = value
			} else if value != "" {
				n, valid := numeric(value)
				if !valid || math.Abs(n) > video.MaxDuration {
					return m, fail("TJA_MOVIE_OFFSET_INVALID", "MOVIEOFFSET 必须为秒数，绝对值不超过 1200", line)
				}
				m.MovieOffset = n
			}
		case "COURSE":
			normalized := strings.ToLower(value)
			if normalized == "tower" || normalized == "dan" || normalized == "5" || normalized == "6" {
				return m, fail("TJA_COURSE_UNSUPPORTED", "不支持塔（Tower）或段位（Dan）谱面，请移除这些谱面块后重新上传", line)
			}
			c, ok := courses[normalized]
			if !ok || inBlock {
				return m, fail("TJA_STRUCTURE_INVALID", "难度需要 Easy / Normal / Hard / Oni / Edit（或 0–4）", line)
			}
			// STYLE belongs to the course header. A new course defaults to Single.
			course, level, style = c, 0, "Single"
		case "LEVEL":
			n, e := strconv.Atoi(value)
			if e != nil || n < 1 || n > 10 || inBlock {
				return m, fail("TJA_STRUCTURE_INVALID", "LEVEL 必须是 1–10 的整数", line)
			}
			level = n
		case "NOTESDESIGNER0", "NOTESDESIGNER1", "NOTESDESIGNER2", "NOTESDESIGNER3", "NOTESDESIGNER4":
			designers[courseNames[key[len(key)-1]-'0']] = value
		case "TITLE", "SUBTITLE", "MAKER", "BPM", "OFFSET", "DEMOSTART":
			switch key {
			case "TITLE":
				m.Title = value
			case "SUBTITLE":
				m.Subtitle = value
			case "MAKER":
				m.Maker = value
			default:
				n, valid := numeric(value)
				if !valid {
					return m, fail("TJA_STRUCTURE_INVALID", key+" 必须为有限数字", line)
				}
				switch key {
				case "BPM":
					m.BPM = n
				case "OFFSET":
					m.Offset = n
				case "DEMOSTART":
					m.DemoStart = n
				}
			}
		}
	}
	if m.Wave == "" {
		return m, fail("TJA_WAVE_MISSING", "TJA 缺少非空的 WAVE 音频引用", waveLine)
	}
	if !SafeFilename(m.Wave) || audio.MediaType(m.Wave) == "" {
		return m, fail("TJA_WAVE_PATH_INVALID", "WAVE 必须为不带路径、引号的 .ogg 或 .mp3 文件名", waveLine)
	}
	if audioName != "" {
		if !SafeFilename(audioName) {
			return m, fail("UPLOAD_FILENAME_INVALID", "上传文件名不能包含路径或特殊字符", 0)
		}
		if norm.NFC.String(m.Wave) != norm.NFC.String(audioName) {
			return m, &Issue{Code: "TJA_AUDIO_MISMATCH", Message: fmt.Sprintf("第 %d 行引用了「%s」，但你选择的是「%s」。请选择对应文件，或修改 TJA 的 WAVE 后重新选择。", waveLine, m.Wave, audioName), Line: waveLine, Expected: m.Wave, Actual: audioName}
		}
	}
	if m.Title == "" || m.BPM <= 0 || inBlock || len(m.Difficulties) == 0 {
		return m, fail("TJA_STRUCTURE_INVALID", "需要 TITLE、正数 BPM 和完整谱面块", 0)
	}
	// Five courses on three sides (single, 1P, 2P).
	if len(m.Difficulties) > 15 {
		return m, fail("TJA_STRUCTURE_INVALID", "谱面块数量超过上限", 0)
	}
	for i := range m.Difficulties {
		m.Difficulties[i].Maker = m.Maker
		if name := designers[m.Difficulties[i].Course]; name != "" {
			m.Difficulties[i].Maker = name
		}
	}
	return m, nil
}

// header returns the byte range of the named header line before the first #START, excluding
// its line ending, and the declared value. The name is matched in any case.
func header(data []byte, name string) (start, end int, value string, ok bool) {
	for pos := 0; pos <= len(data); {
		stop := len(data)
		if i := bytes.IndexByte(data[pos:], '\n'); i >= 0 {
			stop = pos + i
		}
		raw := strings.TrimSuffix(string(data[pos:stop]), "\r")
		s := strings.TrimSpace(strings.SplitN(raw, "//", 2)[0])
		if strings.HasPrefix(s, "#START") {
			break
		}
		if key, v, found := strings.Cut(s, ":"); found && strings.ToUpper(strings.TrimSpace(key)) == name {
			return pos, pos + len(raw), strings.TrimSpace(v), true
		}
		pos = stop + 1
	}
	return 0, 0, "", false
}

// WaveName returns the audio file name declared by a stored UTF-8 TJA.
func WaveName(data []byte) string {
	_, _, value, _ := header(data, "WAVE")
	return value
}

// MovieName returns the background movie file name declared by a stored TJA.
func MovieName(data []byte) string {
	_, _, value, _ := header(data, "BGMOVIE")
	return value
}

// SetWave points the WAVE header at name, leaving every other byte unchanged. Stored charts
// reference their audio by its content-addressed file name.
func SetWave(data []byte, name string) ([]byte, bool) { return setHeader(data, "WAVE", name) }

// SetMovie points the BGMOVIE header at the stored movie in the same way.
func SetMovie(data []byte, name string) ([]byte, bool) { return setHeader(data, "BGMOVIE", name) }

// SetMovieHeaders sets BGMOVIE to name and MOVIEOFFSET to offset in a stored TJA's song
// header, leaving every other line unchanged; a site changing a chart's movie or offset on its
// own rewrites both, which players read from the TJA. A header the file lacks is added after
// WAVE, a missing MOVIEOFFSET only when offset is not 0. The chart blocks, and so their
// hashes, are kept. It fails on a file without WAVE before the first #START.
func SetMovieHeaders(data []byte, name string, offset float64) ([]byte, bool) {
	values := map[string]string{"BGMOVIE": name, "MOVIEOFFSET": strconv.FormatFloat(offset, 'f', -1, 64)}
	lines := strings.Split(string(data), "\n")
	wave, newline := -1, "\n"
	for i, raw := range lines {
		line, cr := strings.CutSuffix(raw, "\r")
		s := strings.TrimSpace(strings.SplitN(line, "//", 2)[0])
		if strings.HasPrefix(s, "#START") {
			break
		}
		key, _, found := strings.Cut(s, ":")
		if !found {
			continue
		}
		// The upload gate takes these two only in capitals, once each.
		key = strings.TrimSpace(key)
		if value, ok := values[key]; ok {
			lines[i] = key + ":" + value
			if cr {
				lines[i] += "\r"
			}
			delete(values, key)
		} else if strings.EqualFold(key, "WAVE") && wave < 0 {
			wave = i
			if cr {
				newline = "\r\n"
			}
		}
	}
	var added []string
	for _, key := range []string{"BGMOVIE", "MOVIEOFFSET"} {
		if value, ok := values[key]; ok && (key == "BGMOVIE" || offset != 0) {
			added = append(added, key+":"+value+strings.TrimSuffix(newline, "\n"))
		}
	}
	if len(added) > 0 {
		if wave < 0 {
			return nil, false
		}
		lines = append(lines[:wave+1], append(added, lines[wave+1:]...)...)
	}
	return []byte(strings.Join(lines, "\n")), true
}

var scenePresetForm = regexp.MustCompile(`^[A-Za-z0-9_]{0,32}$`)

// ValidScenePreset reports whether name can be kept as a stage preset: up to 32 letters,
// digits and underscores, or empty for none. Which presets exist is the game's to know.
func ValidScenePreset(name string) bool { return scenePresetForm.MatchString(name) }

// ScenePresetName is the stage preset a site keeps for what TJAParser read from a chart
// (Inspection.ScenePreset): the name itself, empty for one it does not take, nil for nil.
func ScenePresetName(read *string) *string {
	if read == nil {
		return nil
	}
	name := ""
	if ValidScenePreset(*read) {
		name = *read
	}
	return &name
}

// SongHeader returns a song header (key in capitals, matched in any case) before the first
// #START as written; with several declarations, the last, as the game reads them. It reads
// back what SetSongHeader wrote; what a chart declares comes from TJAParser (Parse).
func SongHeader(data []byte, key string) string {
	value := ""
	for _, raw := range strings.Split(string(data), "\n") {
		s := strings.TrimSpace(strings.SplitN(strings.TrimSuffix(raw, "\r"), "//", 2)[0])
		if strings.HasPrefix(s, "#START") {
			break
		}
		if k, v, found := strings.Cut(s, ":"); found && strings.EqualFold(strings.TrimSpace(k), key) {
			value = strings.TrimSpace(v)
		}
	}
	return value
}

// HeaderFile is the file name a header value refers to: game folders may give a path relative
// to the TJA, with either slash, while an uploaded file has a bare name.
func HeaderFile(value string) string {
	value = strings.ReplaceAll(strings.Trim(value, `"`), `\`, "/")
	if i := strings.LastIndex(value, "/"); i >= 0 {
		value = value[i+1:]
	}
	return value
}

// SetSongHeader points every declaration of a song header (key in capitals) before the first
// #START at value, written as key in capitals, leaving every other line unchanged. A file
// without the header gets one after WAVE when value is not empty; an empty value clears the
// declared one. It fails when the header must be added to a file without a song WAVE.
func SetSongHeader(data []byte, key, value string) ([]byte, bool) {
	lines := strings.Split(string(data), "\n")
	wave, newline, found := -1, "\n", false
	for i, raw := range lines {
		line, cr := strings.CutSuffix(raw, "\r")
		s := strings.TrimSpace(strings.SplitN(line, "//", 2)[0])
		if strings.HasPrefix(s, "#START") {
			break
		}
		k, _, ok := strings.Cut(s, ":")
		if !ok {
			continue
		}
		k = strings.TrimSpace(k)
		if strings.EqualFold(k, key) {
			lines[i] = key + ":" + value
			if cr {
				lines[i] += "\r"
			}
			found = true
		} else if strings.EqualFold(k, "WAVE") && wave < 0 {
			wave = i
			if cr {
				newline = "\r\n"
			}
		}
	}
	if !found && value != "" {
		if wave < 0 {
			return nil, false
		}
		added := key + ":" + value + strings.TrimSuffix(newline, "\n")
		lines = append(lines[:wave+1], append([]string{added}, lines[wave+1:]...)...)
	}
	return []byte(strings.Join(lines, "\n")), true
}

func setHeader(data []byte, key, value string) ([]byte, bool) {
	start, end, _, ok := header(data, key)
	if !ok {
		return nil, false
	}
	out := make([]byte, 0, len(data)+len(value))
	out = append(out, data[:start]...)
	out = append(out, key+":"+value...)
	return append(out, data[end:]...), true
}
