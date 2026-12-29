import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import { ChoiceSelect } from '@players/components/choice-select'
import {
  gameLanguageNames,
  gameLanguages,
  mute,
  plainOptions,
  playScreenSwitches,
  presenceVisibilities,
  randomModes,
  scoreTableCourses,
  scoreTableScopes,
  soundChoices,
  songLanguages,
  songSecondLanguages,
  soundCount,
  speedChoices,
  speedLabel,
  type GameLanguage,
  type GameSettings,
  type GameSettingsPatch,
  type PlayOptions,
  type PresenceVisibility,
  type RandomMode,
  type ScoreTableCourses,
  type ScoreTableScope,
  type SongLanguage,
  type SongSecondLanguage,
  type TimingDisplay,
  timingDisplays,
} from '@players/game-settings'
import { Notice } from '@players/notice'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { EmptyState } from '@sitekit/components/empty-state'
import { buttonVariants } from '@sitekit/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@sitekit/components/ui/card'
import { Checkbox } from '@sitekit/components/ui/checkbox'
import { Skeleton } from '@sitekit/components/ui/skeleton'

export const gameSettingsPage = '/me/game-settings'

/** The choice that takes a setting back: it follows the device again. */
const device = 'device'

/** A switch's choices beside the device: as a select's values. */
const on = 'on'
const off = 'off'

/**
 * The page's cards, laid out by the room the page has, not the window: the menu beside it opens
 * and closes. One column on a phone; then the short cards in a column beside the long one, which
 * is about as tall as the two together; and each card a column of its own on a wide screen.
 */
function Cards({ short, long }: { short: ReactNode; long: ReactNode }) {
  return (
    <div className="@container">
      <div className="grid items-start gap-5 @3xl:grid-cols-2 @7xl:grid-cols-3">
        <div className="grid gap-5 @7xl:contents">{short}</div>
        {long}
      </div>
    </div>
  )
}

/** One card: what its settings are about, a line on what they do, and the settings. */
function Group({ title, hint, children }: { title: string; hint: string; children: ReactNode }) {
  return (
    <Card>
      <CardHeader>
        <CardTitle>{title}</CardTitle>
        <CardDescription>{hint}</CardDescription>
      </CardHeader>
      <CardContent>{children}</CardContent>
    </Card>
  )
}

/** A card's settings, one to a line. */
function Rows({ children, testId }: { children: ReactNode; testId?: string }) {
  return (
    <div className="divide-y" data-testid={testId}>
      {children}
    </div>
  )
}

const row =
  'flex flex-wrap items-center justify-between gap-x-4 gap-y-2 py-2.5 text-sm font-medium first:pt-0 last:pb-0'

/** One setting: what it is at the left, its control at the right. */
function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className={row}>
      <span>{label}</span>
      {children}
    </div>
  )
}

/** A setting that is on or off: the whole line turns it. */
function CheckRow({
  label,
  checked,
  disabled,
  onChange,
}: {
  label: string
  checked: boolean
  disabled: boolean
  onChange: (checked: boolean) => void
}) {
  return (
    <label className={row}>
      {label}
      <Checkbox checked={checked} disabled={disabled} onCheckedChange={onChange} />
    </label>
  )
}

/**
 * The signed-in player's own game settings, which the game reads when they sign in to it. Each
 * change is kept at once; a setting taken back follows the device the player plays on.
 */
