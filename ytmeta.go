package main

import (
	"regexp"
	"strings"
)

// YouTube in a browser tells Windows the video's title and the channel's name, e.g.
// "Liam Payne - For You (Fifty Shades Freed) (Official Video)" by "LiamPayneVEVO".
// ytTrack turns that into the song and the artist, so lyrics and covers can be found.

var (
	reYTJunk = regexp.MustCompile(`(?i)\s*[\(\[【]\s*(official|lyric|lyrics|audio|video|music video|mv|m/v|hd|hq|4k|visualizer|visualiser|clip officiel|live|remaster|remastered|color coded|sözleri|şarkı sözleri|türkçe altyazılı)[^\)\]】]*[\)\]】]`)
	reYTTail = regexp.MustCompile(`(?i)\s*[|｜/]\s*.*$`)                                // "Song | Album 2024"
	reYTDash = regexp.MustCompile(`\s+[-–—~]\s+|\s*[–—]\s*`)                             // "Artist - Song"
	reYTChan = regexp.MustCompile(`(?i)\s*(vevo|official|- topic|music|records)\s*$`) // "LiamPayneVEVO", "Adele - Topic"
	reYTFeat = regexp.MustCompile(`(?i)\s*[\(\[]\s*(feat\.?|ft\.?|with)\s+([^\)\]]+)[\)\]]`)
)

// isBrowser: the media session belongs to a web browser (where YouTube plays).
func isBrowser(appID string) bool {
	a := strings.ToLower(appID)
	for _, b := range []string{"msedge", "chrome", "firefox", "opera", "brave", "vivaldi", "browser"} {
		if strings.Contains(a, b) {
			return true
		}
	}
	return false
}

// ytTrack: (title, artist) as the browser reports them → (song, artist).
func ytTrack(title, channel string) (string, string) {
	t := strings.TrimSpace(title)
	t = strings.TrimSuffix(t, " - YouTube")
	t = reYTJunk.ReplaceAllString(t, "")
	t = reYTJunk.ReplaceAllString(t, "") // "(Official Video) [HD]"
	t = reYTTail.ReplaceAllString(t, "")
	feat := ""
	if m := reYTFeat.FindStringSubmatch(t); m != nil {
		feat = strings.TrimSpace(m[2])
		t = reYTFeat.ReplaceAllString(t, "")
	}
	t = strings.Trim(strings.Join(strings.Fields(t), " "), `"'“”`)
	artist := ""
	if loc := reYTDash.FindStringIndex(t); loc != nil && loc[0] > 0 && loc[1] < len(t) {
		artist, t = strings.TrimSpace(t[:loc[0]]), strings.TrimSpace(t[loc[1]:])
	} else {
		artist = channel
		for i := 0; i < 2; i++ {
			artist = strings.TrimSpace(reYTChan.ReplaceAllString(artist, ""))
		}
		artist = strings.TrimSuffix(artist, " -")
		if artist == "" {
			artist = channel
		}
	}
	t = strings.Trim(t, `"'“” `)
	if feat != "" && !strings.Contains(strings.ToLower(artist), strings.ToLower(feat)) {
		artist += ", " + feat
	}
	if t == "" {
		return strings.TrimSpace(title), channel
	}
	return t, strings.TrimSpace(artist)
}
