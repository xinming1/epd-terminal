package words

import "testing"

func TestToSimplified(t *testing.T) {
	if got := ToSimplified("我想結束這場爭執。"); got != "我想结束这场争执。" {
		t.Fatalf("ToSimplified = %q", got)
	}
	if got := ToSimplified("争吵，吵架，口角"); got != "争吵，吵架，口角" {
		t.Fatalf("简体被改写：%q", got)
	}
	if got := ToSimplified(""); got != "" {
		t.Fatalf("空串 = %q", got)
	}
}

func TestMissingRunes(t *testing.T) {
	if got := MissingRunes("我想结束这场争执。"); got != "" {
		t.Fatalf("简体例句不应缺字：%q", got)
	}
	if got := MissingRunes("結這場爭執"); got == "" {
		t.Fatal("繁体字应被标为缺字")
	}
	for _, r := range "結這場爭執" {
		if MissingRunes(string(r)) != string(r) {
			t.Fatalf("%q 应整字缺字", string(r))
		}
	}
	if got := MissingRunes("达米亚诺𠮷"); got != "𠮷" {
		t.Fatalf("生僻字应缺字，实际 %q", got)
	}
	if got := MissingRunes("甲\n乙"); got != "" {
		t.Fatalf("换行不应算缺字：%q", got)
	}
}
