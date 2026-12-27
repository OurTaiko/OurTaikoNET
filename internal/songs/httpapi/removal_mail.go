package httpapi

import (
	"fmt"
	"strings"
	"unicode"

	"ourtaiko.dev/net/internal/account"
	"ourtaiko.dev/net/internal/mail"
)

// The mail that tells a chart's owner of its removal. The account center sends the one in the
// owner's language, with the English one below (its accounts/service_mail.py).

// Where an owner turns to who thinks the removal a mistake: the mail's own address is not read.
const (
	discordAddress = "https://discord.gg/5ZRkAuGY9q"
	qqGroupAddress = "https://qm.qq.com/q/UbdxqcTrCm"
)

// removalText is the mail's words in one language.
type removalText struct {
	// subject and removed take the chart's title, greeting the owner's nickname.
	subject, greeting, removed string
	// reason and note come before what they name.
	reason, note string
	reasons      map[string]string
	// again asks not to upload it again; mistake comes before the two addresses.
	again, mistake, qqGroup, signature string
}

var removalTexts = map[string]removalText{
	"en": {
		subject:  "Your chart “%s” has been removed from OurTaiko",
		greeting: "Hi %s,",
		removed:  "Your chart “%s” violates the OurTaiko community rules for uploaded charts and has been removed.",
		reason:   "Reason: ",
		note:     "Note from the administrators: ",
		reasons: map[string]string{
			reasonOfficialContent: "It is an official Bandai Namco chart, or uses official audio. Uploading official Bandai Namco charts or audio is prohibited, as stated on the upload page. The Fanmade section is only for charts you created yourself.",
			reasonNotOwnWork:      "It is someone else's chart, uploaded without their permission. Please upload only charts you created yourself, or have permission to share.",
			reasonInappropriate:   "It contains inappropriate content.",
			reasonNotPlayable:     "It is a test, spam, or a chart that cannot be played properly.",
			reasonOther:           "See the note below.",
		},
		again:     "Please do not upload it again. You are very welcome to share your own original charts.",
		mistake:   "If you think this was a mistake, please contact us:",
		qqGroup:   "QQ group",
		signature: "OurTaiko Team",
	},
	"zh-hans": {
		subject:  "你的谱面《%s》已从 OurTaiko 移除",
		greeting: "%s，你好：",
		removed:  "你上传的谱面《%s》违反了 OurTaiko 社区的谱面上传规定，已被移除。",
		reason:   "原因：",
		note:     "管理员的补充说明：",
		reasons: map[string]string{
			reasonOfficialContent: "这是万代南梦宫的官方谱面，或使用了官方音频。如上传页面所述，禁止上传万代南梦宫官方的谱面与音频；自制谱区只收你自己创作的谱面。",
			reasonNotOwnWork:      "这是他人的谱面，未经许可上传。请只上传自己创作的、或已获得许可的谱面。",
			reasonInappropriate:   "含有不适当的内容。",
			reasonNotPlayable:     "这是测试、垃圾内容，或无法正常游玩的谱面。",
			reasonOther:           "见下方的补充说明。",
		},
		again:     "请不要再次上传它。非常欢迎你分享自己的原创谱面。",
		mistake:   "如果你认为这是误判，请联系我们：",
		qqGroup:   "QQ 群",
		signature: "OurTaiko 团队",
	},
	"ja": {
		subject:  "あなたの譜面「%s」は OurTaiko から削除されました",
		greeting: "%s さん",
		removed:  "あなたが投稿した譜面「%s」は OurTaiko コミュニティの譜面投稿ルールに違反しているため、削除されました。",
		reason:   "理由：",
		note:     "管理者からの補足：",
		reasons: map[string]string{
			reasonOfficialContent: "バンダイナムコの公式譜面、または公式音源を使用した譜面です。投稿ページに記載のとおり、バンダイナムコ公式の譜面や音源の投稿は禁止されています。創作譜面には、ご自身で制作した譜面のみ投稿できます。",
			reasonNotOwnWork:      "他の方の譜面が許可なく投稿されています。ご自身で制作した譜面、または許可を得た譜面のみ投稿してください。",
			reasonInappropriate:   "不適切な内容が含まれています。",
			reasonNotPlayable:     "テスト投稿、スパム、または正常にプレイできない譜面です。",
			reasonOther:           "下記の補足をご覧ください。",
		},
		again:     "この譜面を再度投稿しないでください。ご自身のオリジナル譜面の投稿は大歓迎です。",
		mistake:   "誤りだと思われる場合は、こちらまでご連絡ください：",
		qqGroup:   "QQ グループ",
		signature: "OurTaiko チーム",
	},
	"ko": {
		subject:  "회원님의 채보 “%s”이(가) OurTaiko에서 삭제되었습니다",
		greeting: "%s 님, 안녕하세요.",
		removed:  "회원님이 올린 채보 “%s”은(는) OurTaiko 커뮤니티의 채보 업로드 규정을 위반하여 삭제되었습니다.",
		reason:   "사유: ",
		note:     "관리자의 추가 설명: ",
		reasons: map[string]string{
			reasonOfficialContent: "반다이 남코의 공식 채보이거나 공식 음원을 사용한 채보입니다. 업로드 페이지에 안내된 대로 반다이 남코 공식 채보와 음원의 업로드는 금지되어 있습니다. 창작 채보에는 직접 만든 채보만 올릴 수 있습니다.",
			reasonNotOwnWork:      "다른 사람의 채보를 허락 없이 올린 것입니다. 직접 만들었거나 허락을 받은 채보만 올려 주세요.",
			reasonInappropriate:   "부적절한 내용이 포함되어 있습니다.",
			reasonNotPlayable:     "테스트, 스팸 또는 정상적으로 플레이할 수 없는 채보입니다.",
			reasonOther:           "아래의 추가 설명을 확인해 주세요.",
		},
		again:     "이 채보를 다시 올리지 말아 주세요. 직접 만든 채보를 공유하는 것은 언제나 환영합니다.",
		mistake:   "착오라고 생각되시면 아래로 문의해 주세요:",
		qqGroup:   "QQ 그룹",
		signature: "OurTaiko 팀",
	},
}

// oneLine is s on one line, at most max characters of it: a mail's subject has no line breaks,
// and a title may be of any length.
func oneLine(s string, max int) string {
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsControl(r) || r == '\u2028' || r == '\u2029' }), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max-1]) + "…"
	}
	return s
}

// removalMail is the mail to an owner in every language: which chart, why, the managers' note
// when there is one, and where to turn to.
func removalMail(nickname, title, reason, note, site string) mail.Texts {
	title = oneLine(title, 100)
	texts := mail.Texts{}
	for language, t := range removalTexts {
		parts := []string{}
		// The site has a copy of every nickname soon after it first sees a player.
		if nickname != "" {
			parts = append(parts, fmt.Sprintf(t.greeting, nickname))
		}
		parts = append(parts, fmt.Sprintf(t.removed, title), t.reason+t.reasons[reason])
		if note != "" {
			parts = append(parts, t.note+note)
		}
		parts = append(parts, t.again,
			t.mistake+"\nDiscord: "+discordAddress+"\n"+t.qqGroup+": "+qqGroupAddress,
			t.signature+"\n"+site)
		texts[language] = account.MailText{Subject: fmt.Sprintf(t.subject, title), Body: strings.Join(parts, "\n\n")}
	}
	return texts
}
