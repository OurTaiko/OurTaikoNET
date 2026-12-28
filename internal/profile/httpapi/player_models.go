package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/danielgtaylor/huma/v2"
	"github.com/jackc/pgx/v5"
	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/kit/objectstore"
	"ourtaiko.dev/net/internal/playermodel"
	"ourtaiko.dev/net/internal/web"
	"ourtaiko.dev/net/internal/web/operations"
)

// PlayerModelFolder is where the models' files are under the distribution root (package files).
const PlayerModelFolder = "player-models/"

// playerModelLimit is how many private models a player may keep.
const playerModelLimit = 3

// PlayerModel is a person who strikes the drum in the virtual hands of a recorded play, uploaded
// by a player (0054_player_models), in one of its versions (0057_player_model_versions): the one a
// player uses where it is said who strikes in their plays, and the newest elsewhere. The person who comes with the player is not one: whoever
// chose nobody is played by them.
type PlayerModel struct {
	Hash        string     `json:"hash" doc:"SHA-256 of the file (64 lowercase hex digits): the ID of this version of the model."`
	ID          string     `json:"id" doc:"The model's ID, the same for all its versions: the hash of the first."`
	Path        string     `json:"path" doc:"Path of the .glb under the distribution root."`
	Size        int64      `json:"size" doc:"The file's size in bytes."`
	Thumbnail   string     `json:"thumbnailPath" doc:"Path of a picture of the model under the distribution root, a WebP; empty when there is none yet."`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Visibility  string     `json:"visibility" enum:"private,public" doc:"private: only its creator may use it. public: anyone may."`
	CreatorID   string     `json:"creatorId"`
	CreatorName string     `json:"creatorName" doc:"The creator's nickname as the site keeps it; empty when never seen."`
	Users       int        `json:"users" doc:"How many players use it now, in any version."`
	CreatedAt   time.Time  `json:"createdAt" doc:"When the model was added."`
	PublishedAt *time.Time `json:"publishedAt" nullable:"true" doc:"When a review made it public; null while private."`
	Version     int        `json:"version" doc:"Which version of the model this is, from 1."`
	Latest      int        `json:"latestVersion" doc:"The number of the model's newest version."`
	UpdatedAt   *time.Time `json:"updatedAt" nullable:"true" doc:"When this version was added; null for the first."`
}

const (
	modelColumns = `f.hash,m.hash,f.size,COALESCE('` + PlayerModelFolder + `'||f.thumbnail,''),m.name,m.description,m.visibility,m.creator_id,COALESCE(c.nickname,''),
 (SELECT count(*) FROM users u JOIN player_model_versions n ON n.hash=u.player_model WHERE n.model_hash=m.hash)::int AS users,
 m.created_at,m.published_at,f.number,m.version,CASE WHEN f.number>1 THEN f.created_at END`
	// modelsFrom has a row for each version; newest leaves one for each model.
	modelsFrom = ` FROM player_models m JOIN player_model_versions f ON f.model_hash=m.hash LEFT JOIN users c ON c.id=m.creator_id`
	newest     = `f.number=m.version`
)

// into is where a row's modelColumns go.
func (m *PlayerModel) into() []any {
	return []any{&m.Hash, &m.ID, &m.Size, &m.Thumbnail, &m.Name, &m.Description, &m.Visibility, &m.CreatorID, &m.CreatorName, &m.Users, &m.CreatedAt, &m.PublishedAt, &m.Version, &m.Latest, &m.UpdatedAt}
}

func scanModel(row rowScanner, extra ...any) (PlayerModel, error) {
	var m PlayerModel
	err := row.Scan(append(m.into(), extra...)...)
	m.Path = modelPath(m.Hash)
	return m, err
}

// modelKey is a model's file in the store.
func modelKey(hash string) string { return hash + ".glb" }

// modelPath is where a model's file is under the distribution root.
func modelPath(hash string) string { return PlayerModelFolder + modelKey(hash) }

// readVersion reads the model that has the version hash, in that version.
func readVersion(ctx context.Context, db queryer, hash string) (PlayerModel, error) {
	return scanModel(db.QueryRow(ctx, `SELECT `+modelColumns+modelsFrom+` WHERE f.hash=$1`, hash))
}

// readModel reads the model that has the version hash, in its newest version.
func readModel(ctx context.Context, db queryer, hash string) (PlayerModel, error) {
	return scanModel(db.QueryRow(ctx, `SELECT `+modelColumns+modelsFrom+` WHERE `+newest+` AND m.hash=(SELECT model_hash FROM player_model_versions WHERE hash=$1)`, hash))
}

var (
	errNoModel        = web.NewProblem(404, "PLAYER_MODEL_NOT_FOUND", "模型不存在")
	errModelWords     = web.NewProblem(422, "PLAYER_MODEL_INVALID", "名称需要 1–40 字，说明至多 500 字")
	errModelPending   = web.NewProblem(409, "PLAYER_MODEL_REVIEW_PENDING", "模型正在审核，撤回申请后才能修改")
	errNoReview       = web.NewProblem(404, "REVIEW_NOT_FOUND", "没有这份申请")
	errModelsReadOnly = web.NewProblem(503, "FILES_READ_ONLY", "现在不能保存模型文件")
)

// answerProblem answers an error of a plain handler: a problem as it is, the rest as internal.
func answerProblem(w http.ResponseWriter, err error) {
	var p *web.Problem
	if errors.As(err, &p) {
		problem(w, p.Status, p.Code, p.Message)
		return
	}
	internal(w, err)
}

// PlayerModelText is what a model is called, as a request gives it.
type PlayerModelText struct {
	Name        string `json:"name" maxLength:"40" doc:"Trimmed; 1 to 40 characters."`
	Description string `json:"description,omitempty" maxLength:"500" doc:"Trimmed; at most 500 characters."`
}

