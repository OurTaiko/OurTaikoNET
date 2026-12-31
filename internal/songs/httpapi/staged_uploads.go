package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"ourtaiko.dev/net/internal/kit/tja"
	"ourtaiko.dev/net/internal/kit/video"
	"ourtaiko.dev/net/internal/web"
)

// A chart's files are sent side by side, each in a request of its own (POST /api/uploads), and
// the chart is then submitted naming them (stagedFiles, receiveSubmission); there is no other way
// to send them. A staged file is checked for its name and size (receiveFile); what it is for is
// judged only when it is submitted.
//
// Each player's staged files are kept in a folder of their own under the store's
// uploads-staged: one entry per file, holding the file and its meta.json. A submission that
// is accepted uses its entries up (acceptUpload); one that is refused leaves them, so a
// corrected submission can name them again. Entries left over expire after stagedUploadTTL,
// and a player has at most maxStagedUploads, counting those still arriving: a new one past
// that pushes out the player's oldest.
const (
	stagedUploadsDir = "uploads-staged"
	stagedUploadTTL  = 2 * time.Hour
	maxStagedUploads = 10
	stagedMetaFile   = "meta.json"
	stagedDataFile   = "file"
	// An entry is written under this prefix and renamed when complete.
	stagedPartial = ".partial-"
)

var stagedIDPattern = regexp.MustCompile(`^[0-9a-f]{32}$`)

