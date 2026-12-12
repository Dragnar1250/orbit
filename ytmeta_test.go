package main

import "testing"

func TestYTTrack(t *testing.T) {
	cases := []struct{ title, ch, wt, wa string }{
		{"Liam Payne - For You (Fifty Shades Freed) (Official Video)", "LiamPayneVEVO", "For You (Fifty Shades Freed)", "Liam Payne"},
		{"Adele - Hello (Official Music Video)", "AdeleVEVO", "Hello", "Adele"},
		{"Blinding Lights", "The Weeknd - Topic", "Blinding Lights", "The Weeknd"},
		{"Blinding Lights", "TheWeekndVEVO", "Blinding Lights", "TheWeeknd"},
		{"Sezen Aksu – Gidiyorum (Şarkı Sözleri)", "Sezen Aksu", "Gidiyorum", "Sezen Aksu"},
		{"Calvin Harris - Summer [Official Audio] [HD]", "Calvin Harris", "Summer", "Calvin Harris"},
		{"Ed Sheeran - Perfect (feat. Beyoncé) | Live 2018", "Ed Sheeran", "Perfect", "Ed Sheeran, Beyoncé"},
		{"Kaleida - Think (Lyrics)", "Lyrical Vibes", "Think", "Kaleida"},
		{"Song Name", "", "Song Name", ""},
		{"Think", "Kaleida", "Think", "Kaleida"},
		{"  - ", "x", "-", "x"},
	}
	for _, c := range cases {
		gt, ga := ytTrack(c.title, c.ch)
		if gt != c.wt || ga != c.wa {
			t.Errorf("ytTrack(%q,%q) = %q,%q; want %q,%q", c.title, c.ch, gt, ga, c.wt, c.wa)
		}
	}
	if !isBrowser("MSEdge") || !isBrowser("Chrome") || isBrowser("Spotify.exe") {
		t.Error("isBrowser")
	}
}
