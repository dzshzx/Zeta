package about

import (
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/dzshzx/Zeta/hub/appversion"
	"github.com/dzshzx/Zeta/windows/internal/update"
)

// 点「源码」用浏览器打开这个版本的源码；点鸣谢里的一项打开它的主页。
func TestSourceAndCreditsOpenLinks(t *testing.T) {
	_, _, _, tt := newPage(appversion.Version{Code: 815, Name: "0.7.7-dev.3+gabc1234"}, update.Status{})
	for _, s := range []string{"源码", "abc1234", "鸣谢", "Eta", "mygo", "Go x/crypto"} {
		if !tt.HasText(s) {
			t.Errorf("no %q in %q", s, tt.Texts())
		}
	}
	if err := tt.Click("源码"); err != nil {
		t.Fatal(err)
	}
	if err := tt.Click("mygo"); err != nil {
		t.Fatal(err)
	}
	want := []string{appversion.Repo + "/tree/abc1234", "https://github.com/egoist/mygo"}
	if got := tt.OpenedURLs(); !slices.Equal(got, want) {
		t.Fatalf("打开了 %q，要 %q", got, want)
	}
}

// 鸣谢里的 Go 依赖就是仓根 go.mod 直接依赖中，Windows 桌面版或 zeta-helper 实际链接的第三方模块
// （只给独立命令行工具 cmd/ 用的不进桌面版鸣谢）：加了、去掉一个而鸣谢没跟着改，这里失败。
// COUI 2 那一项靠图标还照搬着 coui-icons，图标换掉时也失败。
func TestCreditsMatchGoMod(t *testing.T) {
	data, err := os.ReadFile("../../../../go.mod")
	if err != nil {
		t.Fatal(err)
	}
	linkedByApp := readAllowlists(t, "../../../go-deps-allowlist.txt", "../../../../helper/go-deps-allowlist.txt")
	var direct []string
	for _, m := range directRequires(string(data)) {
		if linkedByApp[m] {
			direct = append(direct, m)
		}
	}
	if len(direct) == 0 {
		t.Fatal("go.mod 里没读出直接依赖")
	}
	var listed []string
	for _, c := range credits {
		if c.module != "" {
			listed = append(listed, c.module)
		}
	}
	slices.Sort(direct)
	slices.Sort(listed)
	if !slices.Equal(direct, listed) {
		t.Errorf("go.mod 直接依赖 %q，鸣谢列的是 %q", direct, listed)
	}
	icons, err := os.ReadFile("../widget/icons.go")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(icons), "coui-icons") {
		t.Error("widget/icons.go 不再提 coui-icons：图标不照搬 COUI 2 了的话，鸣谢里去掉 COUI 2 这一项")
	}
}

func readAllowlists(t *testing.T, paths ...string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	for _, p := range paths {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(b), "\n") {
			line = strings.TrimSpace(line)
			if line != "" && !strings.HasPrefix(line, "#") {
				out[line] = true
			}
		}
	}
	return out
}

// directRequires 是 go.mod 的 require 块里直接依赖的第三方模块（不带 // indirect 的行）。
func directRequires(gomod string) []string {
	var out []string
	in := false
	for _, line := range strings.Split(gomod, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "require (":
			in = true
		case line == ")":
			in = false
		case in && line != "" && !strings.Contains(line, "// indirect"):
			out = append(out, strings.Fields(line)[0])
		}
	}
	return out
}