type stagedMeta struct {
	Field  string `json:"field"`
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

func (s *Server) stagedRoot() string { return filepath.Join(s.Config.Storage, stagedUploadsDir) }

// The folder is named by a digest of the player's ID, which then never has to be a safe
// path itself.
func (s *Server) stagedUserDir(user string) string {
	return filepath.Join(s.stagedRoot(), web.Hash(user))
}

// stager requires someone who may have a submission to make: whoever may add charts (uploader),
// and on the official source an owner of any chart too, who may replace its files. Which chart
// they may submit to is judged when they do.
func (s *Server) stager(w http.ResponseWriter, r *http.Request) (session, bool) {
	u, ok := s.required(w, r, true)
	if !ok || !s.source().Official || u.User.IsAdmin {
		return u, ok
	}
	var owns bool
	if e := s.DB.QueryRow(r.Context(), `SELECT EXISTS(SELECT 1 FROM charts c WHERE c.owner_ids @> ARRAY[$1::text] AND `+liveChart+`)`, u.User.ID).Scan(&owns); e != nil {
		internal(w, e)
		return u, false
	}
	if !owns {
		problem(w, 403, "UPLOAD_FORBIDDEN", "只有管理员和谱面的所有者可以上传文件")
	}
	return u, owns
}

// stageUpload keeps one file of a chart to be submitted: a multipart body with a single
// part, whose field is one of uploadFileFields. The answer (201) gives the ID a submission
// names it by.
func (s *Server) stageUpload(w http.ResponseWriter, r *http.Request) {
	u, ok := s.stager(w, r)
	if !ok {
		return
	}
	id, partial, release, ok := s.reserveStaged(w, u.User.ID)
	if !ok {
		return
	}
	defer release()
	done := false
	defer func() {
		if !done {
			os.RemoveAll(partial)
		}
	}()
	web.IdleBody(w, r)
	// Room for the largest file of any field; receiveFile holds each to its own limit.
	r.Body = http.MaxBytesReader(w, r.Body, max(tja.MaxAudio, video.MaxBytes)+64*1024)
	mr, e := r.MultipartReader()
	if e != nil {
		problem(w, 400, "UPLOAD_FILES_INVALID", "请选择一个文件")
		return
	}
	part, e := mr.NextPart()
	if e == io.EOF {
		problem(w, 400, "UPLOAD_FILES_INVALID", "请选择一个文件")
		return
	}
	if e != nil {
		uploadReadError(w, e)
		return
	}
	field, name, ok := formPart(part)
	if !ok || name == "" || !slices.Contains(uploadFileFields, field) {
		problem(w, 400, "UPLOAD_FILES_INVALID", "上传字段格式错误")
		return
	}
	f, ok := receiveFile(w, part, field, name, filepath.Join(partial, stagedDataFile))
	if !ok {
		return
	}
	part.Close()
	if _, e = mr.NextPart(); e != io.EOF {
		if e == nil {
			problem(w, 400, "UPLOAD_FILES_INVALID", "一次只能暂存一个文件")
		} else {
			uploadReadError(w, e)
		}
		return
	}
	meta := stagedMeta{Field: field, Name: f.name, SHA256: f.sha, Size: f.size}
	data, _ := json.Marshal(meta)
	if e = os.WriteFile(filepath.Join(partial, stagedMetaFile), data, 0600); e != nil {
		internal(w, e)
		return
	}
	if e = os.Rename(partial, filepath.Join(s.stagedUserDir(u.User.ID), id)); e != nil {
		internal(w, e)
		return
	}
	done = true
	web.Respond(w, 201, map[string]any{"id": id, "field": meta.Field, "name": meta.Name, "size": meta.Size, "sha256": meta.SHA256})
}

// reserveStaged takes a place among the player's staged files for one arriving, pushing out
// their oldest when they have maxStagedUploads; it is refused only while that many are still
// arriving. The new entry is to be written in partial (made here, so a sweep never takes the
// folder from under it) and renamed to id; release gives the place back once the request
// ends. It reports false after answering.
func (s *Server) reserveStaged(w http.ResponseWriter, user string) (id, partial string, release func(), ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if now.Sub(s.stagedSwept) >= stagedUploadTTL/12 {
		s.stagedSwept = now
		s.sweepStaged(now)
	}
	if s.staging[user] >= maxStagedUploads {
		problem(w, 429, "STAGED_UPLOADS_FULL", "同时上传的文件过多，请等待当前上传完成")
		return "", "", nil, false
	}
	entries := s.stagedEntries(user, now)
	for len(entries) > 0 && len(entries)+s.staging[user] >= maxStagedUploads {
		if e := os.RemoveAll(entries[0].path); e != nil {
			internal(w, e)
			return "", "", nil, false
		}
		entries = entries[1:]
	}
	id = web.NewID()
	partial = filepath.Join(s.stagedUserDir(user), stagedPartial+id)
	if e := os.MkdirAll(partial, 0700); e != nil {
		internal(w, e)
		return "", "", nil, false
	}
	s.staging[user]++
	return id, partial, func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.staging[user]--; s.staging[user] == 0 {
			delete(s.staging, user)
		}
	}, true
}

type stagedEntry struct {
	path  string
	since time.Time
}

// stagedEntries lists the player's complete staged files, oldest first, removing those that
// have expired. The caller holds s.mu.
func (s *Server) stagedEntries(user string, now time.Time) []stagedEntry {
	dir := s.stagedUserDir(user)
	names, _ := os.ReadDir(dir)
	var entries []stagedEntry
	for _, n := range names {
		if strings.HasPrefix(n.Name(), ".") {
			continue
		}
		path := filepath.Join(dir, n.Name())
		info, e := os.Stat(filepath.Join(path, stagedMetaFile))
		if e != nil {
			continue
		}
		if now.Sub(info.ModTime()) >= stagedUploadTTL {
			if e = os.RemoveAll(path); e != nil {
				log.Printf("staged upload %s: %v", path, e)
			}
			continue
		}
		entries = append(entries, stagedEntry{path, info.ModTime()})
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].since.Before(entries[j].since) })
	return entries
}

