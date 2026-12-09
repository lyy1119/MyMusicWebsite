package media

import (
	"os"
	"testing"
)

func TestDecodeLyricsSamples(t *testing.T) {
	cases := []struct{ file, want string }{
		{"/tmp/lyr/gb2312.lrc", EncGB18030},
		{"/tmp/lyr/gbk.lrc", EncGB18030},
		{"/tmp/lyr/utf8.lrc", EncUTF8},
		{"/tmp/lyr/utf16le.lrc", EncUTF16LE},
		{"/tmp/lyr/big5.lrc", EncBig5},
		{"/tmp/lyr/ascii.lrc", EncUTF8},
	}
	for _, c := range cases {
		raw, err := os.ReadFile(c.file)
		if err != nil {
			t.Fatalf("read %s: %v", c.file, err)
		}
		text, used, err := DecodeLyrics(raw, "auto")
		if err != nil {
			t.Fatalf("%s: %v", c.file, err)
		}
		if used != c.want {
			t.Errorf("%s: 期望 %s，得到 %s", c.file, c.want, used)
		}
		if len(text) == 0 || text[0] == 0xFF {
			t.Errorf("%s: 解码结果异常 %q", c.file, text[:min(20, len(text))])
		}
		t.Logf("%s → %s: %.40s", c.file, used, text)
	}
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}
