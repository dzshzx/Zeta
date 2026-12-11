package hostlink

import (
	"testing"
	"time"
)

func saveAndRestoreLocalTimeZone(t *testing.T) {
	t.Helper()
	orig := time.Local
	t.Cleanup(func() { time.Local = orig })
}

func TestLocalTimeZoneEnvPriorityAndFormats(t *testing.T) {
	saveAndRestoreLocalTimeZone(t)
	// 故意将 time.Local 置为匿名本地时区，验证 TZ 环境变量优先级最高且原样透传多格式时区。
	time.Local = time.FixedZone("Local", 0)

	cases := []struct {
		name string
		tz   string
	}{
		{name: "IANA上海", tz: "Asia/Shanghai"},
		{name: "IANA纽约", tz: "America/New_York"},
		{name: "IANA伦敦", tz: "Europe/London"},
		{name: "IANA_UTC", tz: "UTC"},
		{name: "POSIX_CST-8", tz: "CST-8"},
		{name: "POSIX_UTC0", tz: "UTC0"},
		{name: "POSIX_EST5EDT", tz: "EST5EDT"},
		{name: "POSIX尖括号东八区", tz: "<+08>-8"},
		{name: "POSIX尖括号半小时", tz: "<+0530>-5:30"},
		{name: "POSIX尖括号45分", tz: "<+0545>-5:45"},
		{name: "POSIX尖括号负半小时", tz: "<-0330>3:30"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TZ", tc.tz)
			if got := LocalTimeZone(); got != tc.tz {
				t.Fatalf("LocalTimeZone() with TZ=%q = %q, want %q", tc.tz, got, tc.tz)
			}
		})
	}
}

func TestLocalTimeZoneFromTimeLocalAndFallback(t *testing.T) {
	saveAndRestoreLocalTimeZone(t)

	// TZ 为空时优先使用 time.Local.String() 提供的具名 IANA 或 POSIX 时区。
	namedCases := []struct {
		name string
		loc  func(t *testing.T) *time.Location
		want string
	}{
		{
			name: "Asia/Shanghai",
			loc:  func(t *testing.T) *time.Location { return mustLoadLocation(t, "Asia/Shanghai") },
			want: "Asia/Shanghai",
		},
		{
			name: "America/New_York",
			loc:  func(t *testing.T) *time.Location { return mustLoadLocation(t, "America/New_York") },
			want: "America/New_York",
		},
		{
			name: "Asia/Kolkata",
			loc:  func(t *testing.T) *time.Location { return mustLoadLocation(t, "Asia/Kolkata") },
			want: "Asia/Kolkata",
		},
		{
			name: "Asia/Kathmandu",
			loc:  func(t *testing.T) *time.Location { return mustLoadLocation(t, "Asia/Kathmandu") },
			want: "Asia/Kathmandu",
		},
		{
			name: "UTC",
			loc:  func(*testing.T) *time.Location { return time.UTC },
			want: "UTC",
		},
		{
			name: "POSIX_CST-8",
			loc:  func(*testing.T) *time.Location { return time.FixedZone("CST-8", 8*3600) },
			want: "CST-8",
		},
		{
			name: "POSIX_EST5EDT",
			loc:  func(*testing.T) *time.Location { return time.FixedZone("EST5EDT", -5*3600) },
			want: "EST5EDT",
		},
	}
	for _, tc := range namedCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("TZ", "")
			time.Local = tc.loc(t)
			if got := LocalTimeZone(); got != tc.want {
				t.Fatalf("LocalTimeZone() = %q, want %q", got, tc.want)
			}
		})
	}

	// TZ 为空且 time.Local 名为 "Local" 或空串时：取系统时区的 IANA 名字（systemZoneName），拿不到才回退 posixZone。
	for _, anon := range []*time.Location{
		time.FixedZone("Local", 8*3600),
		time.FixedZone("", 5*3600+2700),
	} {
		assertAnonymousFallback(t, anon)
	}
}

func assertAnonymousFallback(t *testing.T, anon *time.Location) {
	t.Helper()
	t.Setenv("TZ", "")
	time.Local = anon
	got := LocalTimeZone()
	if got == "" {
		t.Fatalf("LocalTimeZone() fallback for %q returned empty string", anon.String())
	}
	if want := systemZoneName(); want != "" {
		if got != want {
			t.Fatalf("LocalTimeZone() = %q, want %q from the system time zone", got, want)
		}
		return
	}
	if want := posixZone(time.Now()); got != want {
		t.Fatalf("LocalTimeZone() fallback = %q, want %q", got, want)
	}
}

// 换掉 systemZoneName，在各平台上都走到两条分支：系统给了名字就原样交出，没给才退回 posixZone。
func TestLocalTimeZoneSystemZoneOrPosix(t *testing.T) {
	saveAndRestoreLocalTimeZone(t)
	orig := systemZoneName
	t.Cleanup(func() { systemZoneName = orig })
	t.Setenv("TZ", "")
	for _, anon := range []*time.Location{
		time.FixedZone("Local", 8*3600),
		time.FixedZone("", 5*3600+2700),
	} {
		time.Local = anon
		for _, sys := range []string{"Asia/Shanghai", ""} {
			systemZoneName = func() string { return sys }
			want := sys
			if want == "" {
				want = posixZone(time.Now())
			}
			if got := LocalTimeZone(); got != want {
				t.Fatalf("time.Local=%q systemZoneName()=%q: LocalTimeZone() = %q, want %q", anon, sys, got, want)
			}
		}
	}
}