// tidy trims the words and says whether they may be kept.
func (b *PlayerModelText) tidy() bool {
	var fits bool
	b.Name = strings.TrimSpace(b.Name)
	b.Description, fits = note(b.Description)
	return fits && b.Name != "" && utf8.RuneCountInString(b.Name) <= 40 && !strings.ContainsAny(b.Name, "\x00\r\n") && !strings.Contains(b.Description, "\x00")
}

// PlayerModelFile is a model's file that waits to be, or has become, a version of it.
type PlayerModelFile struct {
	Hash      string `json:"hash" doc:"SHA-256 of the file."`
	Path      string `json:"path" doc:"Path of the .glb under the distribution root."`
	Size      int64  `json:"size" doc:"The file's size in bytes."`
	Thumbnail string `json:"thumbnailPath" doc:"Path of a picture of it under the distribution root, a WebP; empty when there is none yet."`
}

// What a review asks for: that a private model be public as it is, or that a public one have
// another file (player_model_versions.go).
const reviewPublish, reviewUpdate = "publish", "update"

// PlayerModelReview is a creator's request to the title managers. A manager approves or returns
// it, either way with a Reply; its creator may withdraw it while it is pending.
type PlayerModelReview struct {
	ID        string           `json:"id"`
	ModelHash string           `json:"modelHash" doc:"The model's ID."`
	Kind      string           `json:"kind" enum:"publish,update" doc:"publish: make the private model public as it is. update: give the public model another file."`
	File      *PlayerModelFile `json:"file" null:"true" doc:"The file an update asks for; null when it was returned or withdrawn, as the file is not kept then, and for publish."`
	UserID    string           `json:"userId" doc:"The creator who asked."`
	Request   string           `json:"request" doc:"What the creator tells the managers."`
	Status    string           `json:"status" enum:"pending,approved,returned,withdrawn"`
	Reply     string           `json:"reply" doc:"The manager's reply; empty until decided."`
	CreatedAt time.Time        `json:"createdAt"`
	DecidedAt *time.Time       `json:"decidedAt" nullable:"true" doc:"When it was decided or withdrawn; null while pending."`
}

// The file is read as JSON, so that a row without one is a nil File.
const modelReviewColumns = `r.id,r.model_hash,r.kind,CASE WHEN r.kind='update' AND r.status IN ('pending','approved') THEN
 jsonb_build_object('hash',r.file_hash,'path','` + PlayerModelFolder + `'||r.file_hash||'.glb','size',r.file_size,'thumbnailPath',COALESCE('` + PlayerModelFolder + `'||
 r.thumbnail,'')) END,
 r.user_id,r.request,r.status,r.reply,r.created_at,r.decided_at`

func (v *PlayerModelReview) into() []any {
	return []any{&v.ID, &v.ModelHash, &v.Kind, &v.File, &v.UserID, &v.Request, &v.Status, &v.Reply, &v.CreatedAt, &v.DecidedAt}
}

const modelPageSize = 24

type listPlayerModelsInput struct {
	operations.Page
	Q string `query:"q" maxLength:"100" doc:"Part of the model's name or of its creator's nickname."`
}

type listPlayerModelsResponse struct {
	Items    []PlayerModel `json:"items"`
	Total    int           `json:"total"`
	Page     int           `json:"page"`
	PageSize int           `json:"pageSize" doc:"Always 24."`
}

// listModels reads a page of the models filter (a condition, no parameters) lets through whose
// name or creator has q in it.
func (s *Server) listModels(ctx context.Context, filter, order, q string, page int) (listPlayerModelsResponse, error) {
	answer := listPlayerModelsResponse{Items: []PlayerModel{}, Page: page, PageSize: modelPageSize}
	where := ` WHERE ` + newest + ` AND ` + filter + ` AND ($1='' OR strpos(lower(m.name),lower($1))>0 OR strpos(lower(COALESCE(c.nickname,'')),lower($1))>0)`
	q = strings.TrimSpace(q)
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return answer, err
	}
	defer tx.Rollback(ctx)
	if err = tx.QueryRow(ctx, `SELECT count(*)`+modelsFrom+where, q).Scan(&answer.Total); err != nil {
		return answer, err
	}
	rows, err := tx.Query(ctx, `SELECT `+modelColumns+modelsFrom+where+` ORDER BY `+order+` LIMIT $2 OFFSET $3`, q, modelPageSize, (page-1)*modelPageSize)
	if err != nil {
		return answer, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return answer, err
		}
		answer.Items = append(answer.Items, m)
	}
	return answer, rows.Err()
}

// publicModels is GET /api/player-models: the models anyone may use, the most used first.
func (s *Server) publicModels(ctx context.Context, in *listPlayerModelsInput) (*operations.Answer[listPlayerModelsResponse], error) {
	answer, err := s.listModels(ctx, `m.visibility='public'`, `users DESC,m.published_at DESC,m.hash`, in.Q, in.Page.Page)
	if err != nil {
		return nil, err
	}
	return operations.With(answer), nil
}

type getUserPlayerModelResponse struct {
	Model *PlayerModel `json:"model" null:"true" doc:"The model chosen, in the version chosen; null for the person who comes with the player."`
}

