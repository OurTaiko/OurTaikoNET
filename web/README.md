# The OurTaikoNet website

The website of OurTaiko at `net.ourtaiko.org`: one app for both song sources and the players' pages. Its backend is the rest of this repository. Until 2026-11-14 this was a repository of its own, OurTaikoNetWeb; its history is kept here with the same commit hashes.

Status: in production since 2026-11-14; see "Releasing" below.

## How it is put together

The site has three areas, told apart by how the address starts: the two song sources, `/fanmade/…` and `/official/…`, and the pages that belong to no source (home, players, titles, 段位 courses and their packs), at the top. Each has a router and pages of its own, fetched the first time one of its pages is opened; `src/root.tsx` shows one area at a time and moves between them without loading the page anew. What depends on the area (`SOURCE`, `BASE`, `AREA` in `src/kit/source.ts`, the API addresses in `src/kit/api/endpoints.ts`, the words) follows the area being shown, so code reads these when it needs them and never keeps a copy at module level. An address outside all three goes to the source used last.

| Folder                                        | What it is                                                                                                                                                                                            |
| --------------------------------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `src/kit`                                     | What both sources share: pages, components, the API client. From OurTaikoSiteKit's `web/src`                                                                                                          |
| `src/sources/fanmade`, `src/sources/official` | Each source's own parts: its chart card and search, upload form, metadata editor, text. From the two old sites' `web/src`. Loaded only on that source's pages                                         |
| `src/players`                                 | The pages about players, whichever source they play: scores on both, titles, dan badges, nameplate, and for the site's administrator the manage panel (user groups). From OurTaikoProfile's `web/src` |
| `src/TJARenderer`                             | The chart renderer, another project's source kept as it came                                                                                                                                          |
| `../contracts/validation.json`                | Upload rules the backend runs too: one file for both, at the repository's root                                                                                                                        |
| `../contracts/chart-text.json`                | How `chartText` picks a song's name by language; the server's link cards run the same cases                                                                                                           |

The API of a source is under `/api/v1/sources/<source>/`.

The mobile sign-in link sends the browser to
`/api/v2/auth/sso/login` with the current page as its return address. While the account
centre opens, the bottom bar shows a loading label and ignores repeated taps. Coming back
restores the link. Opening it in another tab leaves this page alone.

## Finding charts

The top bar's search box searches the whole site (`src/kit/shell/site-search.tsx`): it goes to
`/search?q=` (`src/players/pages/search.tsx`), a page of no source. Both go by one search of the
site, `src/kit/search/` (`useSiteSearch`):

- each source's songs, by its chart list (`order=relevance`, 24 each): the server matches the
  title and subtitle with their translations (Japanese title, Chinese and other names, the
  romaji written as a title), the charter, the official ID and the chart's number;
- the 段位 courses, each source's events and the title catalog, read whole and matched in the
  browser (`search/catalogs.ts`): a course by its name in any language, its maker, code, the 段位
  it stands for, the packs it is in and its songs' names (a hidden song only for whoever may see
  it), so the dojo and the search find the same courses; a title by its names, description, how it is obtained and its maker; an
  event by its name, ID and description. The dojo, the event pages and the title catalog read the
  same queries, so the lists are read once;
- what the text is the very name of (`search/text.ts`, `directQuery`): a chart's number (a leading
  `#` allowed) or 32-digit ID, asked of both sources' chart pages, and a course's six-character
  code. These lead the page and the suggestions, and Enter in the top bar goes straight to the
  one thing the text names.

Both also find the site's own pages (`search/pages.ts`; the page lists them under its tab of
everything, before the songs): those of the menu (`src/kit/shell/menu.ts`, the one list the menu,
the route and the search read), so only what the visitor may open, by the name the menu gives them
in the visitor's language or by another word for them (`shell.pageAliases` in `src/kit/locales`,
by the item's key; a page added to the menu needs its entry in every language). Enter on a page's
whole name opens it, unless a song of either source is called the same; on an alias it goes to
`/search`.

