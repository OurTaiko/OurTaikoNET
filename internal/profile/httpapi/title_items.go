package httpapi

import (
	"context"
	"encoding/json"

	"ourtaiko.dev/net/internal/web/operations"
)

// TitleItem is a part titles are made of (title_items): a band, an effect over it or an icon on
// its end. ID is its number; a title's layers name it by its type and name ("<type>/<name>"),
// which never change. Kind says whose plate it is cut
// for: a title may be made only of the player's; the AI plate's have another shape. Source is
// where it comes from: the arcade's set, or made for this game (custom). Hash is its file's
// SHA-256: the file is nameplate/items/<hash>.otanim under the distribution root.
type TitleItem struct {
	ID               int             `json:"id" doc:"The part's number, which a request picks it by."`
	Type             string          `json:"type" enum:"band,effect,icon"`
	Name             string          "json:\"name\" doc:\"Unique within its type; a title's layers name the part `<type>/<name>`.\""
	Kind             string          "json:\"kind\" enum:\"player,ai\" doc:\"Whose plate it is cut for; a title may be made only of `player` parts.\""
	Source           string          `json:"source" enum:"arcade,custom" doc:"Where it comes from: the arcade's set, or made for this game."`
	NameTranslations json.RawMessage `json:"nameTranslations" values:"any" doc:"The part's display name by language."`
	Hash             string          `json:"hash" pattern:"^[0-9a-f]{64}$" doc:"The SHA-256 of its file."`
}

// TitlePreset is a look a title's maker starts from (title_presets), under its name. Kind as a
// part's: the player's presets, and the AI plate's own of the same names.
type TitlePreset struct {
	ID     int    `json:"id"`
	Name   string `json:"name" doc:"Unique within its kind."`
	Kind   string `json:"kind" enum:"player,ai"`
	Layers Layers `json:"layers"`
}

type listTitleItemsResponse struct {
	Items   []TitleItem   `json:"items"`
	Presets []TitlePreset `json:"presets"`
}

// titleItems is GET /api/title/items: every part and every preset, readable from any website,
// each in the order they were added.
func (s *Server) titleItems(ctx context.Context, in *struct{}) (*operations.Answer[listTitleItemsResponse], error) {
	operations.Header(ctx).Set("Access-Control-Allow-Origin", "*")
	rows, err := s.DB.Query(ctx, `SELECT id,type,name,kind,source,name_translations,hash FROM title_items ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []TitleItem{}
	for rows.Next() {
		var item TitleItem
		var translations []byte
		if err = rows.Scan(&item.ID, &item.Type, &item.Name, &item.Kind, &item.Source, &translations, &item.Hash); err != nil {
			return nil, err
		}
		item.NameTranslations = translations
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	rows, err = s.DB.Query(ctx, `SELECT p.id,p.name,p.kind,`+layerColumns("p")+` FROM title_presets p`+layerJoins("p")+` ORDER BY p.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	presets := []TitlePreset{}
	for rows.Next() {
		var p TitlePreset
		if err = rows.Scan(append([]any{&p.ID, &p.Name, &p.Kind}, p.Layers.into()...)...); err != nil {
			return nil, err
		}
		presets = append(presets, p)
	}
	if err = rows.Err(); err != nil {
		return nil, err
	}
	return operations.With(listTitleItemsResponse{items, presets}), nil
}