// chosenModel is the model id uses, nil for the person who comes with the player.
func chosenModel(ctx context.Context, db queryer, id string) (*PlayerModel, error) {
	m, err := scanModel(db.QueryRow(ctx, `SELECT `+modelColumns+modelsFrom+` JOIN users w ON w.player_model=f.hash WHERE w.id=$1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

// userModel is GET /api/users/{id}/player-model: who strikes in that player's plays. A private
// model is answered too: it is seen by whoever watches its creator's plays.
func (s *Server) userModel(ctx context.Context, in *PlayerRef) (*operations.Answer[getUserPlayerModelResponse], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	if !account.ValidSubject(in.ID) {
		return nil, errNoUser
	}
	m, err := chosenModel(ctx, s.DB, in.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(getUserPlayerModelResponse{m}), nil
}

// OwnPlayerModel is a model the player uploaded, with the latest request for its review.
type OwnPlayerModel struct {
	PlayerModel
	Review *PlayerModelReview `json:"review" null:"true" doc:"The latest request for its review; null when there was none."`
}

type listMyPlayerModelsResponse struct {
	Models []OwnPlayerModel `json:"models" doc:"The models the player uploaded, newest first."`
	Used   int              `json:"used" doc:"How many of their places for private models are taken."`
	Limit  int              `json:"limit" doc:"How many private models a player may keep."`
	Chosen *PlayerModel     `json:"chosen" null:"true" doc:"The model the player uses, their own or a public one, in the version they chose; null for the person who comes with the player."`
}

// myModels is GET /api/me/player-models.
func (s *Server) myModels(ctx context.Context, _ *struct{}) (*operations.Answer[listMyPlayerModelsResponse], error) {
	v, err := s.user(ctx, false)
	if err != nil {
		return nil, err
	}
	answer := listMyPlayerModelsResponse{Models: []OwnPlayerModel{}, Limit: playerModelLimit}
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	if answer.Chosen, err = chosenModel(ctx, tx, v.User.ID); err != nil {
		return nil, err
	}
	reviews := map[string]PlayerModelReview{}
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (r.model_hash) `+modelReviewColumns+` FROM player_model_reviews r JOIN player_models m ON m.hash=r.model_hash
 WHERE m.creator_id=$1 ORDER BY r.model_hash,r.created_at DESC,r.id`, v.User.ID)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var review PlayerModelReview
		if err = rows.Scan(review.into()...); err != nil {
			rows.Close()
			return nil, err
		}
		reviews[review.ModelHash] = review
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	if rows, err = tx.Query(ctx, `SELECT `+modelColumns+modelsFrom+` WHERE `+newest+` AND m.creator_id=$1 ORDER BY m.created_at DESC,m.hash`, v.User.ID); err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		m, err := scanModel(rows)
		if err != nil {
			return nil, err
		}
		own := OwnPlayerModel{PlayerModel: m}
		if review, asked := reviews[m.ID]; asked {
			own.Review = &review
		}
		if m.Visibility != public {
			answer.Used++
		}
		answer.Models = append(answer.Models, own)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(answer), nil
}

// uploadModel is POST /api/me/player-models, multipart/form-data with the file field `model`, its
// picture in `thumbnail` (player_model_thumbnails.go) and the text fields `name` and
// `description`: the player adds a private model.
func (s *Server) uploadModel(w http.ResponseWriter, r *http.Request) {
	v, ok := s.required(w, r, true)
	if !ok {
		return
	}
	m, err := s.receiveModel(w, r, v.User.ID)
	if err != nil {
		answerProblem(w, err)
		return
	}
	web.Respond(w, http.StatusCreated, m)
}

func (s *Server) receiveModel(w http.ResponseWriter, r *http.Request, creator string) (m PlayerModel, err error) {
	file, err := s.receiveModelFile(w, r)
	if err != nil {
		return m, err
	}
	text := PlayerModelText{Name: r.PostFormValue("name"), Description: r.PostFormValue("description")}
	if !text.tidy() {
		return m, errModelWords
	}
	return s.addModel(r.Context(), creator, text, file)
}

// modelUpload is a model's file that the chart player can use, with its picture.
type modelUpload struct {
	hash      string
	data      []byte
	thumbnail modelThumbnail
}

// file is the upload as it is known once it is stored.
func (u modelUpload) file() PlayerModelFile {
	f := PlayerModelFile{Hash: u.hash, Path: modelPath(u.hash), Size: int64(len(u.data))}
	if u.thumbnail.name != "" {
		f.Thumbnail = PlayerModelFolder + u.thumbnail.name
	}
	return f
}

// receiveModelFile reads the form of an upload (multipart/form-data) and checks the model in its
// file field `model` and the picture in `thumbnail`. The form's text fields are r's afterwards.
func (s *Server) receiveModelFile(w http.ResponseWriter, r *http.Request) (file modelUpload, err error) {
	if s.Config.Models == nil {
		return file, errModelsReadOnly
	}
	tooLarge := web.NewProblem(413, "FILE_TOO_LARGE", "模型不能超过 8 MiB")
	const room = playermodel.MaxBytes + thumbnailBytes + 64*1024
	r.Body = http.MaxBytesReader(w, r.Body, room)
	// A form that fits is kept in memory whole, so it leaves no files to remove.
	if err = r.ParseMultipartForm(room); err != nil {
		var over *http.MaxBytesError
		if errors.As(err, &over) {
			return file, tooLarge
		}
		return file, web.NewProblem(400, "REQUEST_INVALID", "请选择模型文件")
	}
	uploaded := r.MultipartForm.File["model"]
	if len(uploaded) != 1 {
		return file, web.NewProblem(400, "REQUEST_INVALID", "请选择一个模型文件")
	}
	if uploaded[0].Size > playermodel.MaxBytes {
		return file, tooLarge
	}
	if file.data, err = readUpload(uploaded[0]); err != nil {
		return file, err
	}
	if err = playermodel.Check(file.data); err != nil {
		return file, web.NewProblem(422, "PLAYER_MODEL_UNUSABLE", err.Error())
	}
	sum := sha256.Sum256(file.data)
	file.hash = hex.EncodeToString(sum[:])
	file.thumbnail, err = readThumbnail(r.Context(), r.MultipartForm, file.hash)
	return file, err
}

func readUpload(header *multipart.FileHeader) ([]byte, error) {
	f, err := header.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(f)
}

// lockModel serializes the storing and the removal of a file until tx ends, so that an upload
// cannot count on an object that is being deleted. A transaction that also holds a model's row
// takes the row first, so that no two wait for each other.
func lockModel(ctx context.Context, tx pgx.Tx, hash string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('object:'||$1,0))`, modelPath(hash))
	return err
}

// addModel keeps a checked file as creator's private model.
func (s *Server) addModel(ctx context.Context, creator string, text PlayerModelText, file modelUpload) (m PlayerModel, err error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return m, err
	}
	defer tx.Rollback(ctx)
	// A player's models one at a time, so two uploads cannot both take the last place.
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('player-models:'||$1,0))`, creator); err != nil {
		return m, err
	}
	if err = claimModelFile(ctx, tx, file.hash, ""); err != nil {
		return m, err
	}
	var used int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM player_models WHERE creator_id=$1 AND visibility='private'`, creator).Scan(&used); err != nil {
		return m, err
	}
	if used >= playerModelLimit {
		return m, web.NewProblem(409, "PLAYER_MODEL_LIMIT_REACHED", "每人最多 3 个私有模型")
	}
	if _, err = tx.Exec(ctx, `INSERT INTO player_models(hash,size,creator_id,visibility,name,description) VALUES($1,$2,$3,'private',$4,$5)`,
		file.hash, len(file.data), creator, text.Name, text.Description); err != nil {
		return m, err
	}
	// Its first version came with it (trigger player_models_version).
	if _, err = tx.Exec(ctx, `UPDATE player_model_versions SET thumbnail=$2 WHERE hash=$1`, file.hash, file.thumbnail.column()); err != nil {
		return m, err
	}
	// The row is not there for others until the file is.
	if err = s.storeModel(ctx, file); err != nil {
		return m, err
	}
	if m, err = readModel(ctx, tx, file.hash); err != nil {
		return m, err
	}
	return m, tx.Commit(ctx)
}

// claimModelFile makes sure that a file may become a version of the model id ("": of one that is
// yet to be added), and holds the file until tx ends. A file is one version of one model, and
// those that wait for a review count too.
func claimModelFile(ctx context.Context, tx pgx.Tx, hash, id string) error {
	if err := lockModel(ctx, tx, hash); err != nil {
		return err
	}
	var owner, visibility string
	err := tx.QueryRow(ctx, `SELECT model_hash,visibility FROM player_model_versions WHERE hash=$1
 UNION ALL SELECT model_hash,'private' FROM player_model_reviews WHERE file_hash=$1 AND status='pending' AND kind='update' LIMIT 1`, hash).Scan(&owner, &visibility)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return nil
	case err != nil:
		return err
	case owner == id:
		return web.NewProblem(409, "PLAYER_MODEL_VERSION_EXISTS", "这个文件已经是这个模型的一个版本，或正在审核")
	case visibility == public:
		return web.NewProblem(409, "PLAYER_MODEL_PUBLIC", "这个模型已经公开了，可以直接选用")
	}
	return web.NewProblem(409, "PLAYER_MODEL_EXISTS", "这个模型文件已经有人上传过了")
}

// storeModel writes a model's file and its picture, unless a former upload that was not kept left
// them there.
func (s *Server) storeModel(ctx context.Context, file modelUpload) error {
	key, size := modelKey(file.hash), int64(len(file.data))
	switch f, err := s.Config.Models.Open(ctx, key); {
	case err == nil:
		complete := f.Size() == size
		f.Close()
		if complete {
			return s.storeThumbnail(ctx, file.thumbnail)
		}
		if err = s.Config.Models.Delete(ctx, key); err != nil {
			return modelStorage(err)
		}
	case !errors.Is(err, os.ErrNotExist):
		return err
	}
	err := s.Config.Models.Put(ctx, key, bytes.NewReader(file.data), size, "model/gltf-binary", file.hash)
	if err != nil && !objectstore.AlreadyStored(err) {
		return modelStorage(err)
	}
	return s.storeThumbnail(ctx, file.thumbnail)
}

// modelStorage tells a store that only reads from one that failed.
func modelStorage(err error) error {
	if errors.Is(err, objectstore.ErrReadOnly) {
		return errModelsReadOnly
	}
	return err
}

// removeModel deletes the model id with the files of all its versions and one that waits for a
// review, in tx, which holds the model's row and which the caller commits. Whoever used it is
// played by the person who comes with the player again (users.player_model).
func (s *Server) removeModel(ctx context.Context, tx pgx.Tx, id string) error {
	rows, err := tx.Query(ctx, `SELECT hash,`+thumbnailColumn("thumbnail")+` FROM player_model_versions WHERE model_hash=$1
 UNION SELECT file_hash,`+thumbnailColumn("thumbnail")+` FROM player_model_reviews WHERE model_hash=$1 AND status='pending' AND kind='update' ORDER BY 1`, id)
	if err != nil {
		return err
	}
	files, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (f PlayerModelFile, err error) {
		return f, row.Scan(&f.Hash, &f.Thumbnail)
	})
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM player_models WHERE hash=$1`, id); err != nil {
		return err
	}
	for _, file := range files {
		if err = s.dropModelFile(ctx, tx, file); err != nil {
			return err
		}
	}
	return nil
}