// sweepStaged removes every player's expired entries, and the unfinished ones nothing has
// been written to for as long (a request still arriving writes at least every
// web.UploadIdleTimeout). The caller holds s.mu.
func (s *Server) sweepStaged(now time.Time) {
	users, _ := os.ReadDir(s.stagedRoot())
	for _, u := range users {
		dir := filepath.Join(s.stagedRoot(), u.Name())
		names, _ := os.ReadDir(dir)
		for _, n := range names {
			path := filepath.Join(dir, n.Name())
			latest := time.Time{}
			for _, f := range []string{"", stagedMetaFile, stagedDataFile} {
				if info, e := os.Stat(filepath.Join(path, f)); e == nil && info.ModTime().After(latest) {
					latest = info.ModTime()
				}
			}
			if now.Sub(latest) >= stagedUploadTTL {
				if e := os.RemoveAll(path); e != nil {
					log.Printf("staged upload %s: %v", path, e)
				}
			}
		}
		// Gone once empty; a player staging again makes it anew.
		_ = os.Remove(dir)
	}
}

// claimStagedFiles links the staged files a submission names (raw, the stagedFiles field: a
// JSON object of field to staged ID) into the submission's dir and returns them by field. Each
// must be the player's own, unexpired and staged for that field. It reports false after answering.
func (s *Server) claimStagedFiles(w http.ResponseWriter, user, raw, dir string) (map[string]*stagedFile, bool) {
	var ids map[string]string
	if json.Unmarshal([]byte(raw), &ids) != nil {
		problem(w, 400, "UPLOAD_FILES_INVALID", "上传字段重复或格式错误")
		return nil, false
	}
	for field := range ids {
		if !slices.Contains(uploadFileFields, field) {
			problem(w, 400, "UPLOAD_FILES_INVALID", "包含不支持的上传字段")
			return nil, false
		}
	}
	files := map[string]*stagedFile{}
	now := time.Now()
	for _, field := range uploadFileFields {
		id, named := ids[field]
		if !named {
			continue
		}
		if !stagedIDPattern.MatchString(id) {
			problem(w, 400, "UPLOAD_FILES_INVALID", "上传字段重复或格式错误")
			return nil, false
		}
		entry := filepath.Join(s.stagedUserDir(user), id)
		missing := func() (map[string]*stagedFile, bool) {
			problem(w, 409, "STAGED_FILE_MISSING", "暂存的文件已过期或不存在，请重新上传")
			return nil, false
		}
		info, e := os.Stat(filepath.Join(entry, stagedMetaFile))
		if errors.Is(e, fs.ErrNotExist) || (e == nil && now.Sub(info.ModTime()) >= stagedUploadTTL) {
			return missing()
		}
		if e != nil {
			internal(w, e)
			return nil, false
		}
		data, e := os.ReadFile(filepath.Join(entry, stagedMetaFile))
		var meta stagedMeta
		if e == nil {
			e = json.Unmarshal(data, &meta)
		}
		if errors.Is(e, fs.ErrNotExist) {
			return missing()
		}
		if e != nil {
			internal(w, e)
			return nil, false
		}
		if meta.Field != field {
			problem(w, 400, "UPLOAD_FILES_INVALID", "暂存的文件与上传字段不符")
			return nil, false
		}
		path := filepath.Join(dir, field)
		// A link, not a move: a submission that is refused leaves the entry for the next.
		if e = os.Link(filepath.Join(entry, stagedDataFile), path); errors.Is(e, fs.ErrNotExist) {
			return missing()
		} else if e != nil {
			internal(w, e)
			return nil, false
		}
		files[field] = &stagedFile{name: meta.Name, path: path, sha: meta.SHA256, size: meta.Size, staged: entry}
	}
	return files, true
}

// dropStaged removes the staged entries the given files came from, once a submission has
// taken them.
func dropStaged(files ...*stagedFile) {
	for _, f := range files {
		if f != nil && f.staged != "" {
			if e := os.RemoveAll(f.staged); e != nil {
				log.Printf("staged upload %s: %v", f.staged, e)
			}
		}
	}
}
