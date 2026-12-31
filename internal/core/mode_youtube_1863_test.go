package core

import "testing"

// A phone has no page for YouTube's content language and region: a sync brings
// the desktop's, 自动 included, and one not offered here fails nothing (#1863).
func TestYouTubeLocaleComesWithTheDesktops1863(t *testing.T) {
	c := startCore(t, Config{})
	for _, tc := range []struct{ file, lang, region string }{
		{`{"youtubeLanguage":"ja","youtubeRegion":"JP"}`, "ja", "JP"},
		{`{"youtubeLanguage":"xx","youtubeRegion":"US"}`, "ja", "US"},
		{`{}`, "", ""},
	} {
		ds, err := parseDesktopSettings([]byte(tc.file))
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err := c.applyDesktopSettings(ds, false, false); err != nil {
			t.Fatal(err)
		}
		if s := c.env.settings.Get(); s.YouTubeLanguage != tc.lang || s.YouTubeRegion != tc.region {
			t.Fatalf("%s gave %q %q", tc.file, s.YouTubeLanguage, s.YouTubeRegion)
		}
	}
}