Text is compared as `normalizeSearch` reads it: full-width forms as ordinary ones, any case,
katakana as hiragana, 級/達 as 级/达, and a search's words in any order (`2026 六段` finds
`2026六段` and the other way round). The page shows its finds under tabs that count them:
everything (six songs of each source, four of each other kind), the official songs, the fanmade
ones, 段位 courses, playlists (by name and description), titles, events, players. A source's songs
link on to that source's library with the same keyword, where its filters are. When the text
finds nothing, its parts are searched instead (`relaxedQueries`: `xyz六段` tries `xyz` and `六段`)
and shown as related finds. While a text is typed the box offers what it names, up to five pages of
the site, four songs of each source and three of each other kind, asked for once the typing pauses,
or the parts to try when nothing matches; while it is empty, what was searched before (the last
eight, kept in this browser only, `src/kit/search-history.ts`). The arrow keys walk the options and
Escape closes them.

A non-empty public search shows results for the current library and a link to the other
library with its count. The count comes from the same chart list API with `pageSize=1`.
If this library has no matches and the other has exactly one, the title links straight to
that chart. The search still works if the other library is unavailable. Clearing the search,
looking at one owner's charts, managing uploads and embedded lists do not ask both sources.

Both the result link and the menu switch carry the submitted keyword, course, star level,
shared category, tag, main constant range, BPM range, focus and common sort order to page one. A source's own categories, event,
file and Nijiiro filters stay behind. Links to individual charts, playlists and scores are
still scoped to their original source. Deploy the updated chart list service before the web app. The advanced range and focus fields apply together, with the same rules on both sources (see Song discovery in the root README). They are the main constant, BPM, length in seconds, note count, strongest skill and
publishing time (`src/kit/discovery-filters.ts`); someone signed in can also ask for charts they
have yet to play, clear, full combo or play all good, which is left out of the request for a
visitor. The library's "random chart" button opens one chart drawn by the server from those the
search and filters match (`src/kit/components/random-chart.tsx`).

Over the results the library has channels (`src/kit/components/library-channels.tsx`): all, the
most liked of the week (`order=top&recent=week`), the most liked of all, new makers
(`newcomer=yes`, Fanmade only) and, for someone signed in, the makers they follow
(`following=yes`). A channel is only a choice of order and filters, so its address can be
shared and the other filters still apply.

The library is a gallery of tiles or a list of rows (`src/kit/library-view.ts`, the player's
choice, kept in this browser). A row (`src/kit/components/chart-row.tsx`) keeps the courses, the
highest main constant, the tempo, the length and the upvotes in columns, for comparing; the list
mode asks the chart list for `with=constants`, which the gallery does not need.

A song without a picture gets a drawn cover in its category's colour. Gallery covers include
the title inside a drum ring (`SongCover`). Small covers in rows leave the name out. The chart
page puts the title beside the cover, so `ChartCover` draws a drum with music notes there.

