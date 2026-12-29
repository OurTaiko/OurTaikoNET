// A player's own game settings as the site keeps them (the server's internal/gamesettings) and
// the game reads them: each stands in for a device's default wherever the player plays signed
// in, and one that is not set follows the device.

import { languageNames } from '@sitekit/i18n'

export const scoreTableCourses = ['oni_ura', 'easy', 'normal', 'hard', 'oni', 'ura'] as const
export type ScoreTableCourses = (typeof scoreTableCourses)[number]

/** What the score table counts: the folder the player is in, or every song whatever folder is open. */
export const scoreTableScopes = ['folder', 'all'] as const
export type ScoreTableScope = (typeof scoreTableScopes)[number]

export const randomModes = ['none', 'kimagure', 'detarame'] as const
export type RandomMode = (typeof randomModes)[number]

/** The 演奏オプション every song starts with. オート is not one of them: the game never keeps it. */
export type PlayOptions = {
  /** Tenths: 10 is x1.0. */
  speed: number
  doron: boolean
  abekobe: boolean
  random: RandomMode
  /** A hit-sound set of the game, or `mute`. */
  neiro: number
}

/** Which pressed judgments show their early/late offset beside the lane: 良 and 可, 可, or none. */
export const timingDisplays = ['good_ok', 'ok', 'off'] as const
export type TimingDisplay = (typeof timingDisplays)[number]

/** The languages of the game's interface, by the codes the game calls them. */
export const gameLanguages = ['en', 'ja', 'zh'] as const
export type GameLanguage = (typeof gameLanguages)[number]

/** Each language's own name, the same in every language, as the game writes them. */
export const gameLanguageNames: Record<GameLanguage, string> = {
  en: languageNames.en,
  ja: languageNames.ja,
  zh: languageNames['zh-Hans'],
}

/** What song titles are shown in: the interface's language, the original, or a language. */
export const songLanguages = ['interface', 'origin', ...gameLanguages] as const
export type SongLanguage = (typeof songLanguages)[number]

/** What the small title above a song's title is in: the original, a language, or none. */
export const songSecondLanguages = ['origin', ...gameLanguages, 'off'] as const
export type SongSecondLanguage = (typeof songSecondLanguages)[number]

/** Who may see whether the player is online and what they are doing; the first where none is set. */
export const presenceVisibilities = ['everyone', 'mutual', 'nobody'] as const
export type PresenceVisibility = (typeof presenceVisibilities)[number]

export type GameSettings = {
  scoreTableCourses?: ScoreTableCourses
  scoreTableScope?: ScoreTableScope
  playOptions?: PlayOptions
  timingDisplay?: TimingDisplay
  judgeCounter?: boolean
  practiceTimingReview?: boolean
  interfaceLanguage?: GameLanguage
  songLanguage?: SongLanguage
  songSecondLanguage?: SongSecondLanguage
  // The two about the player's presence are the account's, not a device's default: the server
  // applies them itself, and one that is not set is `everyone` and true.
  presenceVisibility?: PresenceVisibility
  /** Whether the game tells the player when a player they follow, who follows them, comes online. */
  friendOnlineNotice?: boolean
}

/** The settings of the play screen that are on or off. */
export const playScreenSwitches = ['judgeCounter', 'practiceTimingReview'] as const
export type PlayScreenSwitch = (typeof playScreenSwitches)[number]

/** What a PATCH sends: the settings to change, and null for one to follow the device again. */
export type GameSettingsPatch = { [K in keyof GameSettings]?: GameSettings[K] | null }

/** The 音色 that plays nothing. */
export const mute = -1

/** The hit-sound sets the game has, which the pages have names for (gameSettings.sounds). */
export const soundCount = 21

/** What the game's option panel starts from where nothing is set. */
export const plainOptions: PlayOptions = {
  speed: 10,
  doron: false,
  abekobe: false,
  random: 'none',
  neiro: 0,
}

/** The speeds the game's option panel steps through: x0.1 to x2.0, then x3.0 and x4.0. */
export const speeds: readonly number[] = [...Array.from({ length: 20 }, (_, i) => i + 1), 30, 40]

/** A speed as the game shows it: 15 is "1.5". */
export const speedLabel = (speed: number) => (speed / 10).toFixed(1)

/**
 * The speeds to choose from when `current` is the kept one: the panel's, and the kept one
 * among them where it is none of those (the server keeps any tenth from 1 to 40).
 */
export function speedChoices(current: number): number[] {
  return speeds.includes(current) ? [...speeds] : [...speeds, current].sort((a, b) => a - b)
}

/** The 音色 to choose from: every set the pages name, the kept one if it is a later one, then mute. */
export function soundChoices(current: number): number[] {
  const sets = Array.from({ length: soundCount }, (_, i) => i)
  if (current >= soundCount) sets.push(current)
  return [...sets, mute]
}
