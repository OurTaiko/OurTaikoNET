// Package playermodel says whether a file is a model that can strike the drum in the chart
// player's virtual hands (OTView, hands/README.md there says how one is built): a self-contained
// .glb with the skeleton the player moves. It is judged by its structure, so that what a browser
// would refuse, or fetch from elsewhere, is refused at the upload.
package playermodel

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"image"
	_ "image/jpeg" // the pictures a model may have
	_ "image/png"
	"math"
	"slices"
	"strings"

	_ "golang.org/x/image/webp"
)

const (
	// MaxBytes is the largest file. Whoever watches a play with virtual hands fetches it.
	MaxBytes = 8 << 20
	// MaxTriangles, MaxTextures and MaxTextureSide keep it drawable on a phone.
	MaxTriangles   = 150_000
	MaxTextures    = 32
	MaxTextureSide = 4096

	// These bound what a small file can have a viewer do. The game holds a model to the same
	// (GlbContent) and shows its default person for one that has more, so they change together.
	// A material takes a few bytes of a file, and primitives may share their vertices.
	MaxMaterials  = 256
	MaxPrimitives = 1024
	// MaxJoints is of all skins together.
	MaxJoints = 16_384
	MaxJSON   = 2 << 20
	// MaxRead is how many bytes the numbers and pictures may be that the game takes out of the
	// file, each number as four bytes and each accessor once.
	MaxRead = 64 << 20
)

// Bones are the bones the player moves (OTView's personBones).
var Bones = bones()

func bones() []string {
	names := []string{"spine04", "spine03", "spine02", "spine01", "neck01", "neck02", "head"}
	for _, side := range []string{"_L", "_R"} {
		for _, name := range []string{"upperarm01", "upperarm02", "lowerarm01", "lowerarm02", "wrist", "metacarpal1", "metacarpal2", "metacarpal3", "metacarpal4"} {
			names = append(names, name+side)
		}
		for finger := 1; finger <= 5; finger++ {
			for joint := 1; joint <= 3; joint++ {
				names = append(names, fmt.Sprintf("finger%d-%d%s", finger, joint, side))
			}
		}
	}
	return names
}

// The glTF extensions the player reads without a decoder of their own.
var extensions = []string{
	"EXT_texture_webp", "KHR_materials_clearcoat", "KHR_materials_emissive_strength", "KHR_materials_ior", "KHR_materials_sheen",
	"KHR_materials_specular", "KHR_materials_unlit", "KHR_mesh_quantization", "KHR_texture_transform",
}

// Invalid is what is wrong with a file. Reason is one word of it for a program; the rest is for
// whoever made the file.
type Invalid struct{ Reason, Message string }

func (e *Invalid) Error() string { return e.Message }

func invalid(reason, format string, args ...any) error {
	return &Invalid{reason, fmt.Sprintf(format, args...)}
}

type node struct {
	Name        string          `json:"name"`
	Children    []int           `json:"children"`
	Mesh        *int            `json:"mesh"`
	Rotation    []float64       `json:"rotation"`
	Scale       []float64       `json:"scale"`
	Matrix      []float64       `json:"matrix"`
	Translation []float64       `json:"translation"`
	Extras      json.RawMessage `json:"extras"`
}

type mesh struct {
	Name       string          `json:"name"`
	Primitives []primitive     `json:"primitives"`
	Extras     json.RawMessage `json:"extras"`
}

type primitive struct {
	Mode       *int             `json:"mode"`
	Indices    *int             `json:"indices"`
	Material   *int             `json:"material"`
	Attributes map[string]int   `json:"attributes"`
	Targets    []map[string]int `json:"targets"`
}

type document struct {
	Asset struct {
		Version string `json:"version"`
	} `json:"asset"`
	ExtensionsRequired []string `json:"extensionsRequired"`
	Scene              int      `json:"scene"`
	Scenes             []struct {
		Nodes  []int           `json:"nodes"`
		Extras json.RawMessage `json:"extras"`
	} `json:"scenes"`
	Nodes     []node     `json:"nodes"`
	Meshes    []mesh     `json:"meshes"`
	Materials []material `json:"materials"`
	Textures  []texture  `json:"textures"`
	Samplers  []struct {
		WrapS int `json:"wrapS"`
		WrapT int `json:"wrapT"`
	} `json:"samplers"`
	Skins []struct {
		Joints              []int `json:"joints"`
		InverseBindMatrices *int  `json:"inverseBindMatrices"`
	} `json:"skins"`
	Accessors []struct {
		Count int    `json:"count"`
		Type  string `json:"type"`
	} `json:"accessors"`
	Buffers []struct {
		URI        *string `json:"uri"`
		ByteLength int     `json:"byteLength"`
	} `json:"buffers"`
	BufferViews []struct {
		Buffer     int `json:"buffer"`
		ByteOffset int `json:"byteOffset"`
		ByteLength int `json:"byteLength"`
	} `json:"bufferViews"`
	Images []struct {
		URI        *string `json:"uri"`
		BufferView *int    `json:"bufferView"`
	} `json:"images"`

	// inScene is which nodes the scene has, once stands has gone through them.
	inScene []bool
}

