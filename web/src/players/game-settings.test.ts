import { describe, expect, it } from 'vitest'
import en from './locales/en.json'
import ja from './locales/ja.json'
import ko from './locales/ko.json'
import zh from './locales/zh-Hans.json'
import {
  gameLanguages,
  mute,
  plainOptions,
  playScreenSwitches,
  presenceVisibilities,
  scoreTableCourses,
  scoreTableScopes,
  songLanguages,
  songSecondLanguages,
  soundChoices,
  soundCount,
  speedChoices,
  speedLabel,
  speeds,
  timingDisplays,
} from './game-settings'

describe('a player’s game settings', () => {
  it('offers the speeds of the game’s option panel', () => {
    expect(speeds).toHaveLength(22)
    expect(speeds.slice(0, 3)).toEqual([1, 2, 3])
    expect(speeds.slice(-3)).toEqual([20, 30, 40])
    expect(speedLabel(10)).toBe('1.0')
    expect(speedLabel(1)).toBe('0.1')
    expect(speedLabel(40)).toBe('4.0')
  })

  it('keeps a speed the panel does not step to among the choices', () => {
    expect(speedChoices(plainOptions.speed)).toEqual(speeds)
    const choices = speedChoices(25)
    expect(choices).toHaveLength(23)
    expect(choices.slice(-4)).toEqual([20, 25, 30, 40])
  })

  it('offers every named sound, then mute', () => {
    const choices = soundChoices(0)
    expect(choices).toHaveLength(soundCount + 1)
    expect(choices[0]).toBe(0)
    expect(choices.at(-1)).toBe(mute)
    expect(soundChoices(mute)).toEqual(choices)
    expect(soundChoices(30).slice(-2)).toEqual([30, mute])
  })

  it('names every sound in every language', () => {
    for (const words of [zh, en, ja, ko]) {
      const names = Object.keys(words.gameSettings.sounds)
      expect(names).toEqual(Array.from({ length: soundCount }, (_, i) => String(i)))
    }
  })

  it('offers what the game’s score table counts, as the server names it', () => {
    expect(scoreTableCourses).toEqual(['oni_ura', 'easy', 'normal', 'hard', 'oni', 'ura'])
    expect(scoreTableScopes).toEqual(['folder', 'all'])
  })

  it('names the score table’s settings in every language', () => {
    for (const words of [zh, en, ja, ko]) {
      const s = words.gameSettings
      for (const text of [
        s.scoreTable,
        s.scoreTableHint,
        s.scoreTableCourses,
        s.scoreTableScope,
        s.scoreTableScopeFolder,
        s.scoreTableScopeAll,
      ])
        expect(text).toBeTruthy()
    }
  })

  it('offers the game’s languages, as the server names them, in every language', () => {
    expect(gameLanguages).toEqual(['en', 'ja', 'zh'])
    expect(songLanguages).toEqual(['interface', 'origin', 'en', 'ja', 'zh'])
    expect(songSecondLanguages).toEqual(['origin', 'en', 'ja', 'zh', 'off'])
    for (const words of [zh, en, ja, ko]) {
      const s = words.gameSettings
      for (const text of [
        s.languages,
        s.languagesHint,
        s.interfaceLanguage,
        s.songLanguage,
        s.songSecondLanguage,
        s.languageInterface,
        s.languageOrigin,
        s.languageOff,
      ])
        expect(text).toBeTruthy()
    }
  })

  it('offers the game’s timing displays, in its order', () => {
    expect(timingDisplays).toEqual(['good_ok', 'ok', 'off'])
    expect(playScreenSwitches).toEqual(['judgeCounter', 'practiceTimingReview'])
  })

  it('names the play screen’s settings in every language', () => {
    for (const words of [zh, en, ja, ko]) {
      const s = words.gameSettings
      for (const text of [
        s.playScreen,
        s.playScreenHint,
        s.timingDisplay,
        s.timingDisplayGoodOk,
        s.timingDisplayOk,
        s.judgeCounter,
        s.practiceTimingReview,
        s.on,
        s.off,
      ])
        expect(text).toBeTruthy()
    }
  })

  it('offers who may see the player’s presence, as the server names it, the default first', () => {
    expect(presenceVisibilities).toEqual(['everyone', 'mutual', 'nobody'])
  })

  it('names the presence settings in every language', () => {
    for (const words of [zh, en, ja, ko]) {
      const s = words.gameSettings
      for (const text of [
        s.presence,
        s.presenceHint,
        s.presenceVisibility,
        s.presenceEveryone,
        s.presenceMutual,
        s.presenceNobody,
        s.friendOnlineNotice,
      ])
        expect(text).toBeTruthy()
    }
  })
})
