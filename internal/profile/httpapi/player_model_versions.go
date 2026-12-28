package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// PlayerModelVersion is a file a model has or had (0057_player_model_versions). Any of them may be
// used.
type PlayerModelVersion struct {
	Number int `json:"number" doc:"Counts on from 1, the file the model was added with."`
	PlayerModelFile
	Note         string    `json:"note" doc:"What whoever uploaded it says changed; empty for the first."`
	Visibility   string    `json:"visibility" enum:"private,public" doc:"public: anyone may use it. private: its model is private, or was until after this version was replaced."`
	Users        int       `json:"users" doc:"How many players use this version now."`
	UploaderID   string    `json:"uploaderId" doc:"The model's creator, or the manager who updated it."`
	UploaderName string    `json:"uploaderName" doc:"The uploader's nickname as the site keeps it; empty when never seen."`
	CreatedAt    time.Time `json:"createdAt" doc:"When the model was given it."`
}

const modelVersionPageSize = 20

type listPlayerModelVersionsInput struct {
	PlayerModelRef
	operations.Page
}

type listPlayerModelVersionsResponse struct {
	Items    []PlayerModelVersion `json:"items" doc:"Newest first."`
	Total    int                  `json:"total"`
	Page     int                  `json:"page"`
	PageSize int                  `json:"pageSize" doc:"Always 20."`
}

