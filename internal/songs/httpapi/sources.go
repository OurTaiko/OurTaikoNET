package httpapi

// The song sources. A server serves one of them (Config.Source).

// Fanmade is the source of songs players make and upload themselves.
var Fanmade = &Source{
	Folder:        "fanmade/",
	SessionCookie: "ourtaiko_session",
	OIDCCookie:    "ourtaiko_oidc",
	DefaultReturn: "/upload",
	// Eight, one for each of the official source's (0032_fanmade_eight_categories): rhythm-game
	// stands where that has namco, and game is the games that are not rhythm games. The game
	// draws a category in the frame of its genre, so each has the genre of its counterpart. The
	// bits 64, 128, 256, 512, 2048, 4096 and 8192 were categories once and are never used again;
	// what those said of a song its tags say (tags.go).
	Categories: []categoryEntry{
		{1, Category{ID: "game", Title: "Non-Rhythm Game", TitleTranslations: map[string]string{"en": "Non-Rhythm Game", "ja": "音ゲー以外のゲーム", "ko": "리듬 게임 외 게임", "zh": "非音游"}, Genre: "GAME"}},
		{2, Category{ID: "vocaloid", Title: "Vocaloid", TitleTranslations: map[string]string{"en": "Vocaloid", "ja": "バーチャルシンガー", "ko": "버추얼 싱어", "zh": "虚拟歌手"}, Genre: "VOCALOID"}},
		{4, Category{ID: "pop", Title: "Pop", TitleTranslations: map[string]string{"en": "Pop", "ja": "ポップス", "ko": "팝", "zh": "流行"}, Genre: "J-POP"}},
		{8, Category{ID: "classics", Title: "Classics", TitleTranslations: map[string]string{"en": "Classics", "ja": "クラシック", "ko": "클래식", "zh": "古典"}, Genre: "CLASSICAL"}},
		{16, Category{ID: "variety", Title: "Variety", TitleTranslations: map[string]string{"en": "Variety", "ja": "バラエティ", "ko": "버라이어티", "zh": "综合"}, Genre: "VARIETY"}},
		{32, Category{ID: "anime", Title: "Anime", TitleTranslations: map[string]string{"en": "Anime", "ja": "アニメ", "ko": "애니메이션", "zh": "动画"}, Genre: "ANIME"}},
		{1024, Category{ID: "rhythm-game", Title: "Rhythm Game", TitleTranslations: map[string]string{"en": "Rhythm Game", "ja": "音ゲー", "ko": "리듬 게임", "zh": "音游"}, Genre: "NAMCO"}},
		{16384, Category{ID: "kids", Title: "Kids", TitleTranslations: map[string]string{"en": "Kids", "ja": "キッズ", "ko": "키즈", "zh": "儿童"}, Genre: "CHILDREN"}},
	},
	CategoryIDsSorted:  true,
	PlaylistCategories: map[string]string{"liked": "pop", "following": "vocaloid", "popular": "game", "acclaimed": "classics", "daily": "variety"},
	// Deep blue.
	GenreFrame: 10,
}

// Official is the source of the official game's songs, which its managers keep.
var Official = &Source{
	Official:      true,
	Folder:        "database/",
	SessionCookie: "ourtaiko_db_session",
	OIDCCookie:    "ourtaiko_db_oidc",
	DefaultReturn: "/",
	// In the order of the bits.
	Categories: []categoryEntry{
		{0x01, Category{ID: "namco", Title: "Namco", TitleTranslations: map[string]string{"en": "Namco", "ja": "ナムコオリジナル", "ko": "남코 오리지널", "zh": "南梦宫原创"}, Genre: "ナムコオリジナル"}},
		{0x02, Category{ID: "pop", Title: "Pop", TitleTranslations: map[string]string{"en": "Pop", "ja": "ポップス", "ko": "팝", "zh": "流行音乐"}, Genre: "J-POP"}},
		{0x04, Category{ID: "game", Title: "Game", TitleTranslations: map[string]string{"en": "Game", "ja": "ゲームミュージック", "ko": "게임 음악", "zh": "游戏音乐"}, Genre: "ゲームミュージック"}},
		{0x08, Category{ID: "anime", Title: "Anime", TitleTranslations: map[string]string{"en": "Anime", "ja": "アニメ", "ko": "애니메이션", "zh": "动画"}, Genre: "アニメ"}},
		{0x10, Category{ID: "vocaloid", Title: "Vocaloid", TitleTranslations: map[string]string{"en": "Vocaloid", "ja": "ボーカロイド", "ko": "보컬로이드", "zh": "VOCALOID"}, Genre: "VOCALOID"}},
		{0x20, Category{ID: "variety", Title: "Variety", TitleTranslations: map[string]string{"en": "Variety", "ja": "バラエティ", "ko": "버라이어티", "zh": "综合"}, Genre: "バラエティー"}},
		{0x40, Category{ID: "kids", Title: "Kids", TitleTranslations: map[string]string{"en": "Kids", "ja": "キッズ", "ko": "키즈", "zh": "儿童"}, Genre: "どうよう"}},
		{0x80, Category{ID: "classics", Title: "Classics", TitleTranslations: map[string]string{"en": "Classics", "ja": "クラシック", "ko": "클래식", "zh": "古典"}, Genre: "クラシック"}},
	},
	PlaylistCategories: map[string]string{"liked": "pop", "following": "vocaloid", "popular": "game", "acclaimed": "classics", "daily": "variety"},
	// Orange.
	GenreFrame: 4,
}
