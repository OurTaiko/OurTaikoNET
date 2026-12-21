package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sort"

	"github.com/danielgtaylor/huma/v2"

	"ourtaiko.dev/net/internal/web/operations"
)

type Category struct {
	ID    string "json:\"id\" doc:\"The category's ID, as used in `categoryIds` and the `category` filter.\""
	Title string `json:"title" doc:"English display name."`
	// The game shows the one of its language. They are the website's own (categories in
	// web/src/sources/*/locales), but for the English, which is Title.
	TitleTranslations map[string]string "json:\"titleTranslations\" doc:\"The display name by language (`en`, `ja`, `zh`, `ko`).\""
	Genre             string            "json:\"genre\" doc:\"The game's genre name for the category (box.def `#GENRE`).\""
	// ScenePreset is the play backdrop the game uses for songs opened from the category (a stage
	// preset's name); empty for none, as every category's is until the source names one.
	ScenePreset string `json:"scenePreset" doc:"The stage preset the game uses for songs opened from the category; empty for none."`
	// Published charts in the category; a chart may be in several.
	ChartCount int `json:"chartCount" doc:"Published charts in the category."`
}

// CategoryFlags are persisted in charts.category_flags. Never renumber or reuse a bit; a new
// category also needs the database's CHECK on the column widened. Each source has its own
// categories (Source.Categories).
type CategoryFlags int32

func (src *Source) categoryFlag(id string) (CategoryFlags, bool) {
	for _, category := range src.Categories {
		if category.ID == id {
			return category.Flag, true
		}
	}
	return 0, false
}

func (src *Source) encodeCategories(ids []string) (CategoryFlags, error) {
	var flags CategoryFlags
	for _, id := range ids {
		flag, ok := src.categoryFlag(id)
		if !ok {
			return 0, errors.New("invalid category ID")
		}
		flags |= flag
	}
	return flags, nil
}

// categoryIDs lists the set categories: in the catalog's order, or by ID where the source's
// answers always had them so.
func (src *Source) categoryIDs(flags CategoryFlags) []string {
	ids := []string{}
	for _, category := range src.Categories {
		if flags&category.Flag != 0 {
			ids = append(ids, category.ID)
		}
	}
	if src.CategoryIDsSorted {
		sort.Strings(ids)
	}
	return ids
}

// categories lists the catalog with each category's published charts (a chart may be in
// several) and their total.
// listCategoriesResponse is the source's catalog of categories.
type listCategoriesResponse struct {
	Items      []Category `json:"items"`
	ChartCount int        `json:"chartCount" doc:"Number of published charts in the source (each counted once)."`
}

func (s *Server) categories(ctx context.Context, _ *struct{}) (*operations.Answer[listCategoriesResponse], error) {
	src := s.source()
	counts := make([]int, len(src.Categories))
	rows, err := s.DB.Query(ctx, `SELECT c.category_flags,count(*) FROM charts c WHERE `+publishedChart+` GROUP BY 1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	total := 0
	for rows.Next() {
		var flags CategoryFlags
		var n int
		if err = rows.Scan(&flags, &n); err != nil {
			return nil, err
		}
		total += n
		for i, category := range src.Categories {
			if flags&category.Flag != 0 {
				counts[i] += n
			}
		}
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	items := make([]Category, 0, len(src.Categories))
	for i, category := range src.Categories {
		category.ChartCount = counts[i]
		items = append(items, category.Category)
	}
	return operations.With(listCategoriesResponse{items, total}), nil
}

// categorySelection reads a JSON array of category IDs. Omitted, null or empty means
// Variety. The result is in one order whatever order the IDs came in, so a repeated upload
// is recognised as the same.
func (src *Source) categorySelection(raw json.RawMessage) ([]string, error) {
	var ids []string
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &ids); err != nil {
			return nil, err
		}
	}
	if len(ids) == 0 {
		return []string{"variety"}, nil
	}
	sort.Strings(ids)
	unique := ids[:0]
	for _, id := range ids {
		if len(unique) == 0 || unique[len(unique)-1] != id {
			unique = append(unique, id)
		}
	}
	if _, err := src.encodeCategories(unique); err != nil {
		return nil, err
	}
	return unique, nil
}

func (src *Source) categoryByFlag(flag CategoryFlags) Category {
	for _, category := range src.Categories {
		if category.Flag == flag {
			return category.Category
		}
	}
	return Category{}
}

// playlistCategory is the category a system playlist is filed under.
func (src *Source) playlistCategory(id string) Category {
	flag, _ := src.categoryFlag(src.PlaylistCategories[id])
	return src.categoryByFlag(flag)
}

// CategoryBits are the source's categories, each ID with its bit in charts.category_flags.
func (src *Source) CategoryBits() map[string]int {
	bits := map[string]int{}
	for _, category := range src.Categories {
		bits[category.ID] = int(category.Flag)
	}
	return bits
}

// categoryOperations declares the category catalog.
func (s *Server) categoryOperations(api huma.API) {
	operations.Register(api, huma.Operation{
		OperationID: "listCategories",
		Method:      http.MethodGet,
		Path:        "/categories",
		Tags:        []string{"Charts"},
		Summary:     "List the source's categories",
		Description: "The source's fixed category catalog, in catalog order, each with the number of published charts in it. A chart may be in several categories, so the counts can add up to more than `chartCount`. The two sources have different catalogs: `fanmade` has `game`, `vocaloid`, `pop`, `classics`, `variety`, `anime`, `rhythm-game`, `kids`; `official` has `namco`, `pop`, `game`, `anime`, `vocaloid`, `variety`, `kids`, `classics`.",
		Security:    operations.Public,
		Responses: map[string]*huma.Response{
			"200": {Description: "The catalog"},
		},
	}, s.categories)
}
