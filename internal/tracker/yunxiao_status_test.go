package tracker

import "testing"

func TestYunxiaoStatusName(t *testing.T) {
	cases := []struct {
		id, name, want string
	}{
		{"100005", "", "todo"},
		{"100011", "", "done"},
		{"", "测试中", "doing"},
		{"", "", "todo"},
	}
	for _, c := range cases {
		got := YunxiaoStatusName(c.id, c.name)
		if got != c.want {
			t.Errorf("YunxiaoStatusName(%q, %q) = %q want %q", c.id, c.name, got, c.want)
		}
	}
}