export function GameSettingsPage() {
  const { t } = useTranslation()
  const session = useSession()
  const user = session.user
  const read = useQuery({ ...playerQueries.myGameSettings(), enabled: !!user })
  const { busy, run } = useRun()
  if (session.loading) return <p role="status">{t('messages.loadingAccount')}</p>
  if (!user)
    return (
      <EmptyState title={t('messages.signInRequired')}>
        <a
          className={buttonVariants({ variant: 'default', size: 'default' })}
          href={endpoints.login(gameSettingsPage)}
        >
          {t('messages.signIn')}
        </a>
      </EmptyState>
    )
  const settings = read.data
  const change = (patch: GameSettingsPatch) =>
    // The page shows what was kept once it has read the settings again; only a failure is told.
    void run(() =>
      api<{ settings: GameSettings }>(
        endpoints.myGameSettings,
        jsonRequest('PATCH', patch, session.csrfToken),
      ),
    )
  const options = settings?.playOptions
  const setOption = (changed: Partial<PlayOptions>) =>
    change({ playOptions: { ...(options ?? plainOptions), ...changed } })

  const courseNames: Record<ScoreTableCourses, string> = {
    oni_ura: `${t('courses.Oni')} + ${t('courses.Edit')}`,
    easy: t('courses.Easy'),
    normal: t('courses.Normal'),
    hard: t('courses.Hard'),
    oni: t('courses.Oni'),
    ura: t('courses.Edit'),
  }
  const scopeNames: Record<ScoreTableScope, string> = {
    folder: t('gameSettings.scoreTableScopeFolder'),
    all: t('gameSettings.scoreTableScopeAll'),
  }
  const randomNames: Record<RandomMode, string> = {
    none: t('gameSettings.randomNone'),
    kimagure: t('gameSettings.kimagure'),
    detarame: t('gameSettings.detarame'),
  }
  const timingNames: Record<TimingDisplay, string> = {
    good_ok: t('gameSettings.timingDisplayGoodOk'),
    ok: t('gameSettings.timingDisplayOk'),
    off: t('gameSettings.off'),
  }
  const songLanguageNames: Record<SongLanguage, string> = {
    interface: t('gameSettings.languageInterface'),
    origin: t('gameSettings.languageOrigin'),
    ...gameLanguageNames,
  }
  const songSecondLanguageNames: Record<SongSecondLanguage, string> = {
    origin: t('gameSettings.languageOrigin'),
    ...gameLanguageNames,
    off: t('gameSettings.languageOff'),
  }
  const visibilityNames: Record<PresenceVisibility, string> = {
    everyone: t('gameSettings.presenceEveryone'),
    mutual: t('gameSettings.presenceMutual'),
    nobody: t('gameSettings.presenceNobody'),
  }
  const switchNames = {
    judgeCounter: t('gameSettings.judgeCounter'),
    practiceTimingReview: t('gameSettings.practiceTimingReview'),
  }
  const soundName = (sound: number) =>
    sound === mute
      ? t('gameSettings.mute')
      : sound < soundCount
        ? t(`gameSettings.sounds.${sound}` as 'gameSettings.sounds.0')
        : t('gameSettings.soundNumber', { number: sound })

  return (
    <div className="space-y-6">
      <div className="space-y-2">
        <h1 className="text-2xl font-extrabold tracking-tight sm:text-3xl">
          {t('gameSettings.heading')}
        </h1>
        <p className="max-w-3xl text-sm text-muted-foreground">{t('gameSettings.intro')}</p>
      </div>
      {!settings && read.error && <Notice>{read.error.message}</Notice>}
      {!settings ? (
        !read.error && (
          <Cards
            short={
              <>
                <Skeleton className="h-52 rounded-[24px]" />
                <Skeleton className="h-64 rounded-[24px]" />
              </>
            }
            long={<Skeleton className="h-48 rounded-[24px]" />}
          />
        )
      ) : (
        <Cards
          short={
            <>
              <Group title={t('gameSettings.languages')} hint={t('gameSettings.languagesHint')}>
                <Rows testId="language-settings">
                  <Row label={t('gameSettings.interfaceLanguage')}>
                    <ChoiceSelect
                      label={t('gameSettings.interfaceLanguage')}
                      value={settings.interfaceLanguage ?? device}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({
                          interfaceLanguage: value === device ? null : (value as GameLanguage),
                        })
                      }
                      items={[
                        { value: device, label: t('gameSettings.followDevice') },
                        ...gameLanguages.map((value) => ({
                          value,
                          label: gameLanguageNames[value],
                        })),
                      ]}
                    />
                  </Row>
                  <Row label={t('gameSettings.songLanguage')}>
                    <ChoiceSelect
                      label={t('gameSettings.songLanguage')}
                      value={settings.songLanguage ?? device}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({
                          songLanguage: value === device ? null : (value as SongLanguage),
                        })
                      }
                      items={[
                        { value: device, label: t('gameSettings.followDevice') },
                        ...songLanguages.map((value) => ({
                          value,
                          label: songLanguageNames[value],
                        })),
                      ]}
                    />
                  </Row>
                  <Row label={t('gameSettings.songSecondLanguage')}>
                    <ChoiceSelect
                      label={t('gameSettings.songSecondLanguage')}
                      value={settings.songSecondLanguage ?? device}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({
                          songSecondLanguage:
                            value === device ? null : (value as SongSecondLanguage),
                        })
                      }
                      items={[
                        { value: device, label: t('gameSettings.followDevice') },
                        ...songSecondLanguages.map((value) => ({
                          value,
                          label: songSecondLanguageNames[value],
                        })),
                      ]}
                    />
                  </Row>
                </Rows>
              </Group>

              <Group title={t('gameSettings.scoreTable')} hint={t('gameSettings.scoreTableHint')}>
                <Rows>
                  <Row label={t('gameSettings.scoreTableCourses')}>
                    <ChoiceSelect
                      label={t('gameSettings.scoreTableCourses')}
                      value={settings.scoreTableCourses ?? device}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({
                          scoreTableCourses: value === device ? null : (value as ScoreTableCourses),
                        })
                      }
                      items={[
                        { value: device, label: t('gameSettings.followDevice') },
                        ...scoreTableCourses.map((value) => ({
                          value,
                          label: courseNames[value],
                        })),
                      ]}
                    />
                  </Row>
                  <Row label={t('gameSettings.scoreTableScope')}>
                    <ChoiceSelect
                      label={t('gameSettings.scoreTableScope')}
                      value={settings.scoreTableScope ?? device}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({
                          scoreTableScope: value === device ? null : (value as ScoreTableScope),
                        })
                      }
                      items={[
                        { value: device, label: t('gameSettings.followDevice') },
                        ...scoreTableScopes.map((value) => ({ value, label: scopeNames[value] })),
                      ]}
                    />
                  </Row>
                </Rows>
              </Group>

              <Group title={t('gameSettings.playScreen')} hint={t('gameSettings.playScreenHint')}>
                <Rows>
                  <Row label={t('gameSettings.timingDisplay')}>
                    <ChoiceSelect
                      label={t('gameSettings.timingDisplay')}
                      value={settings.timingDisplay ?? device}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({
                          timingDisplay: value === device ? null : (value as TimingDisplay),
                        })
                      }
                      items={[
                        { value: device, label: t('gameSettings.followDevice') },
                        ...timingDisplays.map((value) => ({ value, label: timingNames[value] })),
                      ]}
                    />
                  </Row>
                  {playScreenSwitches.map((name) => {
                    const value = settings[name]
                    return (
                      <Row key={name} label={switchNames[name]}>
                        <ChoiceSelect
                          label={switchNames[name]}
                          value={value === undefined ? device : value ? on : off}
                          disabled={busy}
                          onValueChange={(chosen) =>
                            change({ [name]: chosen === device ? null : chosen === on })
                          }
                          items={[
                            { value: device, label: t('gameSettings.followDevice') },
                            { value: on, label: t('gameSettings.on') },
                            { value: off, label: t('gameSettings.off') },
                          ]}
                        />
                      </Row>
                    )
                  })}
                </Rows>
              </Group>

              {/* Of the account, not a device's default: there is no device to follow. */}
              <Group title={t('gameSettings.presence')} hint={t('gameSettings.presenceHint')}>
                <Rows testId="presence-settings">
                  <Row label={t('gameSettings.presenceVisibility')}>
                    <ChoiceSelect
                      label={t('gameSettings.presenceVisibility')}
                      value={settings.presenceVisibility ?? presenceVisibilities[0]}
                      disabled={busy}
                      onValueChange={(value) =>
                        change({ presenceVisibility: value as PresenceVisibility })
                      }
                      items={presenceVisibilities.map((value) => ({
                        value,
                        label: visibilityNames[value],
                      }))}
                    />
                  </Row>
                  <CheckRow
                    label={t('gameSettings.friendOnlineNotice')}
                    checked={settings.friendOnlineNotice ?? true}
                    disabled={busy}
                    onChange={(friendOnlineNotice) => change({ friendOnlineNotice })}
                  />
                </Rows>
              </Group>
            </>
          }
          long={
            <Group title={t('gameSettings.playOptions')} hint={t('gameSettings.playOptionsHint')}>
              <div className="space-y-4">
                <label className="flex items-center gap-2 text-sm font-medium">
                  <Checkbox
                    checked={!!options}
                    disabled={busy}
                    onCheckedChange={(checked) =>
                      change({ playOptions: checked ? plainOptions : null })
                    }
                  />
                  {t('gameSettings.ownOptions')}
                </label>
                {!options ? (
                  <p className="text-sm text-muted-foreground">{t('gameSettings.ownOptionsOff')}</p>
                ) : (
                  <Rows testId="own-play-options">
                    <Row label={t('gameSettings.speed')}>
                      <ChoiceSelect
                        label={t('gameSettings.speed')}
                        value={String(options.speed)}
                        disabled={busy}
                        onValueChange={(value) => setOption({ speed: Number(value) })}
                        items={speedChoices(options.speed).map((speed) => ({
                          value: String(speed),
                          label: speedLabel(speed),
                        }))}
                      />
                    </Row>
                    <CheckRow
                      label={t('gameSettings.doron')}
                      checked={options.doron}
                      disabled={busy}
                      onChange={(doron) => setOption({ doron })}
                    />
                    <CheckRow
                      label={t('gameSettings.abekobe')}
                      checked={options.abekobe}
                      disabled={busy}
                      onChange={(abekobe) => setOption({ abekobe })}
                    />
                    <Row label={t('gameSettings.random')}>
                      <ChoiceSelect
                        label={t('gameSettings.random')}
                        value={options.random}
                        disabled={busy}
                        onValueChange={(value) => setOption({ random: value as RandomMode })}
                        items={randomModes.map((value) => ({ value, label: randomNames[value] }))}
                      />
                    </Row>
                    <Row label={t('gameSettings.neiro')}>
                      <ChoiceSelect
                        label={t('gameSettings.neiro')}
                        value={String(options.neiro)}
                        disabled={busy}
                        onValueChange={(value) => setOption({ neiro: Number(value) })}
                        items={soundChoices(options.neiro).map((sound) => ({
                          value: String(sound),
                          label: soundName(sound),
                        }))}
                      />
                    </Row>
                  </Rows>
                )}
              </div>
            </Group>
          }
        />
      )}
    </div>
  )
}
