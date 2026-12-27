// The pages that belong to no song source: home, players (their scores on both sources, titles,
// 段位 badges and nameplate), the 段位 dojo, the title catalog and the signed-in player's own titles, the site's
// announcements, messages (chats with other players, the site's notices and 称号中心), and for
// those who manage the site the manage panel.
import type { ReactNode } from 'react'
import { BrowserRouter, Link, Navigate, Route, Routes, useParams } from 'react-router-dom'
import { useTranslation } from 'react-i18next'
import { DocumentLanguage, LanguageProvider } from '@sitekit/language'
import { PageMeta } from '@sitekit/head'
import { ChatsPage } from '@sitekit/chat-center'
import { DanEditorPage } from '@sitekit/dans/editor'
import { DansPage } from '@sitekit/dans/list'
import { DanPackPage } from '@sitekit/dans/packs'
import { DanPage } from '@sitekit/dans/page'
import { EditorPage } from '@sitekit/editor-frame'
import { NotificationProvider } from '@sitekit/notifications'
import { RouterBridge } from '@sitekit/navigation'
import { UsersPage } from '@sitekit/users'
import { catalogues } from './i18n'
import { Layout } from '@players/components/layout'
import { HomePage } from './pages/home'
import { SearchPage } from './pages/search'
import { UserPage } from './pages/user'
import { TitlesPage } from './pages/titles'
import { AdminPage } from './pages/admin'
import { RewardCentrePage } from './pages/rewards'
import { RewardGrantPage } from './pages/reward-grant'
import { RewardRulePage } from './pages/reward-rule'
import { AnnouncementsPage } from './pages/announcements'
import { AnnouncementsAdminPage } from './pages/announcements-admin'
import { EventPage, EventsPage } from './pages/events'
import { EventsAdminPage } from './pages/events-admin'
import { FeaturedPage } from './pages/featured'
import { ManagePage } from './pages/manage'
import { MyTitlesPage } from './pages/my-titles'
import { ModelsPage } from './pages/models'
import { ModelsAdminPage } from './pages/models-admin'
import { MyModelsPage } from './pages/my-models'
import { GameSettingsPage } from './pages/game-settings'
import { VisitsPage } from './pages/visits'
import { ComplaintsAdminPage } from './pages/complaints-admin'
import { DanChangesPage } from './pages/dan-changes'
import { DanPackEditorPage, DanPacksAdminPage } from './pages/dan-packs-admin'
import { TagsPage } from './pages/tags'
import '../styles.css'

function NotFound() {
  const { t } = useTranslation()
  return (
    <div className="flex flex-col items-center justify-center gap-4 rounded-[28px] border border-dashed bg-card/60 px-6 py-16 text-center">
      <PageMeta title={t('messages.pageNotFound')} noindex />
      <h1 className="text-2xl font-extrabold tracking-tight">{t('messages.pageNotFound')}</h1>
      <Link to="/">{t('messages.backHome')}</Link>
    </div>
  )
}

// A player's page used to be /players/users/<id>.
function OldUserAddress() {
  const { id = '' } = useParams()
  return <Navigate to={`/players/${id}`} replace />
}

/** A page that names itself and is kept out of search results: the visitor's own or staff's. */
function Private({ title, children }: { title: string; children: ReactNode }) {
  return (
    <>
      <PageMeta title={title} noindex />
      {children}
    </>
  )
}

