// Package modeltest makes small .glb files that package playermodel accepts, for tests.
package modeltest

import (
	"encoding/binary"
	"encoding/json"

	"ourtaiko.dev/net/internal/playermodel"
)

// JSON is the document of a person of one triangle, whose bones are all children of the root
// where the player needs them to be. A test changes it before Pack. mark makes one unlike the
// others.
func JSON(mark string) map[string]any {
	nodes, joints := []any{}, []any{}
	for i, name := range playermodel.Bones {
		at := []any{0.0, 1.2, 0.0}
		switch name {
		case "wrist_R":
			at[0] = 0.4
		case "wrist_L":
			at[0] = -0.4
		}
		nodes = append(nodes, map[string]any{"name": name, "translation": at})
		joints = append(joints, i)
	}
	body := len(nodes)
	nodes = append(nodes, map[string]any{"name": "body", "mesh": 0, "skin": 0},
		map[string]any{"name": "root", "children": append(append([]any{}, joints...), body)})
	return map[string]any{
		"asset": map[string]any{"version": "2.0", "generator": mark},
		"scene": 0, "scenes": []any{map[string]any{"nodes": []any{body + 1}}},
		"nodes":       nodes,
		"skins":       []any{map[string]any{"joints": joints}},
		"meshes":      []any{map[string]any{"name": "skin", "primitives": []any{map[string]any{"attributes": map[string]any{"POSITION": 0}}}}},
		"accessors":   []any{map[string]any{"count": 3, "componentType": 5126, "type": "VEC3", "bufferView": 0}},
		"bufferViews": []any{map[string]any{"buffer": 0, "byteOffset": 0, "byteLength": 36}},
		"buffers":     []any{map[string]any{"byteLength": 36}},
	}
}

// Pack is a .glb of a document and its binary chunk.
func Pack(document map[string]any, bin []byte) []byte {
	text, err := json.Marshal(document)
	if err != nil {
		panic(err)
	}
	for len(text)%4 != 0 {
		text = append(text, ' ')
	}
	for len(bin)%4 != 0 {
		bin = append(bin, 0)
	}
	word := func(b []byte, n int) []byte { return binary.LittleEndian.AppendUint32(b, uint32(n)) }
	file := word(word([]byte("glTF"), 2), 12+8+len(text)+8+len(bin))
	file = append(append(word(file, len(text)), "JSON"...), text...)
	return append(append(word(file, len(bin)), "BIN\x00"...), bin...)
}

// File is a whole model that Check accepts, unlike that of another mark.
func File(mark string) []byte { return Pack(JSON(mark), make([]byte, 36)) }
