package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strconv"
	"strings"

	"ourtaiko.dev/net/internal/web"
)

// songBPM reads the optional BPM of a song without files; empty means
// unknown, stored as 0.
func songBPM(raw string) (float64, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return 0, true
	}
	n, e := strconv.ParseFloat(raw, 64)
	if e != nil || n <= 0 || !validBPM(n) {
		return 0, false
	}
	return n, true
}

// createSong registers a chart that has no TJA and no audio yet: a
// song that is known but whose files are not at hand. It keeps only what the
// uploader says of it: title, subtitle, an optional BPM, the identifiers,
// categories, notes and a cover. Blocks, duration and the files come later
// with PUT /charts/{id}/files. Called by upload once the form is read; the
// category and identifier fields are already validated.
func (s *Server) createSong(w http.ResponseWriter, r *http.Request, u session, key string, fields map[string]string, cf *stagedFile, categoryIDs []string, flags CategoryFlags, nijiiroID *int32, officialID *string, collaborators []string, draft bool) {
	title := strings.TrimSpace(fields["title"])
	subtitle := strings.TrimSpace(fields["subtitle"])
	if title == "" || !validDisplayText(title) || !validDisplayText(subtitle) {
		problem(w, 422, "METADATA_INVALID", "仅登记乐曲时必须填写曲名；曲名和副标题不能超过 500 字节或包含控制字符")
		return
	}
	bpm, ok := songBPM(fields["bpm"])
	if !ok {
		problem(w, 422, "METADATA_INVALID", "BPM 必须为正数，或留空表示未知")
		return
	}
	description := fields["description"]
	var coverData []byte
	if cf != nil {
		source, e := os.ReadFile(cf.path)
		if e != nil {
			internal(w, e)
			return
		}
		if coverData, ok = encodeCover(w, r, cf.name, source); !ok {
			return
		}
	}
	coverSHA := ""
	if coverData != nil {
		coverSHA = web.Hash(string(coverData))
	}
	payload := web.Hash(strings.Join([]string{"song", title, subtitle, fields["bpm"], coverSHA, description, strings.Join(categoryIDs, ","), fields["nijiiroId"], fields["officialId"]}, "\n"))
	// Requests without co-creators keep the digest they always had.
	if len(collaborators) > 0 {
		payload = web.Hash(payload + "\ncollaborators\n" + strings.Join(collaborators, ","))
	}
	// So do requests that publish.
	if draft {
		payload = web.Hash(payload + "\ndraft")
	}

	ctx := context.WithoutCancel(r.Context())
	tx, e := s.DB.Begin(ctx)
	if e != nil {
		internal(w, e)
		return
	}
	defer tx.Rollback(ctx)
	// A retried request returns the chart it already created.
	tag, e := tx.Exec(ctx, `INSERT INTO upload_requests(user_id,idempotency_key,payload_digest) VALUES($1,$2,$3) ON CONFLICT DO NOTHING`, u.User.ID, key, payload)
	if e != nil {
		internal(w, e)
		return
	}
	if tag.RowsAffected() == 0 {
		var recorded string
		var existing *string
		if e = tx.QueryRow(ctx, `SELECT payload_digest,chart_id FROM upload_requests WHERE user_id=$1 AND idempotency_key=$2`, u.User.ID, key).Scan(&recorded, &existing); e != nil {
			internal(w, e)
			return
		}
		if recorded != payload || existing == nil {
			problem(w, 409, "IDEMPOTENCY_CONFLICT", "此上传请求标识已用于其他内容，请刷新页面后重试")
			return
		}
		c, e := s.chart(ctx, *existing)
		if e != nil {
			internal(w, e)
			return
		}
		s.respondChart(w, r, 200, c)
		return
	}
	var coverFile *int64
	if coverData != nil {
		id, e := s.storeCover(ctx, tx, coverData)
		if e != nil {
			internal(w, e)
			return
		}
		coverFile = &id
	}
	empty, _ := json.Marshal(map[string]string{})
	id := web.NewID()
	_, e = tx.Exec(ctx, `INSERT INTO charts(id,nijiiro_id,official_id,owner_ids,cover_file,description,title,subtitle,bpm,offset_seconds,demo_start,duration,title_translations,subtitle_translations,category_flags,demo_end,status,published_at)
 VALUES($11,$1,$2,ARRAY[$3::text],$4,$5,$6,$7,$8,0,0,0,$9,$9,$10,15,$12,`+publishedAtOnInsert("$12")+`)`,
		nijiiroID, officialID, s.newChartOwner(u.User.ID), coverFile, description, title, subtitle, bpm, empty, flags, id, insertedStatus(draft))
	if nijiiroConflict(e) {
		problem(w, 409, "NIJIIRO_ID_TAKEN", nijiiroTakenMessage)
		return
	}
	if e != nil {
		internal(w, e)
		return
	}
	if _, e = tx.Exec(ctx, `UPDATE upload_requests SET chart_id=$3 WHERE user_id=$1 AND idempotency_key=$2`, u.User.ID, key, id); e != nil {
		internal(w, e)
		return
	}
	if e = inviteOnPublish(ctx, tx, id, u.User.ID, collaborators); e != nil {
		internal(w, e)
		return
	}
	if e = tx.Commit(ctx); e != nil {
		internal(w, e)
		return
	}
	c, e := s.chart(ctx, id)
	if e != nil {
		internal(w, e)
		return
	}
	s.respondChart(w, r, 201, c)
}