function App() {
  const { t } = useTranslation()
  return (
    <BrowserRouter>
      <RouterBridge />
      <NotificationProvider>
        <LanguageProvider>
          <DocumentLanguage />
          <Routes>
            <Route element={<Layout />}>
              <Route index element={<HomePage />} />
              <Route
                path="players"
                element={
                  <>
                    <PageMeta title={t('shell.directory')} description={t('meta.players')} />
                    <UsersPage />
                  </>
                }
              />
              <Route
                path="edit"
                element={
                  <>
                    <PageMeta title={t('shell.editor')} description={t('meta.editor')} />
                    <EditorPage />
                  </>
                }
              />
              <Route path="search" element={<SearchPage />} />
              <Route path="players/users/:id" element={<OldUserAddress />} />
              <Route path="players/:id" element={<UserPage />} />
              <Route path="dans" element={<DansPage />} />
              <Route path="dans/new" element={<DanEditorPage />} />
              <Route path="dans/packs" element={<Navigate to="/dans" replace />} />
              <Route path="dans/packs/:id" element={<DanPackPage />} />
              <Route path="dans/:id" element={<DanPage />} />
              <Route path="dans/:id/comments/:commentId" element={<DanPage />} />
              <Route path="dans/:id/edit" element={<DanEditorPage />} />
              <Route
                path="titles"
                element={
                  <>
                    <PageMeta title={t('shell.titles')} description={t('meta.titles')} />
                    <TitlesPage />
                  </>
                }
              />
              <Route
                path="models"
                element={
                  <>
                    {/* Being tried out: no menu leads here yet, only the address. */}
                    <PageMeta title={t('shell.models')} description={t('models.about')} noindex />
                    <ModelsPage />
                  </>
                }
              />
              <Route
                path="me/titles"
                element={
                  <Private title={t('shell.myTitles')}>
                    <MyTitlesPage />
                  </Private>
                }
              />
              <Route
                path="me/models"
                element={
                  <Private title={t('models.mine')}>
                    <MyModelsPage />
                  </Private>
                }
              />
              <Route
                path="me/game-settings"
                element={
                  <Private title={t('gameSettings.heading')}>
                    <GameSettingsPage />
                  </Private>
                }
              />
              <Route
                path="announcements"
                element={
                  <>
                    <PageMeta
                      title={t('announcements.heading')}
                      description={t('meta.announcements')}
                    />
                    <AnnouncementsPage />
                  </>
                }
              />
              <Route
                path="events"
                element={
                  <>
                    <PageMeta
                      title={t('events.heading')}
                      description={t('events.metaDescription')}
                    />
                    <EventsPage />
                  </>
                }
              />
              <Route path="events/:id" element={<EventPage />} />
              <Route
                path="chats"
                element={
                  <Private title={t('chat.title')}>
                    <ChatsPage />
                  </Private>
                }
              />
              <Route
                path="chats/:id"
                element={
                  <Private title={t('chat.title')}>
                    <ChatsPage />
                  </Private>
                }
              />
              {/* The notices were a page of their own; they are a chat now. */}
              <Route path="notifications" element={<Navigate to="/chats/system" replace />} />
              <Route path="manage">
                <Route index element={<NotFound />} />
                <Route
                  path="titles"
                  element={
                    <Private title={t('shell.titleAdmin')}>
                      <AdminPage />
                    </Private>
                  }
                />
                <Route
                  path="models"
                  element={
                    <Private title={t('models.manage')}>
                      <ModelsAdminPage />
                    </Private>
                  }
                />
                <Route
                  path="rewards"
                  element={
                    <Private title={t('shell.rewardCentre')}>
                      <RewardCentrePage />
                    </Private>
                  }
                />
                <Route
                  path="rewards/grant"
                  element={
                    <Private title={t('rewardCentre.grant')}>
                      <RewardGrantPage />
                    </Private>
                  }
                />
                <Route
                  path="rewards/rule"
                  element={
                    <Private title={t('rewardCentre.auto')}>
                      <RewardRulePage />
                    </Private>
                  }
                />
                <Route
                  path="dans"
                  element={
                    <Private title={t('danAdmin.heading')}>
                      <DanChangesPage />
                    </Private>
                  }
                />
                <Route
                  path="dan-packs"
                  element={
                    <Private title={t('danPackAdmin.heading')}>
                      <DanPacksAdminPage />
                    </Private>
                  }
                />
                {/* `new`, or the pack's ID. */}
                <Route
                  path="dan-packs/:id"
                  element={
                    <Private title={t('danPackAdmin.heading')}>
                      <DanPackEditorPage />
                    </Private>
                  }
                />
                <Route
                  path="events"
                  element={
                    <Private title={t('events.adminHeading')}>
                      <EventsAdminPage />
                    </Private>
                  }
                />
                <Route
                  path="tags"
                  element={
                    <Private title={t('tagAdmin.heading')}>
                      <TagsPage />
                    </Private>
                  }
                />
                <Route
                  path="groups"
                  element={
                    <Private title={t('manage.heading')}>
                      <ManagePage />
                    </Private>
                  }
                />
                <Route
                  path="players"
                  element={
                    <Private title={t('complaints.heading')}>
                      <ComplaintsAdminPage />
                    </Private>
                  }
                />
                <Route
                  path="featured"
                  element={
                    <Private title={t('featured.heading')}>
                      <FeaturedPage />
                    </Private>
                  }
                />
                <Route
                  path="announcements"
                  element={
                    <Private title={t('announcements.adminHeading')}>
                      <AnnouncementsAdminPage />
                    </Private>
                  }
                />
                <Route
                  path="visits"
                  element={
                    <Private title={t('visits.heading')}>
                      <VisitsPage />
                    </Private>
                  }
                />
                <Route path="*" element={<NotFound />} />
              </Route>
              <Route path="*" element={<NotFound />} />
            </Route>
          </Routes>
        </LanguageProvider>
      </NotificationProvider>
    </BrowserRouter>
  )
}

/** These pages, ready to show: their own words, and the pages themselves. */
export const players = { catalogues, App }
