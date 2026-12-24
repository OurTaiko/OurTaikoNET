package presence

import (
	"reflect"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)

// settled is a board that has stood long enough to tell news.
func settled() (*Board, time.Time) {
	return NewBoard(t0), t0.Add(Settling)
}

func game(activity string) Doing { return Doing{Client: Game, Activity: activity} }
func site(activity string) Doing { return Doing{Client: Web, Activity: activity} }

func TestAPlayerIsOnlineWhileAReportStands(t *testing.T) {
	b, now := settled()
	b.Report("a", "seat-1", game("menu"), 0, now)
	if got := b.Of([]string{"a", "b"}, now.Add(TTL-time.Second)); len(got) != 1 || got["a"].Activity != "menu" || !got["a"].Since.Equal(now) {
		t.Fatal(got)
	}
	if got := b.Of([]string{"a"}, now.Add(TTL)); len(got) != 0 {
		t.Fatal("after its time", got)
	}
	// Their time having run out, they were last seen when they last reported.
	if left := b.Sweep(now.Add(TTL)); !reflect.DeepEqual(left, []Left{{"a", now, Game}}) {
		t.Fatal(left)
	}
	if left := b.Sweep(now.Add(TTL)); left != nil {
		t.Fatal("told twice", left)
	}
}

func TestAReportStandsForAsLongAsItAsksWithinBounds(t *testing.T) {
	for asked, stands := range map[time.Duration]time.Duration{0: TTL, time.Second: MinTTL, 5 * time.Minute: 5 * time.Minute, time.Hour: MaxTTL} {
		b, now := settled()
		b.Report("a", "seat-1", game(Playing), asked, now)
		if len(b.Of([]string{"a"}, now.Add(stands-time.Second))) != 1 || len(b.Of([]string{"a"}, now.Add(stands))) != 0 {
			t.Fatal(asked, stands)
		}
	}
}

func TestTheForemostSessionSaysWhatThePlayerDoes(t *testing.T) {
	b, now := settled()
	b.Report("a", "tab-1", site("editing"), 0, now)
	if got := b.Of([]string{"a"}, now)["a"]; got.Client != Web || got.Activity != "editing" {
		t.Fatal(got)
	}
	// A game goes before the website, whichever reported last.
	b.Report("a", "seat-1", game("song_select"), 0, now.Add(time.Second))
	b.Report("a", "tab-1", site("browsing"), 0, now.Add(2*time.Second))
	if got := b.Of([]string{"a"}, now.Add(2*time.Second))["a"]; got.Activity != "song_select" {
		t.Fatal(got)
	}
	// A play goes before another game's screen, whichever reported last.
	b.Report("a", "seat-2", Doing{Client: Game, Activity: Playing, Source: "fanmade", ChartID: "c"}, 0, now.Add(3*time.Second))
	b.Report("a", "seat-1", game("menu"), 0, now.Add(4*time.Second))
	if got := b.Of([]string{"a"}, now.Add(4*time.Second))["a"]; got.Activity != Playing || got.ChartID != "c" || !got.Since.Equal(now.Add(3*time.Second)) {
		t.Fatal(got)
	}
	// Saying the same again does not begin it anew; saying something else does.
	b.Report("a", "seat-2", Doing{Client: Game, Activity: Playing, Source: "fanmade", ChartID: "c"}, 0, now.Add(10*time.Second))
	if got := b.Of([]string{"a"}, now.Add(10*time.Second))["a"]; !got.Since.Equal(now.Add(3 * time.Second)) {
		t.Fatal(got)
	}
	if c := b.Count(now.Add(10 * time.Second)); c != (Count{1, 1}) {
		t.Fatal(c)
	}
}

func TestLeavingEndsASessionAtOnce(t *testing.T) {
	b, now := settled()
	b.Report("a", "seat-1", game("menu"), 0, now)
	b.Report("a", "tab-1", site("browsing"), 0, now)
	if last, client := b.Leave("a", "seat-1", now.Add(time.Second)); last || client != Game {
		t.Fatal(last, client)
	}
	if got := b.Of([]string{"a"}, now.Add(time.Second))["a"]; got.Client != Web {
		t.Fatal(got)
	}
	if last, client := b.Leave("a", "tab-1", now.Add(2*time.Second)); !last || client != Web {
		t.Fatal(last, client)
	}
	if last, _ := b.Leave("a", "tab-1", now.Add(3*time.Second)); last {
		t.Fatal("left twice")
	}
	if last, _ := b.Leave("nobody", "tab-1", now); last {
		t.Fatal("nobody left")
	}
	// Who said they left is not also found to have gone.
	if got, left := b.Of([]string{"a"}, now.Add(3*time.Second)), b.Sweep(now.Add(time.Hour)); len(got) != 0 || left != nil {
		t.Fatal(got, left)
	}
}

func TestAPlayerHasSoManySessions(t *testing.T) {
	b, now := settled()
	for i := range MaxSessions + 1 {
		b.Report("a", string(rune('a'+i))+"-session", site("browsing"), 0, now.Add(time.Duration(i)*time.Second))
	}
	// The one that reported longest ago made room: leaving it is leaving nothing.
	if _, client := b.Leave("a", "a-session", now.Add(time.Minute)); client != "" {
		t.Fatal("the oldest session still stands")
	}
	if _, client := b.Leave("a", "b-session", now.Add(time.Minute)); client != Web {
		t.Fatal("the second oldest was ended too")
	}
}