// Check is nil for a model the player can use, else an *Invalid.
func Check(file []byte) error {
	if len(file) > MaxBytes {
		return invalid("size", "模型不能超过 %d MiB", MaxBytes>>20)
	}
	d, bin, err := read(file)
	if err != nil {
		return err
	}
	for _, name := range d.ExtensionsRequired {
		if !slices.Contains(extensions, name) {
			return invalid("extension", "不支持 glTF 扩展 %s（不能用 Draco、Meshopt、KTX2 压缩）", name)
		}
	}
	if err = d.contained(bin); err != nil {
		return err
	}
	if err = d.light(); err != nil {
		return err
	}
	if err = d.stands(); err != nil {
		return err
	}
	return d.quick()
}

// read takes the file apart: its JSON, and its binary chunk.
func read(file []byte) (*document, []byte, error) {
	broken := invalid("format", "不是 glTF 2.0 的 .glb 文件，或文件不完整")
	word := func(at int) int { return int(binary.LittleEndian.Uint32(file[at:])) }
	if len(file) < 20 || string(file[:4]) != "glTF" || word(4) != 2 || word(8) != len(file) || string(file[16:20]) != "JSON" {
		return nil, nil, broken
	}
	if word(12) > MaxJSON {
		return nil, nil, invalid("json", "模型的结构描述（JSON）不能超过 %d MiB", MaxJSON>>20)
	}
	end := 20 + word(12)
	if end > len(file) {
		return nil, nil, broken
	}
	var d document
	if json.Unmarshal(file[20:end], &d) != nil || d.Asset.Version != "2.0" || d.Scene < 0 || d.Scene >= len(d.Scenes) {
		return nil, nil, broken
	}
	if len(file) < end+8 || string(file[end+4:end+8]) != "BIN\x00" || end+8+word(end) > len(file) {
		return nil, nil, broken
	}
	return &d, file[end+8 : end+8+word(end)], nil
}

// contained is whether everything the model needs is in the file: one that names an address
// would have every viewer's browser ask there.
func (d *document) contained(bin []byte) error {
	outside := invalid("external", "模型的数据和贴图都要放在 .glb 文件里，不能引用外部文件")
	for i, b := range d.Buffers {
		if b.URI != nil || i > 0 {
			return outside
		}
		if b.ByteLength < 0 || b.ByteLength > len(bin) {
			return invalid("format", "模型的数据不完整")
		}
	}
	if len(d.Images) > MaxTextures {
		return invalid("textures", "贴图不能超过 %d 张", MaxTextures)
	}
	for i, picture := range d.Images {
		if picture.URI != nil || picture.BufferView == nil {
			return outside
		}
		if *picture.BufferView < 0 || *picture.BufferView >= len(d.BufferViews) {
			return invalid("format", "模型的数据不完整")
		}
		v := d.BufferViews[*picture.BufferView]
		if v.Buffer != 0 || v.ByteOffset < 0 || v.ByteLength < 0 || v.ByteOffset > len(bin) || v.ByteLength > len(bin)-v.ByteOffset {
			return invalid("format", "模型的数据不完整")
		}
		size, _, err := image.DecodeConfig(bytes.NewReader(bin[v.ByteOffset : v.ByteOffset+v.ByteLength]))
		if err != nil {
			return invalid("textures", "第 %d 张贴图不是 PNG、JPEG 或 WebP", i+1)
		}
		if size.Width > MaxTextureSide || size.Height > MaxTextureSide {
			return invalid("textures", "第 %d 张贴图是 %d×%d，边长不能超过 %d", i+1, size.Width, size.Height, MaxTextureSide)
		}
	}
	return nil
}

var tooManyPrimitives = invalid("primitives", "网格的图元（primitive）不能超过 %d 个，同一网格每用一次都算；请合并使用同一材质的部分", MaxPrimitives)

// light is whether it has a mesh, and no more of it than can be drawn, nor of what it is made of.
func (d *document) light() error {
	if len(d.Materials) > MaxMaterials {
		return invalid("materials", "材质不能超过 %d 个，现在有 %d 个", MaxMaterials, len(d.Materials))
	}
	joints, primitives, triangles := 0, 0, 0
	for _, s := range d.Skins {
		if joints += len(s.Joints); joints > MaxJoints {
			return invalid("joints", "所有蒙皮的关节合计不能超过 %d 个", MaxJoints)
		}
	}
	for _, m := range d.Meshes {
		if primitives += len(m.Primitives); primitives > MaxPrimitives {
			return tooManyPrimitives
		}
	}
	for _, n := range d.Nodes {
		if n.Mesh == nil {
			continue
		}
		if *n.Mesh < 0 || *n.Mesh >= len(d.Meshes) {
			return invalid("format", "模型的数据不完整")
		}
		for _, p := range d.Meshes[*n.Mesh].Primitives {
			if p.Mode != nil && *p.Mode != 4 {
				return invalid("mesh", "网格只能由三角形组成")
			}
			at, ok := p.Attributes["POSITION"]
			if p.Indices != nil {
				at = *p.Indices
			}
			if !ok || at < 0 || at >= len(d.Accessors) || d.Accessors[at].Count < 0 {
				return invalid("format", "模型的数据不完整")
			}
			if triangles += d.Accessors[at].Count / 3; triangles > MaxTriangles {
				return invalid("triangles", "三角形不能超过 %d 个", MaxTriangles)
			}
		}
	}
	if triangles == 0 || len(d.Skins) == 0 {
		return invalid("mesh", "模型里没有蒙皮的网格")
	}
	return nil
}

