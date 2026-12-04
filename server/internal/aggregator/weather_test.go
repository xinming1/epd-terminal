package aggregator

import (
	"strings"
	"testing"
)

func TestNormalizeHost(t *testing.T) {
	cases := map[string]string{
		"abc.qweatherapi.com":                "abc.qweatherapi.com",
		"  abc.qweatherapi.com ":             "abc.qweatherapi.com",
		"https://abc.qweatherapi.com":        "abc.qweatherapi.com",
		"http://abc.qweatherapi.com/":        "abc.qweatherapi.com",
		"https://abc.qweatherapi.com/v7/x?a": "abc.qweatherapi.com",
		"":                                   "",
	}
	for in, want := range cases {
		if got := NormalizeHost(in); got != want {
			t.Errorf("NormalizeHost(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestDescribeQWeatherError(t *testing.T) {
	msg := describeQWeatherError(401, []byte(`{"error":{"status":401,"title":"Unauthorized","detail":"Invalid Key"}}`))
	for _, want := range []string{"401", "Key", "Invalid Key"} {
		if !strings.Contains(msg, want) {
			t.Errorf("错误描述缺少 %q：%s", want, msg)
		}
	}
	if m := describeQWeatherError(429, nil); !strings.Contains(m, "额度") {
		t.Errorf("429 应提示额度/频率：%s", m)
	}
	if m := describeQWeatherError(404, []byte(`not json`)); !strings.Contains(m, "Host") {
		t.Errorf("404 应提示 Host：%s", m)
	}
}