func TestSessionsAreToldWhoCameOnline(t *testing.T) {
	b, now := settled()
	// A session is told nothing of what happened before it began, nor of its own player.
	b.Report("old", "seat-1", game("menu"), 0, now)
	if got := b.Report("me", "seat-1", game("menu"), 0, now.Add(time.Second)); got.News != nil {
		t.Fatal(got.News)
	}
	if got := b.Report("me", "tab-1", site("browsing"), 0, now.Add(2*time.Second)); got.News != nil {
		t.Fatal("of its own player", got.News)
	}
	// Each of a player's sessions is told once of who comes after.
	b.Report("friend", "tab-1", site("browsing"), 0, now.Add(10*time.Second))
	want := []News{{"friend", CameOnline}}
	for _, id := range []string{"seat-1", "tab-1"} {
		kind := game("menu")
		if id == "tab-1" {
			kind = site("browsing")
		}
		if got := b.Report("me", id, kind, 0, now.Add(20*time.Second)); !reflect.DeepEqual(got.News, want) {
			t.Fatal(id, got.News)
		}
		if got := b.Report("me", id, kind, 0, now.Add(21*time.Second)); got.News != nil {
			t.Fatal(id, "told twice", got.News)
		}
	}
	// Opening the game from the website is news of its own; another seat of the game is not.
	b.Report("friend", "seat-1", game("menu"), 0, now.Add(30*time.Second))
	b.Report("friend", "seat-2", game("menu"), 0, now.Add(31*time.Second))
	if got := b.Report("me", "seat-1", game("menu"), 0, now.Add(40*time.Second)); !reflect.DeepEqual(got.News, []News{{"friend", StartedGame}}) {
		t.Fatal(got.News)
	}
}

func TestComingStraightToTheGameIsToldOnce(t *testing.T) {
	b, now := settled()
	b.Report("me", "seat-1", game("menu"), 0, now)
	b.Report("friend", "seat-1", game("menu"), 0, now.Add(time.Second))
	// The website opened beside the game is not an arrival.
	b.Report("friend", "tab-1", site("browsing"), 0, now.Add(2*time.Second))
	if got := b.Report("me", "seat-1", game("menu"), 0, now.Add(10*time.Second)); !reflect.DeepEqual(got.News, []News{{"friend", StartedGame}}) {
		t.Fatal(got.News)
	}
}

func TestAShortAbsenceIsNoNews(t *testing.T) {
	b, now := settled()
	b.Report("me", "seat-1", game(Playing), MaxTTL, now)
	b.Report("friend", "seat-1", game("menu"), 0, now.Add(time.Second))
	// Gone when the report ran out, back within Quiet: a dropped connection, not an arrival.
	back := now.Add(time.Second + TTL + Quiet - time.Second)
	b.Report("friend", "seat-1", game("menu"), 0, back)
	// The first arrival is too old to tell by now, and there is no second.
	if got := b.Report("me", "seat-1", game("menu"), 0, back.Add(time.Second)); got.News != nil {
		t.Fatal(got.News)
	}
	// Gone for Quiet and more, the return is news again.
	b.Leave("friend", "seat-1", back.Add(time.Minute))
	again := back.Add(time.Minute + Quiet)
	b.Report("me", "seat-1", game("menu"), 0, again.Add(-time.Second))
	b.Report("friend", "seat-1", game("menu"), 0, again)
	if got := b.Report("me", "seat-1", game("menu"), 0, again.Add(time.Second)); !reflect.DeepEqual(got.News, []News{{"friend", StartedGame}}) {
		t.Fatal(got.News)
	}
}

func TestABoardJustMadeTellsNoNews(t *testing.T) {
	b := NewBoard(t0)
	b.Report("me", "seat-1", game("menu"), 0, t0)
	b.Report("friend", "seat-1", game("menu"), 0, t0.Add(Settling-time.Second))
	if got := b.Report("me", "seat-1", game("menu"), 0, t0.Add(Settling)); got.News != nil {
		t.Fatal(got.News)
	}
}

func TestAPlayerWhoStaysIsWrittenDownEveryFewMinutes(t *testing.T) {
	b, now := settled()
	if !b.Report("a", "seat-1", game("menu"), 0, now).Save {
		t.Fatal("not at first")
	}
	for at := Interval; at < SaveEvery; at += Interval {
		if b.Report("a", "seat-1", game("menu"), 0, now.Add(at)).Save {
			t.Fatal("too soon", at)
		}
	}
	if !b.Report("a", "seat-1", game("menu"), 0, now.Add(SaveEvery)).Save {
		t.Fatal("not when due")
	}
}

func TestSweepForgetsWhoIsLongGone(t *testing.T) {
	b, now := settled()
	b.Report("a", "seat-1", game("menu"), 0, now)
	b.Sweep(now.Add(TTL + Quiet - time.Second))
	if len(b.players) != 1 || len(b.news) != 0 {
		t.Fatal(len(b.players), len(b.news))
	}
	b.Sweep(now.Add(TTL + Quiet))
	if len(b.players) != 0 {
		t.Fatal("still remembered")
	}
}