// modelVersions is GET /api/player-models/{hash}/versions?page=: every version of a model. What was replaced while the model was private was never reviewed, so only its creator and the
// managers are shown that, as they alone are shown a private model.
func (s *Server) modelVersions(ctx context.Context, in *listPlayerModelVersionsInput) (*operations.Answer[listPlayerModelVersionsResponse], error) {
	page := in.Page.Page
	answer := listPlayerModelVersionsResponse{Items: []PlayerModelVersion{}, Page: page, PageSize: modelVersionPageSize}
	// A visitor is nobody's creator.
	viewer, manager := "", false
	if v, err := s.current(operations.Request(ctx)); err == nil {
		viewer, manager = v.User.ID, v.User.IsAdmin
	}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	m, err := readModel(ctx, tx, in.Hash)
	all := manager || m.CreatorID == viewer
	switch {
	case err == pgx.ErrNoRows, err == nil && m.Visibility != public && !all:
		return nil, errNoModel
	case err != nil:
		return nil, err
	}
	const from = ` FROM player_model_versions v LEFT JOIN users u ON u.id=v.uploader_id WHERE v.model_hash=$1 AND ($2 OR v.visibility='public')`
	if err = tx.QueryRow(ctx, `SELECT count(*)`+from, m.ID, all).Scan(&answer.Total); err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT v.number,v.hash,v.size,`+thumbnailColumn("v.thumbnail")+`,v.note,v.visibility,(SELECT count(*) FROM users w WHERE w.player_model=v.hash)::int,
 v.uploader_id,COALESCE(u.nickname,''),v.created_at`+from+` ORDER BY v.number DESC LIMIT $3 OFFSET $4`, m.ID, all, modelVersionPageSize, (page-1)*modelVersionPageSize)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var v PlayerModelVersion
		if err = rows.Scan(&v.Number, &v.Hash, &v.Size, &v.Thumbnail, &v.Note, &v.Visibility, &v.Users, &v.UploaderID, &v.UploaderName, &v.CreatedAt); err != nil {
			return nil, err
		}
		v.Path = modelPath(v.Hash)
		answer.Items = append(answer.Items, v)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(answer), nil
}

// nextVersion gives the model m, whose row tx holds, another file, which is stored already or is
// before tx is committed. Nobody's choice changes: whoever uses a former version keeps it.
func nextVersion(ctx context.Context, tx pgx.Tx, m PlayerModel, file PlayerModelFile, note, by string) (PlayerModel, error) {
	if _, err := tx.Exec(ctx, `INSERT INTO player_model_versions(hash,model_hash,number,size,visibility,note,uploader_id,thumbnail) VALUES($1,$2,$3,$4,$5,$6,$7,NULLIF($8,''))`,
		file.Hash, m.ID, m.Latest+1, file.Size, m.Visibility, note, by, thumbnailName(file.Thumbnail)); err != nil {
		return m, err
	}
	if _, err := tx.Exec(ctx, `UPDATE player_models SET version=$2 WHERE hash=$1`, m.ID, m.Latest+1); err != nil {
		return m, err
	}
	return readModel(ctx, tx, file.Hash)
}

// versionNote is the form's `note`: what is new about the file.
func versionNote(r *http.Request, required bool) (string, error) {
	text, fits := note(r.PostFormValue("note"))
	if !fits || strings.Contains(text, "\x00") {
		return "", web.NewProblem(422, "REVIEW_INVALID", "更新说明至多 500 字")
	}
	if required && text == "" {
		return "", web.NewProblem(422, "REVIEW_INVALID", "请填写 1–500 字的更新说明")
	}
	return text, nil
}

// createMyPlayerModelVersionResponse is what became of a new file: the model with it, or the
// model as it was and the request that it be given it.
type createMyPlayerModelVersionResponse struct {
	Model  PlayerModel        `json:"model"`
	Review *PlayerModelReview `json:"review"`
}

// updateOwnModel is POST /api/me/player-models/{hash}/versions, multipart/form-data with the file
// field `model`, its picture in `thumbnail` and the text field `note`: the creator gives their model another file. A private
// one has it as its newest version at once, though not while a review of it is pending; for a public one this asks the
// title managers, as others use it.
func (s *Server) updateOwnModel(w http.ResponseWriter, r *http.Request) {
	v, ok := s.required(w, r, true)
	if !ok {
		return
	}
	file, err := s.receiveModelFile(w, r)
	var answer createMyPlayerModelVersionResponse
	if err == nil {
		answer, err = s.offerVersion(r, v, r.PathValue("hash"), file)
	}
	if err != nil {
		answerProblem(w, err)
		return
	}
	web.Respond(w, http.StatusCreated, answer)
}

func (s *Server) offerVersion(r *http.Request, v session, hash string, file modelUpload) (answer createMyPlayerModelVersionResponse, err error) {
	ctx := r.Context()
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return answer, err
	}
	defer tx.Rollback(ctx)
	m, pending, err := lockOwnModel(ctx, tx, hash, v.User.ID)
	if err != nil {
		return answer, err
	}
	if pending {
		return answer, errModelPending
	}
	shared := m.Visibility == public
	note, err := versionNote(r, shared)
	if err != nil {
		return answer, err
	}
	if err = claimModelFile(ctx, tx, file.hash, m.ID); err != nil {
		return answer, err
	}
	if shared {
		review, err := s.askForReview(ctx, tx, v, m, reviewUpdate, note, &file)
		if err != nil {
			return answer, err
		}
		answer.Review = &review
	} else if m, err = nextVersion(ctx, tx, m, file.file(), note, v.User.ID); err != nil {
		return answer, err
	}
	answer.Model = m
	if err = s.storeModel(ctx, file); err != nil {
		return answer, err
	}
	return answer, tx.Commit(ctx)
}

// updateModel is POST /api/admin/player-models/{hash}/versions, a form as updateOwnModel takes: a
// manager gives a model, private or public, another file at once. A request about the model that
// is pending stays so. Its creator, if another player, is told in 称号中心.
func (s *Server) updateModel(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	file, err := s.receiveModelFile(w, r)
	var m PlayerModel
	if err == nil {
		m, err = s.replaceModel(r, r.PathValue("hash"), v.User.ID, file)
	}
	if err != nil {
		answerProblem(w, err)
		return
	}
	web.Respond(w, http.StatusCreated, m)
}

func (s *Server) replaceModel(r *http.Request, hash, manager string, file modelUpload) (m PlayerModel, err error) {
	ctx := r.Context()
	note, err := versionNote(r, false)
	if err != nil {
		return m, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return m, err
	}
	defer tx.Rollback(ctx)
	if m, err = holdModel(ctx, tx, hash); err != nil {
		return m, err
	}
	if err = claimModelFile(ctx, tx, file.hash, m.ID); err != nil {
		return m, err
	}
	if m, err = nextVersion(ctx, tx, m, file.file(), note, manager); err != nil {
		return m, err
	}
	if m.CreatorID != manager {
		if err = tellOfTitle(ctx, tx, []string{m.CreatorID}, "model_updated", map[string]any{"model": m}); err != nil {
			return m, err
		}
	}
	if err = s.storeModel(ctx, file); err != nil {
		return m, err
	}
	return m, tx.Commit(ctx)
}

func init() {
	operations.Describe(PlayerModelVersion{}, "A file a player model has or had.")
}

// modelVersionOperations declares the versions of the players' models.
func (s *Server) modelVersionOperations(api huma.API, tags []string) {
	operations.Register(api, huma.Operation{
		OperationID: "listPlayerModelVersions",
		Method:      http.MethodGet,
		Path:        "/player-models/{hash}/versions",
		Tags:        tags,
		Summary:     "List a player model's versions",
		Description: "Every file a model has had, newest first, 20 a page. Any of them may be chosen (`chooseMyPlayerModel`). Versions replaced while the model was private are answered only to its creator and the title managers, as is a private model.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of versions"},
			"400": operations.Problem("`QUERY_INVALID` (`page` invalid)"),
			"404": operations.Problem("`PLAYER_MODEL_NOT_FOUND` (no such model, or another player's private one)"),
		},
	}, s.modelVersions)
}
