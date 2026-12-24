package store

import (
	"slices"
	"testing"
)

func TestEntryDurationMS(t *testing.T) {
	rel := func(role, source string, primary bool, ms int64) Relation {
		return Relation{Role: role, Source: source, IsPrimary: primary, File: File{DurationMS: &ms}}
	}
	main := rel("audio", "upload", true, 1200)
	other := rel("audio", "extracted", false, 1600)
	copyAudio := rel("audio", "transcoded", true, 2300)
	sourceVideo := rel("video", "upload", true, 1300)
	web := rel("video_web_720", "transcoded", false, 1700)
	for _, tc := range []struct {
		name, kind string
		rels       []Relation
		want       int64
	}{
		{"primary", "song", []Relation{other, copyAudio, main}, 1200},
		{"secondary", "song", []Relation{copyAudio, other}, 1600},
		{"transcode", "song", []Relation{{Role: "audio"}, copyAudio}, 2300},
		{"video", "mv", []Relation{sourceVideo, web, copyAudio}, 1300},
		{"video fallback", "mv", []Relation{copyAudio, web, rel("video", "upload", true, 0)}, 1700},
		{"legacy audio", "mv", []Relation{main, copyAudio}, 1200},
		{"equal priority", "song", []Relation{other, rel("audio", "replaced", false, 1800)}, 1800},
		{"unknown", "song", []Relation{sourceVideo, rel("audio", "upload", true, -1), rel("cover_large", "upload", false, 1700)}, 0},
		{"empty", "mv", nil, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for pass := 0; pass < 2; pass++ {
				got := (Entry{Kind: tc.kind, Relations: tc.rels}).DurationMS()
				if tc.want == 0 {
					if got != nil {
						t.Fatalf("got %d, want nil", *got)
					}
				} else if got == nil || *got != tc.want {
					t.Fatalf("pass %d: expected %d ms, got %v", pass, tc.want, got)
				}
				slices.Reverse(tc.rels)
			}
		})
	}
}
