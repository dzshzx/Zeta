package agentavatar

import "testing"

func TestIndexGoldenVectors(t *testing.T) {
	cases := map[string]int{
		"actor-5": 18,
		"检查🪐":     11,
		"agent_7ffe386d-bd62-4320-8a81-90b3cb933bb2": 12,
	}
	for id, want := range cases {
		if got := Index(id); got != want {
			t.Errorf("Index(%q) = %d, want %d", id, got, want)
		}
		shape := For(id)
		wantShape := ShapeAt(want)
		if shape.Color != wantShape.Color || shape.Copies != wantShape.Copies || len(shape.Paths) != len(wantShape.Paths) {
			t.Errorf("For(%q) = %+v, want %+v", id, shape, wantShape)
		}
	}
	if got := Index(""); got != 0 {
		t.Errorf("Index(%q) = %d, want 0", "", got)
	}
}

func TestBundledCatalogIntegrity(t *testing.T) {
	render := RenderSpec()
	if render.ViewBox != 24 {
		t.Fatalf("ViewBox = %d, want 24", render.ViewBox)
	}
	if render.StrokeWidth != 0.72 {
		t.Fatalf("StrokeWidth = %v, want 0.72", render.StrokeWidth)
	}
	if render.LightFillAlpha != 0.74 || render.DarkFillAlpha != 0.9 ||
		render.LightStrokeAlpha != 0.82 || render.DarkStrokeAlpha != 0.68 {
		t.Fatalf("意外的透明度常量：%+v", render)
	}

	colors := Colors()
	if len(colors) != 11 {
		t.Fatalf("len(Colors()) = %d, want 11", len(colors))
	}
	for i, hex := range colors {
		if !isHexRGB(hex) {
			t.Errorf("colors[%d] = %q 不是合法 6 位 hex", i, hex)
		}
		if got := ColorHex(i); got != hex {
			t.Errorf("ColorHex(%d) = %q, want %q", i, got, hex)
		}
	}

	shapes := Shapes()
	if len(shapes) != 28 || ShapeCount() != 28 {
		t.Fatalf("shapes 数量 = %d / ShapeCount() = %d, want 28", len(shapes), ShapeCount())
	}
	for i, s := range shapes {
		if s.Color < 0 || s.Color >= len(colors) {
			t.Errorf("shapes[%d].Color = %d 越界", i, s.Color)
		}
		if s.Copies <= 0 {
			t.Errorf("shapes[%d].Copies = %d 应大于 0", i, s.Copies)
		}
		if len(s.Paths) == 0 {
			t.Errorf("shapes[%d].Paths 为空", i)
		}
		for j, p := range s.Paths {
			if p == "" {
				t.Errorf("shapes[%d].Paths[%d] 为空", i, j)
			}
		}
	}

	// 验证返回副本不被外部修改污染。
	colors[0] = "000000"
	shapes[0].Paths[0] = "mutated"
	if ColorHex(0) == "000000" {
		t.Error("修改 Colors() 返回值污染了内部色表")
	}
	if ShapeAt(0).Paths[0] == "mutated" {
		t.Error("修改 Shapes() 返回值污染了内部路径")
	}
}
