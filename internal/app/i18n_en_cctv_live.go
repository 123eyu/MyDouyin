package app

// enTextCCTVLive: English strings for the extended MyCCTV live sources
// (央视频 / 卫视 / 荔枝网广东台), including bridge error messages surfaced by the plugin.
var enTextCCTVLive = map[string]string{
	"荔枝网广播暂未获取到播放地址":       "GDTv radio stream address unavailable",
	"荔枝网频道暂未获取到直播地址，请稍后重试": "GDTv channel stream address unavailable; please try again",
	"该频道暂无可用直播流":           "No playable live stream is available for this channel",
	"该频道暂无可用直播流（央视频源）":     "No playable live stream is available for this channel (Yangshipin source)",
	"该频道直播源暂仅支持桌面端播放":      "This channel's live source is currently available on desktop only",
}

func init() {
	enText = mergeEnText(enText, enTextCCTVLive)
}