// dropModelFile deletes from the store a file that is no model's any more, with its picture, in tx.
func (s *Server) dropModelFile(ctx context.Context, tx pgx.Tx, file PlayerModelFile) error {
	if s.Config.Models == nil {
		return errModelsReadOnly
	}
	if err := lockModel(ctx, tx, file.Hash); err != nil {
		return err
	}
	keys := []string{modelKey(file.Hash)}
	if file.Thumbnail != "" {
		keys = append(keys, thumbnailName(file.Thumbnail))
	}
	for _, key := range keys {
		if err := s.Config.Models.Delete(ctx, key); err != nil && !errors.Is(err, os.ErrNotExist) {
			return modelStorage(err)
		}
	}
	return nil
}

// PlayerModelRef is the path's hash of a model.
type PlayerModelRef struct {
	Hash string `path:"hash" doc:"The model, by the hash of any of its versions."`
}

// holdModel reads the model that has the version hash in order to change it, holding its row
// until tx ends.
func holdModel(ctx context.Context, tx pgx.Tx, hash string) (m PlayerModel, err error) {
	// It is read once it is held: another transaction may just have given it a version.
	if _, err = tx.Exec(ctx, `SELECT 1 FROM player_models WHERE hash=(SELECT model_hash FROM player_model_versions WHERE hash=$1) FOR UPDATE`, hash); err == nil {
		m, err = readModel(ctx, tx, hash)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = errNoModel
	}
	return m, err
}

