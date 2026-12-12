package mathtex

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/tetratelabs/wazero/api"
)

type failingStackRestore struct {
	api.Function
	err error
}

func (f failingStackRestore) Call(ctx context.Context, params ...uint64) ([]uint64, error) {
	if params[0] == 16 {
		return nil, f.err
	}
	return f.Function.Call(ctx, params...)
}

func TestRenderStackRestoreFailure(t *testing.T) {
	for _, tex := range []string{"x", `\frac{`} {
		t.Run(tex, func(t *testing.T) {
			r, err := start()
			if err != nil {
				t.Fatal(err)
			}
			defer r.close()
			restoreErr := errors.New("stack restore failed")
			r.sp = failingStackRestore{r.sp, restoreErr}
			out, err := r.render(tex, false)
			var crash *crashError
			if out != "" || !errors.As(err, &crash) || !errors.Is(err, restoreErr) {
				t.Fatalf("render returned %d bytes, error %v", len(out), err)
			}
			if tex != "x" && !strings.Contains(err.Error(), "Unexpected end of input") {
				t.Fatalf("lost formula error: %v", err)
			}
		})
	}
}

func TestLayout(t *testing.T) {
	for _, tex := range []string{
		`x^2 + y^2 = z^2`, `\frac{a+b}{2}`, `\sqrt[3]{x}`, `\sum_{i=1}^{n} i = \frac{n(n+1)}{2}`, `\int_0^1 x\,dx`,
		`\lim_{x \to 0} \frac{\sin x}{x} = 1`, `\left( \frac{a}{b} \right)`, `a \le b \ne c`, `\mathbb{R}`, `\mathbf{v}`,
		`\begin{pmatrix} a & b \\ c & d \end{pmatrix}`, `f(x) = \begin{cases} 1 & x > 0 \\ 0 & x \le 0 \end{cases}`,
		`\text{面积} = \pi r^2`, `\color{red} x`, `\overline{AB}`, `\operatorname{argmax}_x f(x)`,
	} {
		for _, display := range []bool{false, true} {
			l, err := Layout(tex, display)
			if err != nil {
				t.Errorf("%q (display %v): %v", tex, display, err)
				continue
			}
			if len(l.Items) == 0 || l.Width <= 0 || l.Height <= 0 {
				t.Errorf("%q (display %v): empty layout %+v", tex, display, l)
			}
		}
	}
}

func TestLayoutItemsAndInk(t *testing.T) {
	l, err := Layout(`x + \color{red} \frac{1}{2}`, false)
	if err != nil {
		t.Fatal(err)
	}
	var glyph, line, plain, red int
	for _, it := range l.Items {
		if it.Kind == Glyph && it.Font != "" && it.Char != 0 && it.Scale > 0 {
			glyph++
		}
		if it.Kind == Line && it.Thickness > 0 {
			line++
		}
		switch {
		case it.DefaultInk:
			plain++
		case it.Color == [4]uint8{255, 0, 0, 255}:
			red++
		}
	}
	if glyph == 0 || line == 0 || plain == 0 || red == 0 {
		t.Errorf("glyph %d, line %d, plain %d, red %d items in %+v", glyph, line, plain, red, l.Items)
	}
}

func TestLayoutErrors(t *testing.T) {
	for tex, want := range map[string]string{`\frac{`: "Unexpected end of input", `\notacommand`: "Undefined control sequence"} {
		if _, err := Layout(tex, false); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: %v, want %q", tex, err, want)
		}
	}
	if _, err := Layout(`x_1`, false); err != nil {
		t.Errorf("after the errors: %v", err)
	}
}

func TestLayoutCached(t *testing.T) {
	a, err := Layout(`\alpha`, false)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := Layout(`\alpha`, false)
	c, _ := Layout(`\alpha`, true)
	if a != b || a == c {
		t.Error("not cached by TeX and mode")
	}
}

func TestUnhashed(t *testing.T) {
	for name, want := range map[string]string{
		"__wbg___wbindgen_throw_4c88d8bf264fd984": "__wbg___wbindgen_throw",
		"__wbg_get_2080c49015e35254":              "__wbg_get",
		"__wbindgen_generic_0000000000000001":     "__wbindgen_generic",
		"__wbindgen_init_externref_table":         "__wbindgen_init_externref_table",
	} {
		if got := unhashed(name); got != want {
			t.Errorf("unhashed(%q) = %q, want %q", name, got, want)
		}
	}
}
