package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
)

// 界面布局偏好的取值。
const (
	StyleDock    = "dock"
	StyleClassic = "classic"
)

// Preferences 是用户级偏好（主题、语言、导航与播放器样式）。
// color_scheme / locale 存在独立列，其余扩展偏好统一放 prefs_json。
type Preferences struct {
	ColorScheme string `json:"color_scheme"`
	Locale      string `json:"locale"`
	// NavStyle 页面导航样式：dock（底部泊靠）｜classic（顶栏）
	NavStyle string `json:"nav_style"`
	// PlayerStyle 播放小组件样式：dock（悬浮胶囊）｜classic（贴底整条）
	PlayerStyle string `json:"player_style"`
	// Accent 控件主题色（#rrggbb）；空串表示用内置默认色
	Accent string `json:"accent"`
	// CoverBackground 播放页是否用封面做毛玻璃背景
	CoverBackground bool `json:"cover_background"`
	// CoverBackgroundSongs / CoverBackgroundMV 分别控制歌曲页与 MV 页是否生效
	CoverBackgroundSongs bool `json:"cover_background_songs"`
	CoverBackgroundMV    bool `json:"cover_background_mv"`
	// CoverBackgroundBlur 背景模糊强度（px，0 表示不模糊）
	CoverBackgroundBlur int `json:"cover_background_blur"`
	// DefaultAudioQuality 默认音质：hires / lossless / lossless_ogg / hq / fluent（默认 hq）
	DefaultAudioQuality string `json:"default_audio_quality"`
	// DefaultVideoQuality 默认画质：high / medium / fluent / original（默认 high）
	DefaultVideoQuality string `json:"default_video_quality"`
}

// 默认音质/画质的合法取值（与前端菜单一致）。
var (
	DefaultAudioQualities = []string{"hires", "lossless", "lossless_ogg", "hq", "fluent"}
	DefaultVideoQualities = []string{"high", "medium", "fluent", "original"}
)

// 默认音质：高品质（hq）；默认画质：1080p（high）。
const (
	DefaultAudioQualityDefault = "hq"
	DefaultVideoQualityDefault = "high"
)

// 封面背景模糊强度的取值范围与默认值（前端滑条共用）。
const (
	CoverBlurMin     = 0
	CoverBlurMax     = 80
	CoverBlurDefault = 40
)

// DefaultPreferences 是没有任何记录时的回退值，保证接口永远返回可用配置。
func DefaultPreferences() Preferences {
	return Preferences{
		ColorScheme: "dark",
		Locale:      "zh-CN",
		NavStyle:    StyleClassic,
		PlayerStyle: StyleClassic,
		Accent:      "",
		// 默认关闭；打开后默认对歌曲与 MV 都生效，模糊 40px
		CoverBackground:      false,
		CoverBackgroundSongs: true,
		CoverBackgroundMV:    true,
		CoverBackgroundBlur:  CoverBlurDefault,
		DefaultAudioQuality:  DefaultAudioQualityDefault,
		DefaultVideoQuality:  DefaultVideoQualityDefault,
	}
}

// PreferencesPatch 只更新传入的字段。
type PreferencesPatch struct {
	ColorScheme          *string
	Locale               *string
	NavStyle             *string
	PlayerStyle          *string
	Accent               *string
	CoverBackground      *bool
	CoverBackgroundSongs *bool
	CoverBackgroundMV    *bool
	CoverBackgroundBlur  *int
	DefaultAudioQuality  *string
	DefaultVideoQuality  *string
}

// extendedPrefs 是 prefs_json 里承载的扩展偏好。
type extendedPrefs struct {
	NavStyle    string `json:"nav_style"`
	PlayerStyle string `json:"player_style"`
	Accent      string `json:"accent"`
	// 指针：区分「老数据里没有这个字段」与「显式 false」
	CoverBackground      *bool   `json:"cover_background,omitempty"`
	CoverBackgroundSongs *bool   `json:"cover_background_songs,omitempty"`
	CoverBackgroundMV    *bool   `json:"cover_background_mv,omitempty"`
	CoverBackgroundBlur  *int    `json:"cover_background_blur,omitempty"`
	DefaultAudioQuality  *string `json:"default_audio_quality,omitempty"`
	DefaultVideoQuality  *string `json:"default_video_quality,omitempty"`
}

