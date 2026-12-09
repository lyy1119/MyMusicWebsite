package media

import (
	"bytes"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

// 歌词文本常见的编码。auto 表示由程序判断。
const (
	EncAuto    = "auto"
	EncUTF8    = "utf-8"
	EncGB18030 = "gb18030"
	EncBig5    = "big5"
	EncUTF16LE = "utf-16le"
	EncUTF16BE = "utf-16be"
)

// EncodingOptions 是允许在设置/接口里出现的取值。
var EncodingOptions = []string{EncAuto, EncUTF8, EncGB18030, EncBig5, EncUTF16LE, EncUTF16BE}

// NormalizeEncoding 把常见别名归一：gb2312/gbk/gb18030 都当作 gb18030（超集），
// utf8/utf-8 都当作 utf-8；未知值回退到 auto。
func NormalizeEncoding(label string) string {
	switch strings.ToLower(strings.TrimSpace(label)) {
	case "", "auto", "detect":
		return EncAuto
	case "utf-8", "utf8":
		return EncUTF8
	case "gb2312", "gbk", "gb18030", "cp936", "euc-cn":
		return EncGB18030
	case "big5", "big-5", "cp950":
		return EncBig5
	case "utf-16le", "utf16le", "utf-16":
		return EncUTF16LE
	case "utf-16be", "utf16be":
		return EncUTF16BE
	default:
		return EncAuto
	}
}

// DecodeLyrics 把歌词原始字节解码成 UTF-8。
// requested 为 auto 时先做 BOM 判断，再按「合法 UTF-8 → GB18030 / Big5 打分」挑选。
// 返回值 used 是最终采用的编码，供界面显示与覆盖。
func DecodeLyrics(raw []byte, requested string) (text string, used string, err error) {
	if len(raw) == 0 {
		return "", EncUTF8, nil
	}

	label := NormalizeEncoding(requested)
	if label != EncAuto {
		out, err := decodeWith(raw, label)
		if err == nil {
			return out, label, nil
		}
		// 指定的编码解不开就退回自动判断
	}

	// BOM 优先
	switch {
	case bytes.HasPrefix(raw, []byte{0xEF, 0xBB, 0xBF}):
		return strings.TrimPrefix(string(raw), "\uFEFF"), EncUTF8, nil
	case bytes.HasPrefix(raw, []byte{0xFF, 0xFE}):
		out, err := decodeWith(raw, EncUTF16LE)
		return out, EncUTF16LE, err
	case bytes.HasPrefix(raw, []byte{0xFE, 0xFF}):
		out, err := decodeWith(raw, EncUTF16BE)
		return out, EncUTF16BE, err
	}

	// 合法 UTF-8 直接用（纯 ASCII 也算）
	if utf8.Valid(raw) {
		return string(raw), EncUTF8, nil
	}

	// 非 UTF-8：GB18030 与 Big5 谁更像中文用谁
	gb, gbErr := decodeWith(raw, EncGB18030)
	big5, big5Err := decodeWith(raw, EncBig5)
	if gbErr != nil && big5Err != nil {
		return string(raw), EncUTF8, fmt.Errorf("无法识别的歌词编码")
	}
	if big5Err != nil {
		return gb, EncGB18030, nil
	}
	if gbErr != nil {
		return big5, EncBig5, nil
	}
	if scoreChinese(gb) >= scoreChinese(big5) {
		return gb, EncGB18030, nil
	}
	return big5, EncBig5, nil
}

func decodeWith(raw []byte, label string) (string, error) {
	switch label {
	case EncUTF8:
		return strings.TrimPrefix(string(raw), "\uFEFF"), nil
	case EncGB18030:
		out, _, err := transform.Bytes(simplifiedchinese.GB18030.NewDecoder(), raw)
		return string(out), err
	case EncBig5:
		out, _, err := transform.Bytes(traditionalchinese.Big5.NewDecoder(), raw)
		return string(out), err
	case EncUTF16LE:
		return decodeUTF16(raw, false)
	case EncUTF16BE:
		return decodeUTF16(raw, true)
	default:
		return string(raw), nil
	}
}

func decodeUTF16(raw []byte, bigEndian bool) (string, error) {
	if len(raw)%2 != 0 {
		return "", fmt.Errorf("utf-16 字节数为奇数")
	}
	runes := make([]rune, 0, len(raw)/2)
	for i := 0; i < len(raw); i += 2 {
		var u uint16
		if bigEndian {
			u = uint16(raw[i])<<8 | uint16(raw[i+1])
		} else {
			u = uint16(raw[i+1])<<8 | uint16(raw[i])
		}
		runes = append(runes, rune(u))
	}
	return strings.TrimPrefix(string(runes), "\uFEFF"), nil
}

// scoreChinese 粗略评估一段文本「像不像中文」：常用汉字与可打印 ASCII 加分，替换符扣分。
func scoreChinese(s string) int {
	score := 0
	for _, r := range s {
		switch {
		case r >= 0x4E00 && r <= 0x9FFF: // CJK 统一汉字
			score += 3
		case r >= 0x3000 && r <= 0x303F: // 中文标点
			score += 2
		case r >= 0x20 && r < 0x7F:
			score++
		case r == '\n' || r == '\r' || r == '\t':
			score++
		case r == utf8.RuneError:
			score -= 5
		case r >= 0xE000 && r <= 0xF8FF: // 私用区，通常是乱码
			score -= 3
		}
	}
	return score
}