type place [3]float64

// stands is whether its skeleton is the one the player moves, upright on the floor and facing
// the drum.
func (d *document) stands() error {
	joints, named := map[int]bool{}, map[string]int{}
	for _, s := range d.Skins {
		for _, j := range s.Joints {
			joints[j] = true
		}
	}
	// The player finds a bone by its name, so nothing else may have it.
	for _, n := range d.Nodes {
		named[n.Name]++
	}
	for _, m := range d.Meshes {
		named[m.Name]++
	}
	at, turned := map[string]place{}, map[string]bool{}
	seen := make([]bool, len(d.Nodes))
	d.inScene = seen
	type step struct {
		node   int
		at     place
		turned bool
	}
	var queue []step
	for _, n := range d.Scenes[d.Scene].Nodes {
		queue = append(queue, step{node: n})
	}
	for len(queue) > 0 {
		s := queue[0]
		queue = queue[1:]
		// A node has one parent: the nodes are a tree.
		if s.node < 0 || s.node >= len(d.Nodes) || seen[s.node] {
			return invalid("format", "模型的节点结构不对")
		}
		seen[s.node] = true
		n := d.Nodes[s.node]
		move, turns, ok := n.moves()
		if !ok {
			return invalid("format", "模型的节点结构不对")
		}
		for k := range s.at {
			s.at[k] += move[k]
		}
		s.turned = s.turned || turns
		if joints[s.node] {
			at[n.Name], turned[n.Name] = s.at, s.turned
		}
		for _, child := range n.Children {
			queue = append(queue, step{child, s.at, s.turned})
		}
	}
	var missing, twice, bent []string
	for _, name := range Bones {
		switch _, ok := at[name]; {
		case !ok:
			missing = append(missing, name)
		case named[name] > 1:
			twice = append(twice, name)
		case turned[name]:
			bent = append(bent, name)
		}
	}
	if len(missing) > 0 {
		return invalid("bones", "缺少骨骼：%s", some(missing))
	}
	if len(twice) > 0 {
		return invalid("bones", "这些骨骼的名字和别的节点或网格重复：%s", some(twice))
	}
	if len(bent) > 0 {
		return invalid("rest", "骨骼（以及它们的上级节点）静止时不能有旋转或缩放：%s", some(bent))
	}
	if up := at["head"][1]; up < 0.3 || up > 2.5 {
		return invalid("height", "头的骨骼高度是 %.2f 米，应在 0.3–2.5 米之间（单位是米，脚底在 y = 0）", up)
	}
	if at["wrist_R"][0] <= at["wrist_L"][0] {
		return invalid("facing", "模型要面朝 −Z（右手在 +X 一侧）")
	}
	return d.says()
}

// says is whether what the scene says of itself (extras) is within reason.
func (d *document) says() error {
	raw := d.Scenes[d.Scene].Extras
	if len(raw) == 0 {
		return nil
	}
	var extras struct {
		Away *float64 `json:"away"`
		Eyes *float64 `json:"eyes"`
	}
	if json.Unmarshal(raw, &extras) != nil {
		return invalid("extras", "场景 extras 的 away、eyes 要是数字")
	}
	if a := extras.Away; a != nil && (*a < 0.2 || *a > 1) {
		return invalid("extras", "场景 extras 的 away 应在 0.2–1 米之间")
	}
	if e := extras.Eyes; e != nil && (*e < 0.3 || *e > 2.5) {
		return invalid("extras", "场景 extras 的 eyes 应在 0.3–2.5 米之间")
	}
	return nil
}

// moves is where a node is from its parent, and whether it is turned or scaled there.
func (n node) moves() (at place, turns, ok bool) {
	near := func(values, want []float64) bool {
		for i, v := range values {
			if math.Abs(v-want[i]) > 1e-3 {
				return false
			}
		}
		return true
	}
	if n.Matrix != nil {
		if len(n.Matrix) != 16 {
			return at, false, false
		}
		copy(at[:], n.Matrix[12:15])
		return at, !near(n.Matrix[:12], []float64{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0}), true
	}
	if n.Translation != nil && copy(at[:], n.Translation) != 3 || n.Rotation != nil && len(n.Rotation) != 4 || n.Scale != nil && len(n.Scale) != 3 {
		return at, false, false
	}
	still := n.Rotation == nil || near(n.Rotation[:3], []float64{0, 0, 0})
	return at, !still || !near(n.Scale, []float64{1, 1, 1}), true
}

// some names the first few of a list.
func some(names []string) string {
	const most = 8
	if len(names) <= most {
		return strings.Join(names, "、")
	}
	return fmt.Sprintf("%s 等 %d 根", strings.Join(names[:most], "、"), len(names))
}