func (s *Store) GetPreferences(ctx context.Context, userID string) (Preferences, error) {
	prefs := DefaultPreferences()
	var (
		scheme sql.NullString
		locale sql.NullString
		raw    sql.NullString
	)
	err := s.db.QueryRowContext(ctx, `SELECT color_scheme, locale, prefs_json
		FROM user_preferences WHERE user_id = ?`, userID).Scan(&scheme, &locale, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		return prefs, nil
	}
	if err != nil {
		return prefs, err
	}
	if scheme.Valid && scheme.String != "" {
		prefs.ColorScheme = scheme.String
	}
	if locale.Valid && locale.String != "" {
		prefs.Locale = locale.String
	}
	if raw.Valid && raw.String != "" {
		var ext extendedPrefs
		if err := json.Unmarshal([]byte(raw.String), &ext); err == nil {
			if ext.NavStyle != "" {
				prefs.NavStyle = ext.NavStyle
			}
			if ext.PlayerStyle != "" {
				prefs.PlayerStyle = ext.PlayerStyle
			}
			prefs.Accent = ext.Accent
			if ext.CoverBackground != nil {
				prefs.CoverBackground = *ext.CoverBackground
			}
			if ext.CoverBackgroundSongs != nil {
				prefs.CoverBackgroundSongs = *ext.CoverBackgroundSongs
			}
			if ext.CoverBackgroundMV != nil {
				prefs.CoverBackgroundMV = *ext.CoverBackgroundMV
			}
			if ext.CoverBackgroundBlur != nil {
				prefs.CoverBackgroundBlur = *ext.CoverBackgroundBlur
			}
			if ext.DefaultAudioQuality != nil {
				prefs.DefaultAudioQuality = *ext.DefaultAudioQuality
			}
			if ext.DefaultVideoQuality != nil {
				prefs.DefaultVideoQuality = *ext.DefaultVideoQuality
			}
		}
	}
	return prefs, nil
}

func (s *Store) UpdatePreferences(ctx context.Context, userID string, patch PreferencesPatch) (Preferences, error) {
	current, err := s.GetPreferences(ctx, userID)
	if err != nil {
		return current, err
	}
	if patch.ColorScheme != nil {
		current.ColorScheme = *patch.ColorScheme
	}
	if patch.Locale != nil {
		current.Locale = *patch.Locale
	}
	if patch.NavStyle != nil {
		current.NavStyle = *patch.NavStyle
	}
	if patch.PlayerStyle != nil {
		current.PlayerStyle = *patch.PlayerStyle
	}
	if patch.Accent != nil {
		current.Accent = *patch.Accent
	}
	if patch.CoverBackground != nil {
		current.CoverBackground = *patch.CoverBackground
	}
	if patch.CoverBackgroundSongs != nil {
		current.CoverBackgroundSongs = *patch.CoverBackgroundSongs
	}
	if patch.CoverBackgroundMV != nil {
		current.CoverBackgroundMV = *patch.CoverBackgroundMV
	}
	if patch.CoverBackgroundBlur != nil {
		current.CoverBackgroundBlur = *patch.CoverBackgroundBlur
	}
	if patch.DefaultAudioQuality != nil {
		current.DefaultAudioQuality = *patch.DefaultAudioQuality
	}
	if patch.DefaultVideoQuality != nil {
		current.DefaultVideoQuality = *patch.DefaultVideoQuality
	}

	ext, err := json.Marshal(extendedPrefs{
		NavStyle:             current.NavStyle,
		PlayerStyle:          current.PlayerStyle,
		Accent:               current.Accent,
		CoverBackground:      &current.CoverBackground,
		CoverBackgroundSongs: &current.CoverBackgroundSongs,
		CoverBackgroundMV:    &current.CoverBackgroundMV,
		CoverBackgroundBlur:  &current.CoverBackgroundBlur,
		DefaultAudioQuality:  &current.DefaultAudioQuality,
		DefaultVideoQuality:  &current.DefaultVideoQuality,
	})
	if err != nil {
		return current, fmt.Errorf("序列化偏好: %w", err)
	}

	_, err = s.db.ExecContext(ctx, `INSERT INTO user_preferences
		(user_id, color_scheme, locale, prefs_json, updated_at)
		VALUES (?, ?, ?, ?, unixepoch())
		ON CONFLICT(user_id) DO UPDATE SET
			color_scheme = excluded.color_scheme,
			locale       = excluded.locale,
			prefs_json   = excluded.prefs_json,
			updated_at   = unixepoch()`,
		userID, current.ColorScheme, current.Locale, string(ext))
	if err != nil {
		return current, err
	}
	return current, nil
}