// lockOwnModel reads the model hash that creator uploaded in order to change it, holding its row
// so that a change and a request for its review take turns. pending is whether a review of it is
// pending. errNoModel: the player uploaded no such model.
func lockOwnModel(ctx context.Context, tx pgx.Tx, hash, creator string) (m PlayerModel, pending bool, err error) {
	m, err = holdModel(ctx, tx, hash)
	if err == nil && m.CreatorID != creator {
		return PlayerModel{}, false, errNoModel
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM player_model_reviews WHERE model_hash=$1 AND status='pending')`, m.ID).Scan(&pending)
	}
	return m, pending, err
}

type updateMyPlayerModelInput struct {
	PlayerModelRef
	Body PlayerModelText
}

// saveOwnModel is PUT /api/me/player-models/{hash} {name, description}: the creator describes a
// private model anew, but not while a review of it is pending.
func (s *Server) saveOwnModel(ctx context.Context, in *updateMyPlayerModelInput) (*operations.Answer[PlayerModel], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	text := in.Body
	if !text.tidy() {
		return nil, errModelWords
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	m, pending, err := lockOwnModel(ctx, tx, in.Hash, v.User.ID)
	switch {
	case err != nil:
		return nil, err
	case m.Visibility == public:
		return nil, web.NewProblem(409, "PLAYER_MODEL_PUBLIC", "公开模型只有管理员可以修改")
	case pending:
		return nil, errModelPending
	}
	if _, err = tx.Exec(ctx, `UPDATE player_models SET name=$2,description=$3 WHERE hash=$1`, m.ID, text.Name, text.Description); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	m.Name, m.Description = text.Name, text.Description
	return operations.With(m), nil
}

// deleteOwnModel is DELETE /api/me/player-models/{hash}: the creator removes a private model, the
// files of all its versions, and a pending request for its review. A public one, which others may use, only a manager
// removes.
func (s *Server) deleteOwnModel(ctx context.Context, in *PlayerModelRef) (*operations.Answer[operations.OK], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	m, _, err := lockOwnModel(ctx, tx, in.Hash, v.User.ID)
	switch {
	case err != nil:
		return nil, err
	case m.Visibility == public:
		return nil, web.NewProblem(403, "PLAYER_MODEL_PUBLIC", "公开模型只有管理员可以删除")
	}
	if err = s.removeModel(ctx, tx, m.ID); err != nil {
		return nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return operations.Done()
}

type updateMyPlayerModelChoiceInput struct {
	Body struct {
		Hash *string `json:"hash" nullable:"true" doc:"The hash of a version of a public model or of one of the player's own; null for the person who comes with the player."`
	}
}

// chooseModel is PUT /api/me/player-model {hash: string|null}: a version of a model, which the
// player then keeps however many newer ones come. A version of a public model from before it was
// public was never reviewed, so only its creator and the managers may use that.
func (s *Server) chooseModel(ctx context.Context, in *updateMyPlayerModelChoiceInput) (*operations.Answer[getUserPlayerModelResponse], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	if in.Body.Hash == nil {
		if _, err = s.DB.Exec(ctx, `UPDATE users SET player_model=NULL WHERE id=$1`, v.User.ID); err != nil {
			return nil, err
		}
		return operations.With(getUserPlayerModelResponse{}), nil
	}
	tag, err := s.DB.Exec(ctx, `UPDATE users w SET player_model=f.hash FROM player_model_versions f JOIN player_models m ON m.hash=f.model_hash
 WHERE w.id=$1 AND f.hash=$2 AND (m.creator_id=$1 OR m.visibility='public' AND (f.visibility='public' OR $3))`, v.User.ID, *in.Body.Hash, v.User.IsAdmin)
	if err != nil {
		return nil, err
	}
	if tag.RowsAffected() == 0 {
		return nil, web.NewProblem(422, "PLAYER_MODEL_UNAVAILABLE", "这个模型不存在或没有公开")
	}
	m, err := chosenModel(ctx, s.DB, v.User.ID)
	if err != nil {
		return nil, err
	}
	return operations.With(getUserPlayerModelResponse{m}), nil
}

type createMyPlayerModelReviewInput struct {
	PlayerModelRef
	Body struct {
		Request string `json:"request" maxLength:"500" doc:"What the creator tells the managers: where the model comes from, and that others may be given it. Trimmed; 1 to 500 characters."`
	}
}

// requestModelReview is POST /api/me/player-models/{hash}/reviews {request}: the creator asks
// that their private model be made public as it is. The title managers are told in 称号中心.
func (s *Server) requestModelReview(ctx context.Context, in *createMyPlayerModelReviewInput) (*operations.Answer[PlayerModelReview], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	request, fits := note(in.Body.Request)
	if !fits || request == "" {
		return nil, web.NewProblem(422, "REVIEW_INVALID", "请填写 1–500 字的申请说明")
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	m, pending, err := lockOwnModel(ctx, tx, in.Hash, v.User.ID)
	switch {
	case err != nil:
		return nil, err
	case m.Visibility == public:
		return nil, web.NewProblem(409, "PLAYER_MODEL_PUBLIC", "这个模型已经公开了")
	case pending:
		return nil, web.NewProblem(409, "PLAYER_MODEL_REVIEW_PENDING", "这个模型已有一份申请在审核中")
	}
	review, err := s.askForReview(ctx, tx, v, m, reviewPublish, request, nil)
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		return nil, err
	}
	return operations.With(review), nil
}

// askForReview makes v's request about their model m, with the file of an update, and tells the
// title managers, in tx, which holds the model.
func (s *Server) askForReview(ctx context.Context, tx pgx.Tx, v session, m PlayerModel, kind, request string, file *modelUpload) (review PlayerModelReview, err error) {
	var hash, thumbnail *string
	var size *int
	if file != nil {
		length := len(file.data)
		hash, size, thumbnail = &file.hash, &length, file.thumbnail.column()
	}
	if err = tx.QueryRow(ctx, `INSERT INTO player_model_reviews AS r(id,model_hash,user_id,request,kind,file_hash,file_size,thumbnail) VALUES($1,$2,$3,$4,$5,$6,$7,$8) RETURNING `+modelReviewColumns,
		web.NewID(), m.ID, v.User.ID, request, kind, hash, size, thumbnail).Scan(review.into()...); err != nil {
		return review, err
	}
	managers, err := s.titleManagers(ctx, tx, v.User.ID)
	if err != nil {
		return review, err
	}
	return review, tellOfTitle(ctx, tx, managers, "model_review_requested", map[string]any{
		"review": review, "model": m, "userId": v.User.ID, "userName": v.User.Nickname})
}

// holdReview reads the request id with its model in order to settle it, holding the model's row
// and then the request's until tx ends. errNoReview: there is no such request.
func holdReview(ctx context.Context, tx pgx.Tx, id string) (review PlayerModelReview, m PlayerModel, err error) {
	var hash string
	if err = tx.QueryRow(ctx, `SELECT model_hash FROM player_model_reviews WHERE id=$1`, id).Scan(&hash); err == nil {
		m, err = holdModel(ctx, tx, hash)
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT `+modelReviewColumns+` FROM player_model_reviews r WHERE r.id=$1 FOR UPDATE`, id).Scan(review.into()...)
	}
	if errors.Is(err, pgx.ErrNoRows) || errors.Is(err, errNoModel) {
		err = errNoReview
	}
	return review, m, err
}

