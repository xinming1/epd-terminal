package words

import "testing"

func TestNormalizePhonetic(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"[\u02C8\u00E6k\u222B\u0259n]", "['\u00E6k\u0283\u0259n]"},
		{"[\u02C8plei\uF067raund]", "['pleigraund]"},
		{"[sin\u02C8\u03B8eti\uF063]", "[sin'\u03B8etik]"},
		{"[bed]", "[bed]"},
		{"", ""},
		{"[\u0259\u02C8b\u00E6nd\u0259n]", "[\u0259'b\u00E6nd\u0259n]"},
		{"[\u02CC\u00E6pli\u02C8kei\u222B\u0259n]", "[,\u00E6pli'kei\u0283\u0259n]"},
		{"[\u0259\u02C8t\u222Bi:v]", "[\u0259't\u0283i:v]"},
	}
	for _, c := range cases {
		if got := NormalizePhonetic(c.in); got != c.want {
			t.Errorf("NormalizePhonetic(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestPickExample(t *testing.T) {
	longEn := stringsRepeat("word ", 20) // 远超 60
	pairs := []Sentence{
		{En: "The trip was cancelled.", Zh: "行程取消了。"},
		{En: "Please cancel the order.", Zh: "请取消订单。"},
		{En: "Cancel it.", Zh: "cancel it"},
		{En: longEn + "cancel", Zh: "太长了。"},
		{En: "I will cancel now please if you do not mind at all today.", Zh: "这句话的中文翻译也故意写得很长以便超过六十个字符的限制所以不会被选中。"},
	}
	en, zh := PickExample("cancel", pairs)
	if en != "Please cancel the order." || zh != "请取消订单。" {
		t.Fatalf("PickExample = %q / %q", en, zh)
	}

	en, zh = PickExample("abandon", pairs)
	if en != "" || zh != "" {
		t.Fatalf("未命中应留空，得到 %q / %q", en, zh)
	}

	en, zh = PickExample("cat", []Sentence{
		{En: "A large cat sat on the old red mat near the door.", Zh: "一只大猫坐在门边的旧红垫上。"},
		{En: "The cat slept.", Zh: "猫睡了。"},
	})
	if en != "The cat slept." {
		t.Fatalf("应选更短的英文句，得到 %q", en)
	}
}

func TestCitesInflection(t *testing.T) {
	if Cites("The trip was cancelled.", "cancel") {
		t.Fatal("屈折形式不应算原形命中")
	}
	if !Cites("Please cancel the order.", "Cancel") {
		t.Fatal("大小写不同的原形应命中")
	}
	if !Cites("It is a so-called rule.", "so-called") {
		t.Fatal("带连字符的原形应命中")
	}
}

func TestFirstDefinition(t *testing.T) {
	got := FirstDefinition(" n. one\nn. two ", 0)
	if got != "n. one" {
		t.Fatalf("第一行 = %q", got)
	}
	got = FirstDefinition(`n. one\nn. two`, 0)
	if got != "n. one" {
		t.Fatalf("字面量换行 = %q", got)
	}
	got = FirstDefinition("abcdefghij", 4)
	if got != "abcd" {
		t.Fatalf("截断 = %q", got)
	}
}

func stringsRepeat(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}