func TestOrLocalTimeZone(t *testing.T) {
	saveAndRestoreLocalTimeZone(t)
	time.Local = time.FixedZone("Local", 0)

	t.Setenv("TZ", "Asia/Tokyo")
	if got := orLocalTimeZone("CST-8"); got != "CST-8" {
		t.Fatalf("orLocalTimeZone explicit POSIX = %q, want CST-8", got)
	}
	if got := orLocalTimeZone("America/Los_Angeles"); got != "America/Los_Angeles" {
		t.Fatalf("orLocalTimeZone explicit IANA = %q, want America/Los_Angeles", got)
	}
	if got := orLocalTimeZone(""); got != "Asia/Tokyo" {
		t.Fatalf("orLocalTimeZone empty fallback = %q, want Asia/Tokyo", got)
	}

	t.Setenv("TZ", "")
	time.Local = mustLoadLocation(t, "Asia/Shanghai")
	if got := orLocalTimeZone(""); got != "Asia/Shanghai" {
		t.Fatalf("orLocalTimeZone empty fallback with time.Local = %q, want Asia/Shanghai", got)
	}
}

func TestPosixZoneOffsetsAndLocations(t *testing.T) {
	t.Parallel()

	ref := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	fixedCases := []struct {
		name   string
		offset int
		want   string
	}{
		{name: "UTC0", offset: 0, want: "<+00>-0"},
		{name: "正整小时_东八区", offset: 8 * 3600, want: "<+08>-8"},
		{name: "正整小时_最东十四区", offset: 14 * 3600, want: "<+14>-14"},
		{name: "负整小时_西五区", offset: -5 * 3600, want: "<-05>5"},
		{name: "负整小时_西十二区", offset: -12 * 3600, want: "<-12>12"},
		{name: "正半小时_印度", offset: 5*3600 + 30*60, want: "<+0530>-5:30"},
		{name: "正半小时_澳中", offset: 9*3600 + 30*60, want: "<+0930>-9:30"},
		{name: "负半小时_纽芬兰", offset: -(3*3600 + 30*60), want: "<-0330>3:30"},
		{name: "负半小时_马克萨斯", offset: -(9*3600 + 30*60), want: "<-0930>9:30"},
		{name: "正45分_尼泊尔", offset: 5*3600 + 45*60, want: "<+0545>-5:45"},
		{name: "正45分_尤克拉", offset: 8*3600 + 45*60, want: "<+0845>-8:45"},
		{name: "正45分_查塔姆", offset: 12*3600 + 45*60, want: "<+1245>-12:45"},
		{name: "正45分_零时加45", offset: 45 * 60, want: "<+0045>-0:45"},
		{name: "负45分_零时减45", offset: -45 * 60, want: "<-0045>0:45"},
	}
	for _, tc := range fixedCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			loc := time.FixedZone("Local", tc.offset)
			if got := posixZone(ref.In(loc)); got != tc.want {
				t.Fatalf("posixZone(offset=%d) = %q, want %q", tc.offset, got, tc.want)
			}
		})
	}

	locCases := []struct {
		name string
		zone string
		at   time.Time
		want string
	}{
		{name: "UTC", zone: "UTC", at: ref, want: "<+00>-0"},
		{name: "Asia/Shanghai", zone: "Asia/Shanghai", at: ref, want: "<+08>-8"},
		{name: "Asia/Kolkata", zone: "Asia/Kolkata", at: ref, want: "<+0530>-5:30"},
		{name: "Asia/Kathmandu", zone: "Asia/Kathmandu", at: ref, want: "<+0545>-5:45"},
		{name: "NewYork_冬令时", zone: "America/New_York", at: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), want: "<-05>5"},
		{name: "NewYork_夏令时", zone: "America/New_York", at: time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC), want: "<-04>4"},
		{name: "StJohns_冬令时", zone: "America/St_Johns", at: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), want: "<-0330>3:30"},
		{name: "StJohns_夏令时", zone: "America/St_Johns", at: time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC), want: "<-0230>2:30"},
		{name: "Chatham_冬令时", zone: "Pacific/Chatham", at: time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC), want: "<+1245>-12:45"},
		{name: "Chatham_夏令时", zone: "Pacific/Chatham", at: time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC), want: "<+1345>-13:45"},
	}
	for _, tc := range locCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			loc := mustLoadLocation(t, tc.zone)
			if got := posixZone(tc.at.In(loc)); got != tc.want {
				t.Fatalf("posixZone(%s) = %q, want %q", tc.zone, got, tc.want)
			}
		})
	}

	// 非法或空时区输入加载失败后的回退固定偏移仍可安全生成合法 POSIX 格式。
	for _, invalid := range []string{"", "Invalid/Zone_Name", "Bad/TZ/Format"} {
		loc, err := time.LoadLocation(invalid)
		if invalid != "" && err == nil {
			t.Fatalf("expected error loading invalid timezone %q", invalid)
		}
		if loc == nil {
			loc = time.UTC
		}
		if got := posixZone(ref.In(loc)); got != "<+00>-0" {
			t.Fatalf("fallback posixZone for %q = %q, want <+00>-0", invalid, got)
		}
	}
}

func mustLoadLocation(t *testing.T, name string) *time.Location {
	t.Helper()
	loc, err := time.LoadLocation(name)
	if err != nil {
		t.Fatalf("LoadLocation(%q): %v", name, err)
	}
	return loc
}
