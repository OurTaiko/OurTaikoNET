package playermodel_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os"
	"slices"
	"strings"
	"testing"

	"ourtaiko.dev/net/internal/playermodel"
	"ourtaiko.dev/net/internal/playermodel/modeltest"
)

type object = map[string]any

func bone(d object, name string) object {
	for _, n := range d["nodes"].([]any) {
		if n.(object)["name"] == name {
			return n.(object)
		}
	}
	panic(name)
}

func TestCheck(t *testing.T) {
	if err := playermodel.Check(modeltest.File("")); err != nil {
		t.Fatal(err)
	}
	// Each spoils a good model in one way.
	for name, c := range map[string]struct {
		reason string
		spoil  func(object)
	}{
		"a bone is missing":          {"bones", func(d object) { bone(d, "finger3-3_R")["name"] = "extra" }},
		"a bone's name is not alone": {"bones", func(d object) { bone(d, "body")["name"] = "head" }},
		"a bone is no joint": {"bones", func(d object) {
			skin := d["skins"].([]any)[0].(object)
			skin["joints"] = skin["joints"].([]any)[1:]
		}},
		"a bone is turned":        {"rest", func(d object) { bone(d, "neck01")["rotation"] = []any{0, 0.7071, 0, 0.7071} }},
		"a parent is scaled":      {"rest", func(d object) { bone(d, "root")["scale"] = []any{0.01, 0.01, 0.01} }},
		"it is in centimetres":    {"height", func(d object) { bone(d, "head")["translation"] = []any{0, 120, 0} }},
		"it faces away":           {"facing", func(d object) { bone(d, "wrist_R")["translation"] = []any{-0.6, 1, 0} }},
		"its buffer is elsewhere": {"external", func(d object) { d["buffers"].([]any)[0].(object)["uri"] = "https://example.org/a.bin" }},
		"a picture is elsewhere":  {"external", func(d object) { d["images"] = []any{object{"uri": "https://example.org/a.png"}} }},
		"a picture is no picture": {"textures", func(d object) { d["images"] = []any{object{"bufferView": 0}} }},
		"it needs a decoder":      {"extension", func(d object) { d["extensionsRequired"] = []any{"KHR_draco_mesh_compression"} }},
		"it is too fine":          {"triangles", func(d object) { d["accessors"].([]any)[0].(object)["count"] = 3 * (playermodel.MaxTriangles + 1) }},
		"it has no mesh":          {"mesh", func(d object) { delete(bone(d, "body"), "mesh") }},
		"a node is its own child": {"format", func(d object) { bone(d, "body")["children"] = []any{len(d["nodes"].([]any)) - 1} }},
		"a child does not exist":  {"format", func(d object) { bone(d, "body")["children"] = []any{9999} }},
		"its eyes are too high":   {"extras", func(d object) { d["scenes"].([]any)[0].(object)["extras"] = object{"eyes": 9} }},
	} {
		d := modeltest.JSON("")
		c.spoil(d)
		var invalid *playermodel.Invalid
		if err := playermodel.Check(modeltest.Pack(d, make([]byte, 36))); !errors.As(err, &invalid) || invalid.Reason != c.reason {
			t.Errorf("%s: %v, want %s", name, err, c.reason)
		}
	}
}

// A small file may not have a viewer make a great many things.
func TestManyParts(t *testing.T) {
	check := func(change func(object)) string {
		t.Helper()
		d := modeltest.JSON("")
		change(d)
		err := playermodel.Check(modeltest.Pack(d, make([]byte, 36)))
		if err == nil {
			return ""
		}
		var invalid *playermodel.Invalid
		if !errors.As(err, &invalid) {
			t.Fatal(err)
		}
		return invalid.Reason
	}
	materials := func(n int) func(object) {
		return func(d object) { d["materials"] = slices.Repeat([]any{object{}}, n) }
	}
	mesh := func(n int) object {
		return object{"name": "part", "primitives": slices.Repeat([]any{object{"attributes": object{"POSITION": 0}}}, n)}
	}
	made := func(n int) func(object) {
		return func(d object) { d["meshes"] = append(d["meshes"].([]any), mesh(n-1)) }
	}
	// The mesh of a hundred, by itself within the limit, is shown n times.
	shown := func(n int) func(object) {
		return func(d object) {
			d["meshes"] = append(d["meshes"].([]any), mesh(100))
			for range n {
				d["nodes"] = append(d["nodes"].([]any), object{"mesh": 1})
			}
		}
	}
	for _, c := range []struct {
		name   string
		change func(object)
		want   string
	}{
		{"as many materials as there may be", materials(playermodel.MaxMaterials), ""},
		{"a material more", materials(playermodel.MaxMaterials + 1), "materials"},
		{"as many primitives as there may be", made(playermodel.MaxPrimitives), ""},
		{"a primitive more", made(playermodel.MaxPrimitives + 1), "primitives"},
		{"a mesh shown ten times", shown(10), ""},
		{"a mesh shown eleven times", shown(11), "primitives"},
	} {
		if got := check(c.change); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A file cut short, or one that is something else, is refused and never read past its end.
func TestBroken(t *testing.T) {
	file := modeltest.File("")
	for n := range file {
		if playermodel.Check(file[:n]) == nil {
			t.Fatal("accepted the first", n, "bytes")
		}
	}
	if playermodel.Check([]byte(strings.Repeat("x", 100))) == nil {
		t.Fatal("accepted text")
	}
}

func TestTextures(t *testing.T) {
	with := func(side int) error {
		var picture bytes.Buffer
		if err := png.Encode(&picture, image.NewGray(image.Rect(0, 0, side, 1))); err != nil {
			t.Fatal(err)
		}
		d := modeltest.JSON("")
		d["bufferViews"] = append(d["bufferViews"].([]any), object{"buffer": 0, "byteOffset": 36, "byteLength": picture.Len()})
		d["buffers"] = []any{object{"byteLength": 36 + picture.Len()}}
		d["images"] = []any{object{"bufferView": 1, "mimeType": "image/png"}}
		return playermodel.Check(modeltest.Pack(d, append(make([]byte, 36), picture.Bytes()...)))
	}
	if err := with(playermodel.MaxTextureSide); err != nil {
		t.Error(err)
	}
	if with(playermodel.MaxTextureSide+1) == nil {
		t.Error("accepted a picture that is too large")
	}
}

// PLAYER_MODEL_FILES names real models (separated by spaces) that must pass.
func TestRealModels(t *testing.T) {
	files := strings.Fields(os.Getenv("PLAYER_MODEL_FILES"))
	if len(files) == 0 {
		t.Skip("set PLAYER_MODEL_FILES to check real models")
	}
	for _, name := range files {
		file, err := os.ReadFile(name)
		if err == nil {
			err = playermodel.Check(file)
		}
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}