// withdrawModelReview is DELETE /api/me/player-model-reviews/{id}: the creator takes back a
// request that is still pending. The file of an update goes with it.
func (s *Server) withdrawModelReview(ctx context.Context, in *ReviewRef) (*operations.Answer[operations.OK], error) {
	v, err := s.user(ctx, true)
	if err != nil {
		return nil, err
	}
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	review, _, err := holdReview(ctx, tx, in.ID)
	if err != nil {
		return nil, err
	}
	if review.UserID != v.User.ID || review.Status != "pending" {
		return nil, errNoReview
	}
	if _, err = tx.Exec(ctx, `UPDATE player_model_reviews SET status='withdrawn',decided_at=now() WHERE id=$1`, review.ID); err != nil {
		return nil, err
	}
	if review.File != nil {
		if err = s.dropModelFile(ctx, tx, *review.File); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return operations.Done()
}

// adminModels is GET /api/admin/player-models?page=&q=: every model there is, private ones too
// (they are seen in their creators' plays, so the managers see them all and may remove one),
// newest first.
func (s *Server) adminModels(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	page, ok := answers.Page(w, r)
	if !ok {
		return
	}
	answer, err := s.listModels(r.Context(), `true`, `m.created_at DESC,m.hash`, r.URL.Query().Get("q"), page)
	if err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, answer)
}

// saveModel is PUT /api/admin/player-models/{hash} {name, description}: a manager describes a
// public model anew. A private one is its creator's to describe.
func (s *Server) saveModel(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	var text PlayerModelText
	if !decode(w, r, &text) {
		return
	}
	if !text.tidy() {
		answerProblem(w, errModelWords)
		return
	}
	hash := r.PathValue("hash")
	tag, err := s.DB.Exec(r.Context(), `UPDATE player_models SET name=$2,description=$3 WHERE hash=(SELECT model_hash FROM player_model_versions WHERE hash=$1) AND visibility='public'`, hash, text.Name, text.Description)
	if err != nil {
		internal(w, err)
		return
	}
	m, err := readModel(r.Context(), s.DB, hash)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		answerProblem(w, errNoModel)
	case err != nil:
		internal(w, err)
	case tag.RowsAffected() == 0:
		problem(w, 409, "PLAYER_MODEL_PRIVATE", "私有模型只有它的创建者可以修改")
	default:
		web.Respond(w, 200, m)
	}
}

// deleteModel is DELETE /api/admin/player-models/{hash}: a manager removes a model, private or
// public, with all its versions. Its creator, if another player, is told in 称号中心.
func (s *Server) deleteModel(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	err := s.dropModel(r.Context(), r.PathValue("hash"), v.User.ID)
	if err != nil {
		answerProblem(w, err)
		return
	}
	web.Respond(w, 200, map[string]bool{"ok": true})
}

