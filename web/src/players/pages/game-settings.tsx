import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import { useQuery } from '@tanstack/react-query'
import { api, jsonRequest } from '@players/api/client'
import { endpoints } from '@players/api/endpoints'
import { ChoiceSelect } from '@players/components/choice-select'
import {
  mute,
  plainOptions,
  playScreenSwitches,
  randomModes,
  scoreTableCourses,
  soundChoices,
  soundCount,
  speedChoices,
  speedLabel,
  type GameSettings,
  type GameSettingsPatch,
  type PlayOptions,
  type RandomMode,
  type ScoreTableCourses,
  type TimingDisplay,
  timingDisplays,
} from '@players/game-settings'
import { Notice } from '@players/notice'
import { playerQueries } from '@players/queries'
import { useSession } from '@players/session'
import { useRun } from '@players/use-run'
import { EmptyState } from '@sitekit/components/empty-state'
import { buttonVariants } from '@sitekit/components/ui/button'
import { Card, CardContent, CardHeader, CardTitle } from '@sitekit/components/ui/card'
import { Checkbox } from '@sitekit/components/ui/checkbox'
import { Skeleton } from '@sitekit/components/ui/skeleton'

export const gameSettingsPage = '/me/game-settings'

/** The choice that takes a setting back: it follows the device again. */
const device = 'device'

/** A switch's choices beside the device: as a select's values. */
const on = 'on'
const off = 'off'

/** One setting: what it is at the left, its control at the right. */
function Row({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="flex flex-wrap items-center justify-between gap-x-6 gap-y-2">
      <span className="text-sm font-medium">{label}</span>
      {children}
    </div>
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
        !read.error && <Skeleton className="h-64 w-full rounded-3xl" />
      ) : (
        <>
          <Card className="rounded-3xl">
            <CardHeader>
              <CardTitle>{t('gameSettings.scoreTable')}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <p className="text-sm text-muted-foreground">{t('gameSettings.scoreTableHint')}</p>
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
                    ...scoreTableCourses.map((value) => ({ value, label: courseNames[value] })),
                  ]}
                />
              </Row>
            </CardContent>
          </Card>

          <Card className="rounded-3xl">
            <CardHeader>
              <CardTitle>{t('gameSettings.playScreen')}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-3">
              <p className="text-sm text-muted-foreground">{t('gameSettings.playScreenHint')}</p>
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
            </CardContent>
          </Card>

          <Card className="rounded-3xl">
            <CardHeader>
              <CardTitle>{t('gameSettings.playOptions')}</CardTitle>
            </CardHeader>
            <CardContent className="space-y-4">
              <p className="text-sm text-muted-foreground">{t('gameSettings.playOptionsHint')}</p>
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
                <div className="space-y-3" data-testid="own-play-options">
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
                  <Row label={t('gameSettings.doron')}>
                    <Checkbox
                      aria-label={t('gameSettings.doron')}
                      checked={options.doron}
                      disabled={busy}
                      onCheckedChange={(checked) => setOption({ doron: Boolean(checked) })}
                    />
                  </Row>
                  <Row label={t('gameSettings.abekobe')}>
                    <Checkbox
                      aria-label={t('gameSettings.abekobe')}
                      checked={options.abekobe}
                      disabled={busy}
                      onCheckedChange={(checked) => setOption({ abekobe: Boolean(checked) })}
                    />
                  </Row>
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
                </div>
              )}
            </CardContent>
          </Card>
        </>
      )}
    </div>
  )
}
