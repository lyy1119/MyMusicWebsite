package media

import (
	"testing"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

func mustEncode(t *testing.T, text string, enc string) []byte {
	t.Helper()
	switch enc {
	case "gb18030":
		out, _, err := transform.Bytes(simplifiedchinese.GB18030.NewEncoder(), []byte(text))
		if err != nil {
			t.Fatalf("encode gb18030: %v", err)
		}
		return out
	case "big5":
		out, _, err := transform.Bytes(traditionalchinese.Big5.NewEncoder(), []byte(text))
		if err != nil {
			t.Fatalf("encode big5: %v", err)
		}
		return out
	default:
		return []byte(text)
	}
}

func TestDecodeLyricsAutoDetect(t *testing.T) {
	simplified := "[00:00.00]第一句歌词\n[00:03.00]第二句：月亮代表我的心\n"
	traditional := "[00:00.00]第一句歌詞\n[00:03.00]第二句：月亮代表我的心\n"

	cases := []struct {
		name string
		raw  []byte
		want string
	}{
		{"utf8", []byte(simplified), EncUTF8},
		{"ascii", []byte("[00:00.00]only ascii\n"), EncUTF8},
		{"gb2312(gb18030 超集)", mustEncode(t, simplified, "gb18030"), EncGB18030},
		{"gbk", mustEncode(t, simplified, "gb18030"), EncGB18030},
		{"big5", mustEncode(t, traditional, "big5"), EncBig5},
		{"utf8-bom", append([]byte{0xEF, 0xBB, 0xBF}, []byte(simplified)...), EncUTF8},
		{"utf16le-bom", append([]byte{0xFF, 0xFE}, utf16LE(t, simplified)...), EncUTF16LE},
	}

	for _, c := range cases {
		text, used, err := DecodeLyrics(c.raw, EncAuto)
		if err != nil {
			t.Errorf("%s: 解码失败: %v", c.name, err)
			continue
		}
		if used != c.want {
			t.Errorf("%s: 期望识别为 %s，实际 %s", c.name, c.want, used)
		}
		if len(text) == 0 {
			t.Errorf("%s: 解码结果为空", c.name)
		}
	}
}

func TestDecodeLyricsExplicitEncoding(t *testing.T) {
	text := "[00:00.00]中文歌词\n"
	raw := mustEncode(t, text, "gb18030")

	// 指定正确编码：解出正常中文
	got, used, err := DecodeLyrics(raw, "gbk")
	if err != nil || used != EncGB18030 || got != text {
		t.Fatalf("指定 gbk 解码失败: got=%q used=%s err=%v", got, used, err)
	}
	// 别名归一
	if NormalizeEncoding("GB2312") != EncGB18030 {
		t.Fatal("gb2312 应归一为 gb18030")
	}
	if NormalizeEncoding("nonsense") != EncAuto {
		t.Fatal("未知值应回退为 auto")
	}
}

func utf16LE(t *testing.T, s string) []byte {
	t.Helper()
	runes := []rune(s)
	out := make([]byte, 0, len(runes)*2)
	for _, r := range runes {
		out = append(out, byte(r), byte(r>>8))
	}
	return out
}
