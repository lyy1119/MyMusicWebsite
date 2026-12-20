package media

import (
	"math"
	"testing"
)

const sampleLoudnormOutput = `
{
	"input_i" : "-22.05",
	"input_tp" : "-18.33",
	"input_lra" : "0.00",
	"input_thresh" : "-32.05",
	"output_i" : "-15.95",
	"output_tp" : "-12.27",
	"output_lra" : "0.00",
	"output_thresh" : "-25.95",
	"normalization_type" : "dynamic",
	"target_offset" : "-0.05"
}
[out#0/null @ 0x1] video:0KiB audio:1125KiB
size=N/A time=00:00:03.00 bitrate=N/A speed=58.9x
`

func TestParseLoudnormOutput(t *testing.T) {
	lufs, err := ParseLoudnormOutput(sampleLoudnormOutput)
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if math.Abs(lufs-(-22.05)) > 1e-9 {
		t.Fatalf("LUFS = %v，期望 -22.05", lufs)
	}
	if _, err := ParseLoudnormOutput(`{"input_i":"-inf"}`); err == nil {
		t.Fatal("静音（-inf）应报错")
	}
	if _, err := ParseLoudnormOutput("no json here"); err == nil {
		t.Fatal("没有 JSON 应报错")
	}
}
