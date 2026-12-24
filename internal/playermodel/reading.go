package playermodel

import (
	"encoding/json"
	"fmt"
)

type textureUse struct {
	Index      int `json:"index"`
	TexCoord   int `json:"texCoord"`
	Extensions struct {
		Transform struct {
			TexCoord *int `json:"texCoord"`
		} `json:"KHR_texture_transform"`
	} `json:"extensions"`
}

// set is which of a mesh's texture coordinates place the picture.
func (t *textureUse) set() int {
	switch {
	case t == nil:
		return 0
	case t.Extensions.Transform.TexCoord != nil:
		return *t.Extensions.Transform.TexCoord
	}
	return t.TexCoord
}

type material struct {
	Surface struct {
		BaseColorTexture *textureUse `json:"baseColorTexture"`
	} `json:"pbrMetallicRoughness"`
	EmissiveFactor  []float64   `json:"emissiveFactor"`
	EmissiveTexture *textureUse `json:"emissiveTexture"`
}

type texture struct {
	Source     *int `json:"source"`
	Sampler    *int `json:"sampler"`
	Extensions struct {
		WebP struct {
			Source *int `json:"source"`
		} `json:"EXT_texture_webp"`
	} `json:"extensions"`
}

// The components of an element of an accessor, by its type.
var components = map[string]int{"SCALAR": 1, "VEC2": 2, "VEC3": 3, "VEC4": 4, "MAT2": 4, "MAT3": 9, "MAT4": 16}

// reading adds up what the game reads of a model, as its GlbContent does: what nothing in the scene
// uses is left alone, and what several use is read once.
type reading struct {
	d     *document
	bytes int
	// Accessors are read as floats or as whole numbers, and a picture for each way it is wrapped.
	floats, ints map[int]bool
	pictures     map[picture]bool
	err          error
}

type picture struct{ source, wrapS, wrapT int }

func (r *reading) broken() {
	if r.err == nil {
		r.err = invalid("format", "模型的数据不完整")
	}
}

func (r *reading) take(bytes int) {
	if r.bytes += bytes; r.err == nil && r.bytes > MaxRead {
		r.err = invalid("data", "模型用到的顶点数据和贴图解出来合计不能超过 %d MiB", MaxRead>>20)
	}
}

func (r *reading) accessor(known map[int]bool, i int) {
	if r.err != nil || known[i] {
		return
	}
	if i < 0 || i >= len(r.d.Accessors) {
		r.broken()
		return
	}
	known[i] = true
	a := r.d.Accessors[i]
	width := components[a.Type]
	if a.Count < 0 || width == 0 {
		r.broken()
		return
	}
	// No count that would be too much by itself is multiplied.
	r.take(4 * width * min(a.Count, MaxRead))
}

// texture is a picture a material uses.
func (r *reading) texture(use *textureUse) {
	if r.err != nil || use == nil {
		return
	}
	if use.Index < 0 || use.Index >= len(r.d.Textures) {
		r.broken()
		return
	}
	t := r.d.Textures[use.Index]
	source := t.Extensions.WebP.Source
	if source == nil {
		source = t.Source
	}
	if source == nil || *source < 0 {
		return
	}
	p := picture{source: *source}
	if t.Sampler != nil {
		if *t.Sampler < 0 || *t.Sampler >= len(r.d.Samplers) {
			r.broken()
			return
		}
		p.wrapS, p.wrapT = wrap(r.d.Samplers[*t.Sampler].WrapS), wrap(r.d.Samplers[*t.Sampler].WrapT)
	}
	if p.source >= len(r.d.Images) {
		r.broken()
		return
	}
	if !r.pictures[p] {
		r.pictures[p] = true
		// contained has made sure of the view.
		r.take(r.d.BufferViews[*r.d.Images[p.source].BufferView].ByteLength)
	}
}

// wrap is how a picture goes on beyond its edge: clamped or mirrored; anything else repeats it.
func wrap(mode int) int {
	if mode == 33071 || mode == 33648 {
		return mode
	}
	return 0
}

func (r *reading) primitive(p primitive, blink int) {
	attribute := func(known map[int]bool, name string) {
		if at, ok := p.Attributes[name]; ok {
			r.accessor(known, at)
		}
	}
	if p.Indices != nil {
		r.accessor(r.ints, *p.Indices)
	}
	set := 0
	if p.Material != nil && *p.Material >= 0 {
		set = r.d.Materials[*p.Material].Surface.BaseColorTexture.set()
	}
	for _, name := range []string{"POSITION", "NORMAL", fmt.Sprintf("TEXCOORD_%d", set), "COLOR_0"} {
		attribute(r.floats, name)
	}
	_, joints := p.Attributes["JOINTS_0"]
	_, weights := p.Attributes["WEIGHTS_0"]
	if joints && weights {
		attribute(r.ints, "JOINTS_0")
		attribute(r.floats, "WEIGHTS_0")
	}
	if blink >= 0 && blink < len(p.Targets) {
		if at, ok := p.Targets[blink]["POSITION"]; ok {
			r.accessor(r.floats, at)
		}
	}
}

// blink is which of a mesh's morph targets closes the eyes, the only one the game reads; -1: none.
func (m mesh) blink() int {
	var extras struct {
		TargetNames []string `json:"targetNames"`
	}
	at := -1
	if len(m.Extras) > 0 && json.Unmarshal(m.Extras, &extras) == nil {
		for i, name := range extras.TargetNames {
			if name == "blink" {
				at = i
			}
		}
	}
	return at
}

// quick is whether the scene shows no more primitives than MaxPrimitives, a mesh counting on each
// node that has it, and needs no more than MaxRead read for it.
func (d *document) quick() error {
	r := &reading{d: d, floats: map[int]bool{}, ints: map[int]bool{}, pictures: map[picture]bool{}}
	for _, s := range d.Skins {
		if s.InverseBindMatrices != nil {
			r.accessor(r.floats, *s.InverseBindMatrices)
		}
	}
	shown, meshes, materials := 0, map[int]bool{}, map[int]bool{}
	for i, n := range d.Nodes {
		if n.Mesh == nil || !d.inScene[i] {
			continue
		}
		m := d.Meshes[*n.Mesh]
		if shown += len(m.Primitives); shown > MaxPrimitives {
			return tooManyPrimitives
		}
		if meshes[*n.Mesh] {
			continue
		}
		meshes[*n.Mesh] = true
		blink := m.blink()
		for _, p := range m.Primitives {
			if p.Material != nil && *p.Material >= 0 {
				if *p.Material >= len(d.Materials) {
					r.broken()
					return r.err
				}
				if !materials[*p.Material] {
					materials[*p.Material] = true
					used := d.Materials[*p.Material]
					r.texture(used.Surface.BaseColorTexture)
					if len(used.EmissiveFactor) == 3 {
						r.texture(used.EmissiveTexture)
					}
				}
			}
			r.primitive(p, blink)
		}
	}
	return r.err
}
