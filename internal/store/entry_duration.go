package store

// DurationMS 返回条目展示时长。只用已加载的关联，不探测文件或访问数据库。
func (e Entry) DurationMS() *int64 {
	var best durationChoice
	for _, r := range e.Relations {
		best.consider(e.Kind, r.Role, r.Source, r.IsPrimary, r.File.DurationMS)
	}
	return best.ms
}

// 完整条目和关联 MV 的精简查询共用同一规则。同级取较长值以消除行顺序影响。
type durationChoice struct {
	rank int
	ms   *int64
}

func (d *durationChoice) consider(kind, role, source string, primary bool, ms *int64) {
	if ms == nil || *ms <= 0 {
		return
	}
	var rank int
	switch role {
	case "video":
		if kind != "mv" {
			return
		}
		rank = 5
	case "video_web", "video_web_720", "video_web_low":
		if kind != "mv" {
			return
		}
		rank = 4
	case "audio":
		// 旧 MV 可能同时挂有音轨，仅在没有可用视频时长时采用。
		switch {
		case source == "transcoded":
			rank = 1
		case primary:
			rank = 3
		default:
			rank = 2
		}
	default:
		return
	}
	if d.ms == nil || rank > d.rank || (rank == d.rank && *ms > *d.ms) {
		d.rank, d.ms = rank, ms
	}
}
