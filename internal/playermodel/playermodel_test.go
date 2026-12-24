package playermodel_test

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"maps"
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

// A small file may not have a viewer do a great deal. The limits are the game's as well
// (PersonModelTests), and so is what counts.
func TestWhatTakesTooMuch(t *testing.T) {
	add := func(d object, list string, items ...any) int {
		have, _ := d[list].([]any)
		d[list] = append(have, items...)
		return len(have)
	}
	parts := func(d object) []any { return d["meshes"].([]any)[0].(object)["primitives"].([]any) }
	repeat := func(d object, times int) {
		d["meshes"].([]any)[0].(object)["primitives"] = slices.Repeat(parts(d), times)
	}
	attributes := func(d object) object { return parts(d)[0].(object)["attributes"].(object) }
	numbers := func(d object, count int, kind string) int {
		return add(d, "accessors", object{"count": count, "componentType": 5126, "type": kind})
	}
	// The mesh on another node, in the scene or outside of it.
	hang := func(d object, inScene bool) {
		at := add(d, "nodes", object{"mesh": 0})
		if inScene {
			scene := d["scenes"].([]any)[0].(object)
			scene["nodes"] = append(scene["nodes"].([]any), at)
		}
	}
	picture := func(size int) []byte {
		var file bytes.Buffer
		if err := png.Encode(&file, image.NewGray(image.Rect(0, 0, 1, 1))); err != nil {
			t.Fatal(err)
		}
		return append(file.Bytes(), make([]byte, size-file.Len())...)
	}
	// A mebibyte of picture, on the mesh's material as its colour so many ways of wrapping.
	const mebi = 1 << 20
	wraps := []any{object{}, object{"wrapS": 33071}, object{"wrapT": 33071}, object{"wrapS": 33648}}
	pictured := func(d object, ways int) {
		view := add(d, "bufferViews", object{"buffer": 0, "byteOffset": 36, "byteLength": mebi})
		d["buffers"] = []any{object{"byteLength": 36 + mebi}}
		d["images"] = []any{object{"bufferView": view, "mimeType": "image/png"}}
		d["samplers"] = wraps
		first := parts(d)[0].(object)
		var all []any
		for way := range ways {
			add(d, "textures", object{"source": 0, "sampler": way})
			part := maps.Clone(first)
			part["material"] = add(d, "materials", object{"pbrMetallicRoughness": object{"baseColorTexture": object{"index": way}}})
			all = append(all, part)
		}
		d["meshes"].([]any)[0].(object)["primitives"] = all
	}
	// What the model has read of it anyway is 36 bytes of positions.
	const rest = playermodel.MaxRead/4 - 9
	bones := len(playermodel.Bones)

	for _, c := range []struct {
		name   string
		change func(object)
		want   string
	}{
		{"256 materials", func(d object) { add(d, "materials", slices.Repeat([]any{object{}}, playermodel.MaxMaterials)...) }, ""},
		{"a material more", func(d object) { add(d, "materials", slices.Repeat([]any{object{}}, playermodel.MaxMaterials+1)...) }, "materials"},

		{"1024 primitives", func(d object) { repeat(d, playermodel.MaxPrimitives) }, ""},
		{"a primitive more", func(d object) { repeat(d, playermodel.MaxPrimitives+1) }, "primitives"},
		{"a primitive more in a mesh nothing shows", func(d object) {
			add(d, "meshes", object{"primitives": slices.Repeat(parts(d), playermodel.MaxPrimitives)})
		}, "primitives"},
		{"512 on two nodes", func(d object) { repeat(d, 512); hang(d, true) }, ""},
		{"513 on two nodes", func(d object) { repeat(d, 513); hang(d, true) }, "primitives"},
		{"513 on two nodes, one of them not in the scene", func(d object) { repeat(d, 513); hang(d, false) }, ""},

		{"16384 joints", func(d object) {
			add(d, "skins", object{"joints": slices.Repeat([]any{0}, playermodel.MaxJoints-bones)})
		}, ""},
		{"a joint more", func(d object) {
			add(d, "skins", object{"joints": slices.Repeat([]any{0}, playermodel.MaxJoints-bones+1)})
		}, "joints"},

		{"64 MiB of numbers", func(d object) { attributes(d)["COLOR_0"] = numbers(d, rest, "SCALAR") }, ""},
		{"a number more", func(d object) { attributes(d)["COLOR_0"] = numbers(d, rest+1, "SCALAR") }, "data"},
		{"a count beyond all sense", func(d object) { attributes(d)["COLOR_0"] = numbers(d, 1<<62, "MAT4") }, "data"},
		{"a million points that all primitives share", func(d object) {
			attributes(d)["NORMAL"] = numbers(d, 1_000_000, "VEC3")
			repeat(d, playermodel.MaxPrimitives)
		}, ""},
		{"six times a million points", func(d object) {
			first := parts(d)[0].(object)
			var all []any
			for range 6 {
				all = append(all, object{"attributes": object{"POSITION": 0, "NORMAL": numbers(d, 1_000_000, "VEC3")}})
			}
			d["meshes"].([]any)[0].(object)["primitives"] = append(all, first)
		}, "data"},
		{"numbers nothing reads", func(d object) {
			numbers(d, rest+1, "SCALAR")
			attributes(d)["TEXCOORD_1"] = numbers(d, rest+1, "VEC2")
			attributes(d)["JOINTS_0"] = numbers(d, rest+1, "VEC4")
			add(d, "meshes", object{"primitives": []any{object{"attributes": object{"POSITION": numbers(d, rest+1, "VEC3")}}}})
			parts(d)[0].(object)["targets"] = []any{object{"POSITION": numbers(d, rest+1, "VEC3")}}
		}, ""},
		{"joints with their weights", func(d object) {
			attributes(d)["JOINTS_0"], attributes(d)["WEIGHTS_0"] = numbers(d, 3, "VEC4"), numbers(d, rest+1, "VEC4")
		}, "data"},
		{"the coordinates of its picture", func(d object) {
			attributes(d)["TEXCOORD_1"] = numbers(d, rest+1, "VEC2")
			add(d, "textures", object{})
			parts(d)[0].(object)["material"] = add(d, "materials", object{"pbrMetallicRoughness": object{"baseColorTexture": object{"index": 0, "texCoord": 0, "extensions": object{"KHR_texture_transform": object{"texCoord": 1}}}}})
		}, "data"},
		{"how the eyes close", func(d object) {
			d["meshes"].([]any)[0].(object)["extras"] = object{"targetNames": []any{"smile", "blink"}}
			parts(d)[0].(object)["targets"] = []any{object{}, object{"POSITION": numbers(d, rest+1, "VEC3")}}
		}, "data"},
		{"the matrices of a skin", func(d object) {
			d["skins"].([]any)[0].(object)["inverseBindMatrices"] = numbers(d, rest+1, "MAT4")
		}, "data"},
		{"numbers that are not there", func(d object) { attributes(d)["NORMAL"] = 99 }, "format"},
		{"a material that is not there", func(d object) { parts(d)[0].(object)["material"] = 0 }, "format"},

		{"a picture beside the numbers", func(d object) {
			pictured(d, 1)
			attributes(d)["COLOR_0"] = numbers(d, rest-mebi/4, "SCALAR")
		}, ""},
		{"a number more beside it", func(d object) {
			pictured(d, 1)
			attributes(d)["COLOR_0"] = numbers(d, rest-mebi/4+1, "SCALAR")
		}, "data"},
		{"a picture wrapped in four ways", func(d object) {
			pictured(d, 4)
			attributes(d)["COLOR_0"] = numbers(d, rest-mebi, "SCALAR")
		}, ""},
		{"a number more beside that", func(d object) {
			pictured(d, 4)
			attributes(d)["COLOR_0"] = numbers(d, rest-mebi+1, "SCALAR")
		}, "data"},
	} {
		d := modeltest.JSON("")
		c.change(d)
		reason := ""
		var invalid *playermodel.Invalid
		if err := playermodel.Check(modeltest.Pack(d, append(make([]byte, 36), picture(mebi)...))); errors.As(err, &invalid) {
			reason = invalid.Reason
		}
		if reason != c.want {
			t.Errorf("%s: %q, want %q", c.name, reason, c.want)
		}
	}

	// The JSON is as long as it may be, and four bytes longer.
	short := len(modeltest.File("")) - 20 - 8 - 36
	for more, want := range map[int]bool{0: true, 4: false} {
		if err := playermodel.Check(modeltest.File(strings.Repeat(" ", playermodel.MaxJSON-short+more))); (err == nil) != want {
			t.Errorf("%d bytes over: %v", more, err)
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