The floating Don stays between the fixed navigation bars, including after a resize or when
restoring a position saved on a different screen. Dragging it saves the new position.
Let go within reach of a side of the window, it goes to that side at the corner's margin
(`buddyPosition`'s `settle`). The settings sheet lets a signed-in player hide it (it is then not fetched at all) or send it
back to its corner (`src/kit/shell/buddy-setting.ts`).
Tempo labels in cards, details and upload previews show at most three decimal places.
The original BPM is retained for editing and playback.

The chart page groups the cover, title, tempo, duration, play count, audio preview and actions
in one header. On desktop, each course gets one row beside the selected block's constants.
Single, 1P and 2P are separate choices within the row. The choice also controls the chart
image, player, leaderboard, personal record and similar charts. The chart's identifiers,
owners and dates sit below the selector, beside its notes when present. For a short selector
these facts share its column alongside the radar. Only assigned official IDs are shown.

On smaller screens the About tab offers a shortcut for each course. It opens the Chart tab
at that difficulty, keeping the current side if available. The full selector and constants
are on Chart. Leaderboard has its own switch for the same selection. A song registered without
files shows one notice in the header and an upload link for its managers. It has no chart or
leaderboard tabs. Management actions keep their original access rules.

The constants panel names the route's strongest skill: what the list's `focus` filter would
match (`strongest` in `src/kit/discovery-filters.ts`). Under the page come up to six charts of
the same source like the chosen block (`src/kit/similar-charts.ts`,
`src/kit/components/similar-charts.tsx`): the same course, a main constant within 0.3 of the
block's as written, and the same strongest skill, in `order=hot`, through the chart list API. A
branching block goes by its master route. The link beside them opens the library with the same
filters. A block without constants, or one nothing else is like, has no such section.

A chart whose files were replaced says which version it is and keeps an update log under its
facts (`src/kit/components/chart-versions.tsx`): each update's date, its owner's note, and a
word when plays stopped counting with it. The note is asked for where a replacement is confirmed
(`src/kit/replacement-review.tsx`), on both upload pages and in the chart editor.

Where a signed-in player picks a difficulty, the page shows their own record on it: the best
score with the best crown and the play count, linked to that play
(`src/kit/components/my-record.tsx`, the source's `GET /users/{id}/scores?view=best&difficultyId=`).

The player overview shows up to six groups from the first page of recent plays (up to 50
for the selected source or both). It shows the latest play, with the count and best score
within this sample for repeated blocks. Expand a group for the earlier score links. Source,
chart, block, course and side must agree. Old versions and plays without a reliable block ID
are shown individually. All scores still opens the full history.

Over the recent plays the overview sums up every play (`GET /api/v2/users/<id>/stats`): charts
played and those cleared, full-comboed and played all good, a bar for each of the last 30 days,
and the same crowns for each star level. A player without plays has no such panel.

Under it is the player's play report (`src/players/components/player-report.tsx`, `GET
/api/v2/users/<id>/report`): this month, last month, this year or last year (calendar periods
in UTC, `src/players/report.ts`), with the plays, the days played, the crowns of the period and
the five charts played most. It saves as a picture like a play does.

Visitors who are signed out see a welcome card until they dismiss it in that browser.
On phones the two chart links share a row and OurTaikoPlay fills the row below.
To check the layout, open the home page in a fresh browser at 320 CSS pixels and increase
the default font size. Longer labels should wrap inside their buttons and the title should
stay clear of the close button.

The home page shows someone signed in their own last plays under the newest charts, three chart
blocks at most, grouped as on their page (`src/players/components/my-recent.tsx`).

A player's page says how many follow them and lets someone signed in follow or stop
(`src/players/components/follow-button.tsx`). The home page then shows the six newest charts of
the makers they follow, of both sources together
(`src/players/components/followed-charts.tsx`, the chart list's `following=yes`); the library
has the same as a filter, left out of a visitor's request like the one for progress. A follower
is told of a followed maker's new chart in the notification centre (`followed_chart`), which
can be turned off with the other kinds.

A play's page saves the play as a picture (`src/kit/score-card.ts`): the song, the difficulty,
the player, the score with its crown, the judgements and where it stands, drawn in the browser
on a 1200 by 630 canvas and saved as a PNG. It has no cover on it: a picture from another
address would bar the canvas from being saved.

The site says who is online (the backend's "Presence"). While a player is signed in and the page
is shown, the frame reports what the page is (`src/kit/presence.ts`): the website, a chart's page
with the chart, or the editor, never the address. Each tab is a session under a name made up when
it loads; it reports as often as the server's answer asks and when the page becomes another
kind, is silent while hidden, and says it left when it is closed. What is shown
(`src/kit/components/presence.tsx`, read through `src/kit/queries/presence.ts`, which asks of the
players of one moment together and again each minute): a dot on the avatar of a player who is
online, on their page, in the player list, the search and the chats; a line on their page and
over a chat, saying where they are and what they are doing, with the chart linked where its
title can be read, or when they were last seen; and how many are online, in the footer. A player
chooses who sees theirs, and whether the game tells them of friends coming online, among their
game settings (`/me/game-settings`). The website itself shows no news of friends coming online.

## Arranging a playlist

A playlist's owner arranges its songs on its page (`src/kit/playlist-order.tsx`): by dragging a
row's handle (`src/kit/drag-order.ts`; the page scrolls by itself near an edge), with the arrow,
Home and End keys on the handle, by typing a row's new number, or straight to the top or bottom
(on a phone the bottom is reached by a large number). The bar over the list stays in view with
the last change, undo and the way out. A move is shown at once and the next need not wait: an
order is sent whole, one request at a time, and only the newest of those waiting is sent
(`src/kit/latest-only.ts`). A failure goes back to what the server holds. Adding and removing a
song wait for their answer; undoing a removal adds the song again and puts it back in its place.
What can be undone is forgotten when the arranging ends.

## 段位 courses and packs

The courses belong to no source; only their songs do. Their pages are the site's own
(`src/kit/dans/`): `/dans` (the packs, then the courses in no published pack), `/dans/packs/:id`, `/dans/:id`, its
editor and `/dans/new`. The addresses from when they were a source's (`/fanmade/dans/…`,
`/official/dans/…`) lead to these with what followed them kept (`addressNow` in
`src/kit/source.ts`, asked by `src/root.tsx`).

What may be done with a course or a pack is told in one place, `src/kit/dans/rules.ts`; the server
decides, and this keeps the pages from offering what it would refuse:

- a course in a formal pack is locked (`locked`), whether the pack is published or not: only the
  site's administrator edits or deletes it, and directly, without a request. It counts as formal
  (`formal`) and gives badges only once the pack is published;
- a course's songs are of one source while `GET /dans` answers `mixedSources: false`. The first
  song chosen settles which, and the editor says why the other cannot be chosen. A course saved
  with both goes on having the choice;
- packs are kept at `/manage/dan-packs` (`src/players/pages/dan-packs-admin.tsx`) by the managers of
  either source; a formal one only by the site's administrator, the others read it. What keeps a
  course out of a pack (its songs not fixed; for a formal pack no 段位, one taken already, a song
  that cannot be played; in any pack, that it was deleted meanwhile) shows on its row before saving;
- a locked course goes on with a chart that was changed, so the site's administrator is told which
  song changed and when (`src/kit/dans/chart-changes.tsx`, on the course, in the list of packs and
  in the pack's editor, and by the notice `dan_chart_changed`) until they mark it as seen.

The editors of a course and of a pack ask before they are left with changes not saved
(`useLeaveGuard` in `src/kit/leave-guard.ts`): moves within the site go through `src/root.tsx`,
which holds links, `visit()` and the back button until the answer.

## Running

```sh
pnpm install
pnpm dev          # http://127.0.0.1:5173, /api proxied to the backend on 127.0.0.1:8090 (VITE_API_TARGET)
pnpm test         # unit tests
pnpm lint && pnpm format:check && pnpm build
```

## Releasing

`pnpm build` writes the site to `dist/`. The backend serves it: its `WEB_DIR` is a directory of
this build, and every address that is not the API's and not a file gets `index.html`.

A push to `main` that changes anything here runs the repository's
`.github/workflows/deploy.yml` for the website: lint, formatting, tests, build, then the tested
build is uploaded and `../deploy/publish-web.sh` makes it the current one on the server
(`/opt/ourtaiko-net/web/current`, a link to `web/releases/<commit>`). Nothing restarts. When
the same push changes the backend too, the backend is published first. The scripts and styles
of the build before, which pages already open still ask for, are kept beside the new ones for
two weeks. `rollback.yml`, with the part `website`, points the link back at one of the five
builds the server keeps. See the repository's `deploy/README.md`.

## Not here yet

- The browser chart editor's build (431 MB in the old Fanmade site's `public/edit`): where it is to be hosted is undecided, so the editor page has nothing to load.
- The old sites' browser tests (Playwright).
