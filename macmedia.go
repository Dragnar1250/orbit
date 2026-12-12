package main

// Mac media: Spotify and Apple Music answer AppleScript (macOS 15.4+ no longer tells other apps
// what plays through the system's "Now Playing"). The scripts print one tab-separated line;
// parsing it lives here so it is tested on every platform.

import (
	"strconv"
	"strings"
)

type macNowPlaying struct {
	App, State, Title, Artist, Album, Art string
	Pos, Dur                              float64
	Shuffle, Repeat                       int  // -1 unknown; repeat 0 off, 1 this song, 2 all
	Est                                   bool // YouTube without the browser's JavaScript: the position is Orbit's guess
}

// macNumber reads AppleScript numbers in any locale ("12,5" in Turkish, "1.234,5", "3.0E+2").
func macNumber(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if strings.Contains(s, ",") {
		if strings.LastIndex(s, ",") > strings.LastIndex(s, ".") { // comma is the decimal mark
			s = strings.ReplaceAll(s, ".", "")
			s = strings.Replace(s, ",", ".", 1)
		} else {
			s = strings.ReplaceAll(s, ",", "")
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v != v || v < 0 || v > 1e7 {
		return 0
	}
	return v
}

// parseMacNowPlaying: one script's answer. ok=false when nothing (useful) plays there.
func parseMacNowPlaying(out string) (macNowPlaying, bool) {
	f := strings.Split(strings.TrimRight(out, "\r\n"), "\t")
	var n macNowPlaying
	if len(f) < 2 {
		return n, false
	}
	n.App, n.State = strings.TrimSpace(f[0]), strings.TrimSpace(f[1])
	if n.State != "playing" && n.State != "paused" || len(f) < 7 {
		return n, false
	}
	n.Title, n.Artist, n.Album = strings.TrimSpace(f[2]), strings.TrimSpace(f[3]), strings.TrimSpace(f[4])
	n.Pos, n.Dur = macNumber(f[5]), macNumber(f[6])
	n.Est = strings.TrimSpace(f[5]) == "?"
	if n.App == "youtube" { // a browser tab: "Artist - Song (Official Video)" by "ArtistVEVO"
		n.Title, n.Artist = ytTrack(n.Title, n.Artist)
	}
	if n.App == "spotify" && n.Dur > 10000 { // Spotify says milliseconds
		n.Dur /= 1000
	}
	if len(f) > 7 && strings.HasPrefix(strings.TrimSpace(f[7]), "https://") {
		n.Art = strings.TrimSpace(f[7])
	}
	n.Shuffle, n.Repeat = -1, -1
	if len(f) > 9 {
		switch strings.TrimSpace(f[8]) {
		case "true":
			n.Shuffle = 1
		case "false":
			n.Shuffle = 0
		}
		switch strings.TrimSpace(f[9]) {
		case "off", "false":
			n.Repeat = 0
		case "one":
			n.Repeat = 1
		case "all", "true":
			n.Repeat = 2
		}
	}
	if n.Title == "" || looksLikeID(n.Title) || strings.HasPrefix(n.Title, "spotify:") || (n.App == "spotify" && (n.Title == "Advertisement" || n.Title == "Spotify")) { // ads
		return n, false
	}
	if n.Dur > 0 && n.Pos > n.Dur {
		n.Pos = n.Dur
	}
	return n, true
}

// pickMacPlayer: the one playing wins (Spotify, then Music, then YouTube in a browser); when
// nothing plays, Spotify or Music paused.
func pickMacPlayer(sp, mu, yt macNowPlaying, spOK, muOK, ytOK bool) (macNowPlaying, bool) {
	switch {
	case spOK && sp.State == "playing":
		return sp, true
	case muOK && mu.State == "playing":
		return mu, true
	case ytOK && yt.State == "playing":
		return yt, true
	case spOK:
		return sp, true
	case muOK:
		return mu, true
	}
	return macNowPlaying{}, false
}

// lyricFrame (the Mac's lyrics window): the line at position p, the next one, its visibility
// (dimmed while paused), and whether the line changed since *last.
func lyricFrame(ls []Line, p float64, playing, showNext bool, last *int) (string, string, float64, bool) {
	i := lineAt(ls, p)
	changed := i != *last
	*last = i
	if i < 0 || i >= len(ls) || strings.TrimSpace(ls[i].Text) == "" {
		return "", "", 0, false
	}
	next := ""
	if showNext && i+1 < len(ls) {
		next = ls[i+1].Text
	}
	a := 1.0
	if !playing {
		a = 0.55
	}
	return ls[i].Text, next, a, changed
}

// macPlayersScript: one JavaScript-for-Automation run asks both players — one process instead of
// several, and a player that isn't open is skipped without starting it. One line per player.
const macPlayersScript = `function run(argv) {
  var out = [], on = {}, c = function (s) { return String(s === undefined || s === null ? "" : s).replace(/[\t\r\n]+/g, " "); };
  String(argv[0] || "").split("|").forEach(function (n) { on[n] = true; }); // only the apps that are open
  [["Spotify", "spotify"], ["Music", "music"]].forEach(function (p) {
    if (!on[p[0]]) return;
    try {
      var a = Application(p[0]);
      var st = c(a.playerState());
      if (st === "stopped") { out.push(p[1] + "\tstopped"); return; }
      var t = a.currentTrack, art = "", sh = "", rp = "";
      if (p[1] === "spotify") {
        try { art = c(t.artworkUrl()); } catch (e) {}
        try { sh = c(a.shuffling()); rp = c(a.repeating()); } catch (e) {}
      } else {
        try { sh = c(a.shuffleEnabled()); rp = c(a.songRepeat()); } catch (e) {}
      }
      out.push([p[1], st, c(t.name()), c(t.artist()), c(t.album()), c(a.playerPosition()), c(t.duration()), art, sh, rp].join("\t"));
    } catch (e) {}
  });
  // YouTube in a browser: the playing tab's song (the page's own media info when the browser lets
  // Apple Events run JavaScript — View → Developer → Allow JavaScript from Apple Events — else the
  // tab's title, and Orbit guesses the position)
  var js = "(function(){var v=document.querySelector('video'),m=navigator.mediaSession&&navigator.mediaSession.metadata;" +
    "return [v?(v.paused?'paused':'playing'):'none',m&&m.title?m.title:document.title,m&&m.artist?m.artist:'',v?v.currentTime:'',v?v.duration:''].join('\\u0001')})()";
  var yt = null, isYT = function (u) { return /youtube\.com\/watch|music\.youtube\.com/.test(String(u)); };
  // Spotify or Music playing wins anyway: then the browsers aren't asked at all
  var busy = out.some(function (l) { return l.split("\t")[1] === "playing"; });
  ["Google Chrome", "Microsoft Edge", "Brave Browser", "Arc", "Vivaldi", "Safari"].forEach(function (name) {
    if (busy || !on[name] || (yt && yt[1] === "playing")) return;
    try {
      var a = Application(name);
      a.windows().forEach(function (w) {
        var urls = [];
        try { urls = w.tabs.url(); } catch (e) { return; } // every tab's address in one question
        urls.forEach(function (u, i) {
          if (yt && yt[1] === "playing") return;
          if (!isYT(u)) return;
          var t = w.tabs[i];
          var title = name === "Safari" ? t.name() : t.title(), r = null;
          try { r = String(name === "Safari" ? a.doJavaScript(js, { in: t }) : t.execute({ javascript: js })).split("\u0001"); } catch (e) {}
          var line = r && r.length >= 5 && r[0] !== "none" ?
            ["youtube", r[0], c(r[1]), c(r[2]), "", c(r[3]), c(r[4]), "", "", ""] :
            ["youtube", "playing", c(title), "", "", "?", "", "", "", ""];
          if (!yt || line[1] === "playing") yt = line;
        });
      });
    } catch (e) {}
  });
  if (yt) out.push(yt.join("\t"));
  return out.join("\n");
}`

// macPlayerIDs: bundle id → the name the script asks for (Spotify and Music first).
var macPlayerIDs = [][2]string{{"com.spotify.client", "Spotify"}, {"com.apple.Music", "Music"}, {"com.google.Chrome", "Google Chrome"},
	{"com.microsoft.edgemac", "Microsoft Edge"}, {"com.brave.Browser", "Brave Browser"}, {"company.thebrowser.Browser", "Arc"},
	{"com.vivaldi.Vivaldi", "Vivaldi"}, {"com.apple.Safari", "Safari"}}

// playersFrom: of the running apps' bundle ids ("|"-separated), the players the script should ask.
func playersFrom(ids string) []string {
	on := map[string]bool{}
	for _, id := range strings.Split(ids, "|") {
		on[id] = true
	}
	var out []string
	for _, p := range macPlayerIDs {
		if on[p[0]] {
			out = append(out, p[1])
		}
	}
	return out
}

// parseMacPlayers: the script's answer → the player to follow.
func parseMacPlayers(out string) (macNowPlaying, bool) {
	var sp, mu, yt macNowPlaying
	var spOK, muOK, ytOK bool
	for _, ln := range strings.Split(out, "\n") {
		n, ok := parseMacNowPlaying(ln)
		switch n.App {
		case "spotify":
			sp, spOK = n, ok
		case "music":
			mu, muOK = n, ok
		case "youtube":
			yt, ytOK = n, ok
		}
	}
	return pickMacPlayer(sp, mu, yt, spOK, muOK, ytOK)
}