func (s *Server) dropModel(ctx context.Context, hash, manager string) error {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	m, err := holdModel(ctx, tx, hash)
	if err != nil {
		return err
	}
	if m.CreatorID != manager {
		if err = tellOfTitle(ctx, tx, []string{m.CreatorID}, "model_removed", map[string]any{"model": m}); err != nil {
			return err
		}
	}
	if err = s.removeModel(ctx, tx, m.ID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// QueuedModelReview is a review as the managers see it: with who asked and who decided, by the
// nicknames the site keeps, and the model.
type QueuedModelReview struct {
	PlayerModelReview
	UserName     string      `json:"userName"`
	ReviewerName string      `json:"reviewerName"`
	Model        PlayerModel `json:"model"`
}

// listModelReviews is GET /api/admin/player-model-reviews?status=pending|decided&page=, like
// listReviews.
func (s *Server) listModelReviews(w http.ResponseWriter, r *http.Request) {
	if _, ok := s.admin(w, r); !ok {
		return
	}
	page, ok := answers.Page(w, r)
	if !ok {
		return
	}
	var filter, order string
	switch r.URL.Query().Get("status") {
	case "", "pending":
		filter, order = `r.status='pending'`, `r.created_at,r.id`
	case "decided":
		filter, order = `r.status<>'pending'`, `r.decided_at DESC,r.id`
	default:
		problem(w, 400, "QUERY_INVALID", "status 必须为 pending / decided")
		return
	}
	ctx := r.Context()
	tx, err := s.DB.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		internal(w, err)
		return
	}
	defer tx.Rollback(ctx)
	var total int
	if err = tx.QueryRow(ctx, `SELECT count(*) FROM player_model_reviews r WHERE `+filter).Scan(&total); err != nil {
		internal(w, err)
		return
	}
	rows, err := tx.Query(ctx, `SELECT `+modelColumns+`,`+modelReviewColumns+`,COALESCE(a.nickname,''),COALESCE(d.nickname,'')`+modelsFrom+`
 JOIN player_model_reviews r ON r.model_hash=m.hash LEFT JOIN users a ON a.id=r.user_id LEFT JOIN users d ON d.id=r.reviewer_id
 WHERE `+newest+` AND `+filter+` ORDER BY `+order+` LIMIT $1 OFFSET $2`, reviewPageSize, (page-1)*reviewPageSize)
	if err != nil {
		internal(w, err)
		return
	}
	defer rows.Close()
	items := []QueuedModelReview{}
	for rows.Next() {
		var q QueuedModelReview
		if q.Model, err = scanModel(rows, append(q.PlayerModelReview.into(), &q.UserName, &q.ReviewerName)...); err != nil {
			internal(w, err)
			return
		}
		items = append(items, q)
	}
	if err = rows.Err(); err != nil {
		internal(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"items": items, "total": total, "page": page, "pageSize": reviewPageSize})
}

// decideModelReview is POST /api/admin/player-model-reviews/{id} {approve, reply}: a manager
// approves a pending request, which makes the model public or gives it the file asked for, or
// returns it, and then such a file is not kept. The creator is told in 称号中心.
func (s *Server) decideModelReview(w http.ResponseWriter, r *http.Request) {
	v, ok := s.admin(w, r)
	if !ok {
		return
	}
	var body struct {
		Approve *bool  `json:"approve"`
		Reply   string `json:"reply"`
	}
	if !decode(w, r, &body) {
		return
	}
	reply, fits := note(body.Reply)
	if body.Approve == nil || !fits {
		problem(w, 422, "REVIEW_INVALID", "需要 approve，回复至多 500 字")
		return
	}
	review, m, err := s.settleModelReview(r.Context(), r.PathValue("id"), v.User.ID, *body.Approve, reply)
	if err != nil {
		answerProblem(w, err)
		return
	}
	web.Respond(w, 200, map[string]any{"review": review, "model": m})
}

func (s *Server) settleModelReview(ctx context.Context, id, manager string, approve bool, reply string) (review PlayerModelReview, m PlayerModel, err error) {
	tx, err := s.DB.Begin(ctx)
	if err != nil {
		return review, m, err
	}
	defer tx.Rollback(ctx)
	if review, m, err = holdReview(ctx, tx, id); err != nil {
		return review, m, err
	}
	if review.Status != "pending" {
		return review, m, web.NewProblem(409, "REVIEW_DECIDED", "这份申请已经处理过了")
	}
	file := review.File
	status, kind := "returned", "model_review_returned"
	if approve {
		status, kind = "approved", "model_review_approved"
		if file != nil {
			m, err = nextVersion(ctx, tx, m, *file, review.Request, review.UserID)
		} else if _, err = tx.Exec(ctx, `UPDATE player_models SET visibility='public',published_at=now() WHERE hash=$1`, m.ID); err == nil {
			m, err = readModel(ctx, tx, m.Hash)
		}
		if err != nil {
			return review, m, err
		}
	}
	if err = tx.QueryRow(ctx, `UPDATE player_model_reviews r SET status=$2,reviewer_id=$3,reply=$4,decided_at=now() WHERE r.id=$1 RETURNING `+modelReviewColumns,
		id, status, manager, reply).Scan(review.into()...); err != nil {
		return review, m, err
	}
	if file != nil && !approve {
		if err = s.dropModelFile(ctx, tx, *file); err != nil {
			return review, m, err
		}
	}
	if review.UserID != manager {
		if err = tellOfTitle(ctx, tx, []string{review.UserID}, kind, map[string]any{"review": review, "model": m}); err != nil {
			return review, m, err
		}
	}
	return review, m, tx.Commit(ctx)
}

func init() {
	operations.Describe(PlayerModel{}, "A person who strikes the drum in the virtual hands of a recorded play, uploaded by a player.")
	operations.Describe(PlayerModelText{}, "What a model is called.")
	operations.Describe(PlayerModelReview{}, "A creator's request that the title managers make their private model public, or give their public one another file.")
	operations.Describe(PlayerModelFile{}, "A model's file.")
	operations.Describe(OwnPlayerModel{}, "A model the player uploaded, with the latest request for its review.")
}

// modelOperations declares the players' models.
func (s *Server) modelOperations(api huma.API) {
	tags := []string{"Player models"}
	operations.Register(api, huma.Operation{
		OperationID: "listPlayerModels",
		Method:      http.MethodGet,
		Path:        "/player-models",
		Tags:        tags,
		Summary:     "List the public player models",
		Description: "The models anyone may use, the most used first, 24 a page.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "One page of models"},
			"400": operations.Problem("`QUERY_INVALID` (`page` or `q` invalid)"),
		},
	}, s.publicModels)
	operations.Register(api, huma.Operation{
		OperationID: "getUserPlayerModel",
		Method:      http.MethodGet,
		Path:        "/users/{id}/player-model",
		Tags:        tags,
		Summary:     "Get a player's model",
		Description: "Who strikes the drum in the virtual hands of the player's recorded plays: the model they chose, in the version they chose, or `null` for the person who comes with the player (also for an ID no player has). A private model of theirs is answered too. Readable from any website (`Access-Control-Allow-Origin: *`).",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The model chosen"},
			"404": operations.Problem("`USER_NOT_FOUND` (malformed ID)"),
		},
	}, s.userModel)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "listMyPlayerModels",
		Method:      http.MethodGet,
		Path:        "/me/player-models",
		Tags:        tags,
		Summary:     "List the models I uploaded",
		Description: "The models the signed-in player uploaded, newest first, each with the latest request for its review; how many of their places for private models are taken; and the model they use.",
		Responses:   map[string]*huma.Response{"200": {Description: "The player's own models"}},
	}, false), s.myModels)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "updateMyPlayerModel",
		Method:      http.MethodPut,
		Path:        "/me/player-models/{hash}",
		Tags:        tags,
		Summary:     "Describe a private model of mine",
		Description: "The creator changes the name and description of a private model, but not while a review of it is pending.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The model as changed"},
			"404": operations.Problem("`PLAYER_MODEL_NOT_FOUND` (no such model uploaded by the caller)"),
			"409": operations.Problem("`PLAYER_MODEL_PUBLIC` (the model is public), `PLAYER_MODEL_REVIEW_PENDING` (a review of it is pending)"),
			"422": operations.Problem("`PLAYER_MODEL_INVALID` (name or description invalid)"),
		},
	}, true), s.saveOwnModel)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "deleteMyPlayerModel",
		Method:      http.MethodDelete,
		Path:        "/me/player-models/{hash}",
		Tags:        tags,
		Summary:     "Delete a private model of mine",
		Description: "The creator removes a private model, all its versions with their files, and a pending request for its review. A public model, which others may use, is removed only by a manager.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Deleted"},
			"403": operations.Problem("`CSRF_INVALID` (the `X-CSRF-Token` header is missing or stale), `PLAYER_MODEL_PUBLIC` (the model is public)"),
			"404": operations.Problem("`PLAYER_MODEL_NOT_FOUND` (no such model uploaded by the caller)"),
			"503": operations.Problem("`FILES_READ_ONLY` (this server cannot change the models' files)"),
		},
	}, true), s.deleteOwnModel)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "chooseMyPlayerModel",
		Method:      http.MethodPut,
		Path:        "/me/player-model",
		Tags:        tags,
		Summary:     "Choose who strikes in my plays",
		Description: "The signed-in player uses a public model or one of their own, in the version whose hash is given, or (`null`) the person who comes with the player. A newer version does not take its place by itself. A version from before its model was public is for its creator and the title managers.",
		Responses: map[string]*huma.Response{
			"200": {Description: "The model now used"},
			"422": operations.Problem("`PLAYER_MODEL_UNAVAILABLE` (no such version, or one that is private and another player's)"),
		},
	}, true), s.chooseModel)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID:   "createMyPlayerModelReview",
		Method:        http.MethodPost,
		Path:          "/me/player-models/{hash}/reviews",
		DefaultStatus: http.StatusCreated,
		Tags:          tags,
		Summary:       "Ask that my model be made public",
		Description:   "The creator asks the title managers to make a private model public as it is. One pending request at a time for a model. A public model no longer takes one of its creator's places.",
		Responses: map[string]*huma.Response{
			"201": {Description: "The request made"},
			"404": operations.Problem("`PLAYER_MODEL_NOT_FOUND` (no such model uploaded by the caller)"),
			"409": operations.Problem("`PLAYER_MODEL_PUBLIC` (it is public already), `PLAYER_MODEL_REVIEW_PENDING` (it already has a pending request)"),
			"422": operations.Problem("`REVIEW_INVALID` (`request` empty or over 500 characters)"),
		},
	}, true), s.requestModelReview)
	operations.Register(api, operations.WithSession(huma.Operation{
		OperationID: "withdrawMyPlayerModelReview",
		Method:      http.MethodDelete,
		Path:        "/me/player-model-reviews/{id}",
		Tags:        tags,
		Summary:     "Withdraw a pending model review",
		Description: "The creator takes back a request that is still pending; its status becomes `withdrawn`. The file of an update is deleted.",
		Responses: map[string]*huma.Response{
			"200": {Description: "Withdrawn"},
			"404": operations.Problem("`REVIEW_NOT_FOUND` (no such pending request of the caller's)"),
			"503": operations.Problem("`FILES_READ_ONLY` (this server cannot change the models' files)"),
		},
	}, true), s.withdrawModelReview)
	s.modelVersionOperations(api, tags)
}
