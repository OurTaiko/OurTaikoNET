# Deploying OurTaikoNet

Status: **in production since the switch on 2026-11-14, 04:06 UTC.** The one container
`ourtaiko-net` (`127.0.0.1:8096`) answers <https://net.ourtaiko.org> and the three old host
names: `fanmade.ourtaiko.org`, `database.ourtaiko.org` and `profile.ourtaiko.org` get their
old APIs from it and have their pages redirected to the new site (`internal/legacy`). Its
database `ourtaiko_net` is the only one written; files are in the bucket the old sites used,
each source signing with its old site's key. The three old containers, their images and
their deploy folders were removed on 2026-11-14, 07:30 UTC: there is no going back to them.
Their databases were dropped on 2026-11-14, 08:57 UTC, after every row of them was found in
`ourtaiko_net`; a last dump of each is kept. A push to
`main` of this repository publishes to production. Nobody is the site's
administrator until the role is given in the account center's admin (Client roles), and
`rollback.yml` has not been run.

One container, `ourtaiko-net`, on the server that runs the three old sites, beside them until
the switch. It answers `net.ourtaiko.org`, and from the switch on the three old host names as
well (`internal/legacy`). The website is `web/` in this repository: its builds are put in a
directory on the server and this container serves the current one. Until 2026-11-14 the
website was a repository of its own, OurTaikoNetWeb (archived on 2026-11-14); its history is kept here,
under `web/`, with the same commit hashes.

```
/opt/ourtaiko-net/
  compose.production.yml     put here by every release of the backend
  incoming/<commit>/         an uploaded image, removed once published
  incoming-web/<commit>/     an uploaded website build, removed once published
  web/releases/<commit>/     website builds, the five newest
  web/current -> releases/<commit>
/etc/ourtaiko-net/docker/
  api.env, storage.env       settings and secrets; see api.env.example
```

## A release

Push to `main`. `.github/workflows/deploy.yml` first looks at which part the push changed:
anything under `web/` (and `deploy/publish-web.sh`) is the website, everything else but
Markdown is the backend, and `contracts/` and the workflow itself are both. A run started by
hand does both. Then, for each part changed:

- **Backend.** Every test in the Dockerfile's `test` stage against a throwaway PostgreSQL 18;
  the image is built, kept in `ourtaiko-private` (`net/images/<commit>.tar.gz`) and uploaded,
  and `deploy/publish.sh` on the server loads it, replaces the container and waits for
  `/readyz`.
- **Website.** Lint, formatting, unit tests and the build in `web/`; the tested build is
  uploaded and `deploy/publish-web.sh` makes it the current one
  (`web/releases/<commit>`). That changes a link on the server and restarts nothing.

Nothing is published unless every test that ran passed. When a push changes both, the backend
is published first and the website only after it succeeded.

`rollback.yml` puts back one part, chosen when it is started. The backend: an archived image
by commit. It does not touch the database. A release that changes the schema applies the
change as it starts (`db/README.md`, "Changing the schema"), and an image from before that
change refuses the newer database: to go back past one, delete its row from
`net.schema_migrations` first (the older program does not mind the columns it does not
know). `0061_unified_dans` is the exception: it drops tables the older program reads, so going
back past it needs the backup from before it. The website: one of the five builds the server
keeps, by commit; builds published before the website moved into this repository are named by
OurTaikoNetWeb's commits.

Publishing happens only while the repository variable `DEPLOY_ENABLED` is `true` (Settings >
Variables); otherwise a push runs the tests and stops. It is `true` since 2026-11-14: **a push
to `main` publishes to the server.**

Secrets: the server's address is the organization's `SERVER_ADDR`. The repository has
`DEPLOY_USER` (`ourtaiko-ci`), `DEPLOY_FINGERPRINT` (the server's SSH host key) and
`DEPLOY_KEY`, a private key whose public half is in that user's `authorized_keys`: signing in is
by key only. Optionally `DEPLOY_PORT` and `DEPLOY_BASE_PATH`. It also needs the organization's
`PRIVATE_AWS_ACCESS_KEY_ID` and `PRIVATE_AWS_SECRET_ACCESS_KEY`, which are given to selected
repositories; this one was added on 2026-11-14.

## The account the workflows sign in as

`ourtaiko-ci` on the server (`deploy/server/create-ci-user.sh`, run on 2026-11-14) is used by
nothing else. It has no password and one key, which forwards nothing; it owns
`/opt/ourtaiko-net`; it cannot read the settings files; and it may run as root only the docker
commands `publish.sh` runs (`deploy/server/update-ci-sudoers.sh` is the list), on images named
`ourtaiko-net`, `ourtaiko-net-rooms`, `ourtaiko-net-duo` and `ourtaiko-net-world` and the one Compose file
(`/etc/sudoers.d/ourtaiko-ci`). The private key exists only as the `DEPLOY_KEY` secret of this
repository (and of OurTaikoNetWeb, archived, where no workflow runs): to replace it, make a new pair, put the new
public half in the account's `authorized_keys` and set the secret again.

This narrows what a leaked key can do, but not to nothing: the Compose file that says what the
container may do comes from this repository with every release, so whoever can push to `main`,
or holds the key, can still start a container of their choosing on the server.

## Trying the image on your own machine

```sh
docker build -t ourtaiko-net:local .
docker run --rm -p 127.0.0.1:8091:8080 \
  --read-only --tmpfs /tmp:rw,noexec,nosuid,size=1g --cap-drop ALL \
  -e DATABASE_URL='postgres://<you>@host.docker.internal:5432/ourtaiko_net_dev?sslmode=disable' \
  -e APP_ORIGIN=http://127.0.0.1:8091 -e STORAGE_DIR=/tmp/staging \
  -e WEB_DIR=/srv/web -v "$PWD/web/dist":/srv/web:ro \
  ourtaiko-net:local
```

Without `SSO_ISSUER` it serves the catalogues and the website; signing in needs the account
center. The whole suite as CI runs it:

```sh
docker build --target test -t ourtaiko-net-test .
docker run --rm -e DATABASE_TEST_URL=postgres://postgres:postgres@<a PostgreSQL 18>/postgres ourtaiko-net-test
```

## The first time (preview at net.ourtaiko.org)

Each step touches production and is done with the owner's go-ahead.

1. **Database.** `deploy/server/create-database.sh` makes the role and the empty database
   `ourtaiko_net` in the shared PostgreSQL and writes the two settings files with a password it
   generates and never prints. `build-schema.sh` builds the schema as that role. `import.sh`
   fills it from the three old databases, which it only reads, and compares every table with
   its origin (see `db/README.md`); it can be repeated, so it can run nightly while the
   preview lasts. Each is copied to the server and run from a file there, beside the SQL
   files it names. **Done on 2026-11-14.**
2. **Settings.** `create-database.sh` wrote `/etc/ourtaiko-net/docker/api.env` (database,
   origin, secure cookies, the proxy's address) and `storage.env` (`STORAGE_BACKEND=local`: the
   preview stays away from the old sites' files, next section). The account center's values
   and the three `LEGACY_*_HOST` are added later; see `api.env.example`. **Done on 2026-11-14.**
3. **Account center.** `deploy/server/register-application.sh` registers the Application
   `OurTaikoNet` (website sign-in, token lookup, profiles, game sessions and account-token
   exchange) and appends its credentials and a session key to `api.env`; then the container is
   recreated. **Done on 2026-11-14**, after step 6.
4. **Directories.** `/opt/ourtaiko-net/{incoming,incoming-web,web/releases}`, owned by
   `ourtaiko-ci`; the container reads `web/` as user 10001. `/etc/ourtaiko-net/docker`, root
   only. **Done on 2026-11-14.**
5. **Proxy.** In 1Panel, a reverse proxy website for `net.ourtaiko.org` to
   `http://127.0.0.1:8096` with a Let's Encrypt certificate; then `net.locations.conf` is
   installed as `/opt/1panel/www/sites/net.ourtaiko.org/proxy/root.conf` in place of the file
   1Panel wrote (kept beside it as `root.conf.before-net-locations`), and nginx reloaded
   (`nginx -t`, `nginx -s reload` in the OpenResty container). **Done on 2026-11-14.**
6. **Release** the backend, then the website (then still OurTaikoNetWeb). **Done on 2026-11-14**,
   before steps 3 and 5.

## The address in mainland China

The site has a second address, **otnet.sakura-bot.cn** (ICP-registered), for visitors in
mainland China whose connection to Los Angeles is unreliable. A server in mainland China runs
nginx with [mainland-proxy.conf](mainland-proxy.conf): it ends the visitor's TLS there and
passes every request, the gRPC of Multi-Enso and of remote two-player play included, to `net.ourtaiko.org` over connections it
keeps open, with the visitor's address in `X-Real-IP` and the host name unchanged. Files do not
come this way: mainland visitors already get them from the mirror (next section).

It is the same site, database and account: the backend lists the address in
`APP_OTHER_ORIGINS` and answers each request in the address it came to (`internal/web`,
`Origins`). A write is accepted only from the pages of its own address, sign-in begins and ends
there (the account center's callback is `SSO_REDIRECT_URL`'s path at that address), and the
full addresses an answer gives (players' score links, the address the game is told to dial for
Multi-Enso when `MULTIPLAY_PUBLIC_URL` is empty) are on it. A browser keeps the sessions of the
two addresses apart, as it keeps their local storage: a visitor signs in at each, and the
chart editor's local projects at one are not seen at the other. Requests to any other host name
(the old sites' included) are answered in `APP_ORIGIN`.

**Live since 2026-11-22.** The mainland server is `sakura` (an SSH alias; Tencent Cloud, BT
Panel's nginx 1.22). Each step was done with the owner's go-ahead, in this order, and is kept
for a server set up anew:

1. **Backend.** Release the version that reads `APP_OTHER_ORIGINS`. Add
   `APP_OTHER_ORIGINS=https://otnet.sakura-bot.cn` to `api.env` and recreate the container; it
   logs `also served at [...]` at start. Leave `MULTIPLAY_PUBLIC_URL` unset so that the game
   that asked at the mainland address dials it.
2. **Los Angeles proxy.** The site's server block
   (`/opt/1panel/www/conf.d/net.ourtaiko.org.conf`) lists `otnet.sakura-bot.cn` in
   `server_name` beside `net.ourtaiko.org` (no certificate is needed for it: the mainland server
   connects under the name `net.ourtaiko.org`), and believes `X-Real-IP` from the mainland
   server's address alone, so that rate limits and region go by the visitor:

   ```
   set_real_ip_from <the mainland server's public address>;
   real_ip_header X-Real-IP;
   ```

   The site's own `proxy_set_header X-Real-IP $remote_addr` then passes the visitor's address
   on. Without these lines every mainland visitor is the mainland server: one rate limit for
   all of them. These were written into the file by hand (the version before is kept beside it
   as `.net.ourtaiko.org.conf.before-otnet-20261122`); check they survive when the site is
   changed in 1Panel. `nginx -t`, then reload, in the OpenResty container.
3. **Account center.** Add `https://otnet.sakura-bot.cn/api/v2/auth/sso/callback` to the
   redirect URIs of the Application `OurTaikoNet`, beside the one there (in the `ourtaiko-sso`
   container's `manage.py shell`, `Application.redirect_uris` is space-separated).
4. **Certificate.** On the mainland server, acme.sh (`/root/.acme.sh`, from its official
   repository; Let's Encrypt, no account email) issued `otnet.sakura-bot.cn` by webroot
   (`/www/wwwroot/otnet.sakura-bot.cn-acme`, which the port-80 server block answers from) and
   installs it as `/www/server/panel/vhost/cert/otnet.sakura-bot.cn/{fullchain,privkey}.pem`,
   reloading nginx; its cron job renews it.
5. **Mainland proxy.** `mainland-proxy.conf` is
   `/www/server/panel/vhost/nginx/otnet.sakura-bot.cn.conf` there, with those paths, without
   the IPv6 `listen` lines (the server has no IPv6 address) and with an `error_log` of its own
   (`/www/wwwlogs/otnet.sakura-bot.cn.error.log`; the server's own is at `crit`). Set the CA
   bundle path to the system's (`/etc/pki/tls/certs/ca-bundle.crt` on CentOS-like systems).
   nginx resolves `net.ourtaiko.org` when it starts: reload it if that address ever changes.
6. **DNS.** `otnet.sakura-bot.cn` points at the mainland server.
7. **Check**: the site loads at `https://otnet.sakura-bot.cn`; sign-in goes to the account
   center with that address's callback; a write from that address's pages is taken and one
   from the other address refused; `GET /api/v1/game/multiplay` there answers that address; a
   gRPC call there reaches the rooms (an unknown method answers `grpc-status: 12`, as at
   `net.ourtaiko.org`); the Los Angeles access log shows the visitor's address, not the
   mainland server's.

To take it away, point DNS elsewhere or stop the mainland server, then remove the value from
`APP_OTHER_ORIGINS`, the redirect URI and the domain.

## Regional resource mirror rollout

The 3D Don's parts are rows of the database (`net.don_items`); the server no longer reads a
catalog from the bucket, and `DON_CATALOG_URL` is not read (a value left in `api.env` does
nothing). Their files are in the bucket under `3dchara/items/<SHA-256>.<extension>`.
**Releasing migration `0034_don_items` needs those files there first**: it makes every look
name its files by hash, and until they are up no Don loads. With a local copy of the bucket's
`3dchara/` folder: `python3 -I tools/3dchara/items.py folder <folder> <out>`, then
`sh tools/3dchara/publish.sh <out>` (`aws login`; about 1100 files, 210 MB, nothing existing is
touched), check one (`curl -I https://distrib.ourtaiko.org/3dchara/items/<hash>.glb`), and only
then release the backend. `0035_maogu_background` adds one more part, whose model and icon
(`3f283a9a….glb`, `8fea3bb3….png`) must be there the same way. The mirror needs nothing done: it fetches what it does not have from
the canonical root. Prepare and verify the mirror
using [aliyun-mirror.md](aliyun-mirror.md), which documents the staging tool, permanent
OSS/ESA paths, cache rules and publication order. Publish the mirror catalog only after its
objects are verified. The canonical catalog remains authoritative for every region.

Put a GeoLite2 Country or compatible MMDB file in `/opt/ourtaiko-net/geoip`, readable by the
container. Set these in the server's `api.env` and recreate the container:

```dotenv
DON_GEOIP_DB=/srv/geoip/GeoLite2-Country.mmdb
DON_MIRROR_CATALOG_URL=https://static.sakura-bot.cn/ourtaiko/3dchara/catalog.json
```

With `DON_MIRROR_CATALOG_URL` set, the server refuses to start if it is not a plain HTTPS URL
or the country database cannot be opened; check `docker logs` after recreating.

The reverse proxy must keep overwriting `X-Real-IP` with the actual client IP and
`TRUSTED_PROXY_CIDRS` must identify the proxy. The proxy reaches the published port from the
gateway of the container's gateway network, which the Compose file pins to `ourtaiko-shared`
(`gw_priority`, Docker Engine 28+), so `TRUSTED_PROXY_CIDRS=172.20.0.1/32`; the site logs
`trusted proxies: …` at start. Mainland China (`CN`) requests get mirror URLs
for exact Don/nameplate catalog matches, and for public content-addressed chart media
after a bounded mirror HEAD check. Overseas, Hong Kong, Macao, Taiwan and unknown locations get
canonical URLs. Unlisted or changed art stays canonical; failed refreshes retain the last
good mirror catalog. New public song files can use OSS missing-object back-to-origin.
While both settings are in effect, the per-user Don answer is `private, no-store` and the
website catalog `private, max-age=60`, so shared caches never hand one region's addresses to
another; otherwise the catalog stays `public, max-age=60`.

Check the same outfit from one mainland and one overseas connection. Inspect both
`/api/v1/users/{id}/don` and `/api/v1/don/catalog`, then load the outfit with a fresh game cache
and in the browser. Check `/api/v1/nameplate-art/catalog`, source chart `resources`
responses and GET/HEAD media redirects too. Download from a cold mirror and exercise a failed
mirror (including wrong size/hash): updated web/Play clients retry canonical resource URLs.
File routes accept `?origin=1` for an explicit canonical retry. Include an outfit whose mirror
file is missing or outdated. To disable the
rollout, clear `DON_MIRROR_CATALOG_URL` and recreate the container. Restart after replacing the
country database. Keep Fanmade and official S3 public bases canonical: only mainland requests
are selected for ESA. Signed/private URLs and other CDN origins keep their existing route.

The existing Don mirror/GeoIP/trusted-proxy settings are shared by all collections; no second
IP database or new environment variable is required. The mirror URL must end in
`/3dchara/catalog.json` to infer sibling collections. A nonstandard custom Don catalog remains
Don-only. Release the NET backend and website together, then a Play update: older Play builds
can use routed song URLs, but retain their canonical nameplate source and lack per-file
canonical retry. HTTPS distribution is still served by the upstream CDN outside mainland China.

## Multi-Enso (gRPC)

**On since 2026-11-14.** The steps below were done that day, in the order 2, 3, 1, 4, and
are kept for a server set up anew. Where the service is off the site answers
`404 MULTIPLAY_UNAVAILABLE` at `/api/v1/game/multiplay` and the game says online rooms are
not available.

Multi-Enso (the game's online rooms, `internal/multiplay`; root `README.md`, "Multi-Enso") is
the container `ourtaiko-net-rooms`, the program `ourtaiko-rooms` of the site's image. It
listens on 8081 in clear text (h2c), mapped to `127.0.0.1:8097` on the server, and asks the
site at `http://net:8082` on the private network `rooms`. The game is told to dial `MULTIPLAY_PUBLIC_URL`,
by default the site's address the game asked at (`APP_ORIGIN`, `https://net.ourtaiko.org`, or the
address in mainland China, whose proxy passes the service on in turn): port 443, where the proxy ends TLS and
passes the one path of the service on:

```
location ^~ /ourtaiko.multiplay.v1.MultiEnso/ { grpc_pass grpc://127.0.0.1:8097; … }
```

That location is `deploy/net.multiplay.conf`, a file of its own: `net.locations.conf` has to
stay one location for the panel to read it.

1. **Switch it on and release the backend.** Check first that nothing on the server listens
   on 8097 (`ss -ltn 'sport = :8097'`): a port that is taken stops the container from
   starting. Then, in `compose.production.yml`, set `MULTIPLAY_INTERNAL_ADDR` on `net` and
   keep the service `rooms`, and push to `main`.
   Afterwards `docker port ourtaiko-net-rooms` shows `8081/tcp -> 127.0.0.1:8097`, its log says
   `Multi-Enso (gRPC, h2c) listening on …`, and
   `curl https://net.ourtaiko.org/api/v1/game/multiplay` answers
   `{"url":"https://net.ourtaiko.org","protocol":1,"maxProtocol":2,"maxMembers":5}`. From here on the game
   tries to connect, so do steps 2 and 3 right after (or before: they do no harm while the
   port is closed).
2. **HTTP/2.** gRPC is HTTP/2: the 443 listener of the site `net.ourtaiko.org` must have it
   on (`http2 on;`, or `listen 443 ssl http2;`, in the site's server block).
   `curl -sI --http2 https://net.ourtaiko.org/healthz` must begin with `HTTP/2 200`. Without
   it the website works and the game cannot connect. (On 2026-11-14 the site's
   `/opt/1panel/www/conf.d/net.ourtaiko.org.conf` already had `http2 on;`.)
3. **The location.** Look at the site's server block first
   (`/opt/1panel/www/sites/net.ourtaiko.org/…`, in the panel "configuration file"): it
   should include every file of the site's `proxy/` folder (`include …/proxy/*.conf;`).
   Copy `deploy/net.multiplay.conf` there as `proxy/multiplay.conf`, beside `root.conf`;
   if the block includes `root.conf` by name only, add a line that includes the new file.
   Then `nginx -t` and `nginx -s reload` in the OpenResty container, as for
   `net.locations.conf`. The three old host names do not need the location. (On 2026-11-14
   the block included `proxy/*.conf`, and the file is there as `proxy/multiplay.conf`. It is
   a copy: a change to `deploy/net.multiplay.conf` has to be copied again by hand.)
4. **Check from outside**, with [grpcurl](https://github.com/fullstorydev/grpcurl) from a
   checkout of this repository (the service has no reflection, so it is given the protocol):

   ```sh
   grpcurl -import-path proto -proto ourtaiko/multiplay/v1/multiplay.proto \
     -d '{"join":{"quick_match":{}}}' net.ourtaiko.org:443 ourtaiko.multiplay.v1.MultiEnso/Connect
   ```

   Without a session it must answer `Code: Unauthenticated`, `Message: AUTH_REQUIRED`. With
   a made-up one (`-H 'authorization: Bearer <64 hex digits>'`) it must answer the same after
   a moment: the container asked the account center. `Unavailable` `AUTH_UNAVAILABLE` there
   means it could not. Any other answer (an unexpected HTTP status or content type, say)
   means the request went to the website's location: step 3 is not in effect. The same
   check without grpcurl: `go run ./tools/multiplay-smoke -do probe -site https://net.ourtaiko.org`.

### Releasing

Rooms are in memory, so their container is replaced only when a push changes `cmd/rooms`,
`internal/multiplay` (tests, `testdata` and Markdown aside) or, in `deploy/compose.production.yml`, the
service `rooms` itself or what stands outside `services` (`deploy/changed-parts.sh`; a change
to another service leaves it alone); a run of the deploy workflow by hand does so only with its
`rooms` input. Every other release of the
backend leaves rooms playing. When the rooms are replaced, `publish.sh` first runs
`ourtaiko-rooms drain` in the container: rounds under way go on, nothing new begins, and it
goes ahead when none is left or after 20 minutes. Then the rooms still waiting in their lobby
are told `ROOM_CLOSED`. A publish that dies meanwhile does not leave the rooms refusing players:
they take rounds again by themselves 5 minutes after the wait.

`rollback.yml` puts the site back and leaves the rooms as they are. An image from before the
rooms had a container of their own has no `MULTIPLAY_INTERNAL_ADDR`: with it the game can enter
no room.

`MULTIPLAY_PUBLIC_URL` may be set in `api.env`. `MULTIPLAY_MIN_PLAYERS` is set on the service
`rooms` in the Compose file. To switch the service off, comment `MULTIPLAY_INTERNAL_ADDR` out
in the Compose file: the site then answers `404 MULTIPLAY_UNAVAILABLE` and the game does not
try.

### Moving to the container of its own (once)

1. **Before merging,** on the server, as an administrator: copy
   `deploy/server/update-ci-sudoers.sh` there and run it. Without it the publish stops before
   changing anything and says so.
2. If `api.env` sets `MULTIPLAY_MIN_PLAYERS`, move the value to the service `rooms`.
3. Push to `main`. That one release closes the rooms open at the time: the site gives up port
   8097 and then the rooms' container takes it, a few seconds without rooms.
4. Check as in steps 1 and 4 above, then release something of the site alone and see that a
   room stays open through it.

## Remote two-player play (gRPC)

The container `ourtaiko-net-duo` (the program `ourtaiko-duo` of the site's image; root
`README.md`, "Remote two-player play") listens on 8081 in clear text, mapped to
`127.0.0.1:8100`, and asks the site at `http://net:8084` on the private network `rooms`.
`DUO_INTERNAL_ADDR` on the service `net` is the entrance: without it the site answers
`404 DUO_UNAVAILABLE` at `/api/v2/game/duo` and the game does not try. The game itself does not
show the mode yet: players turn it on with a code in its settings.

### The first time

Nothing here replaces Multi-Enso's container. Every step on a server is done with the owner's
go-ahead.

1. **Before merging,** on the server: `ss -ltn 'sport = :8100'` shows nothing listening (a
   port that is taken stops the container from starting). As an administrator, copy
   `deploy/server/update-ci-sudoers.sh` there and run it: without it the publish stops before
   changing anything and says so.
2. **The memory limit** is `mem_limit: 512m` in the Compose file, chosen from what the server had
   left on 2026-12-23 (1.3 GB). `GOMEMLIMIT` is about 90 % of it, and `MaxRooms`
   (`internal/duo/duo.go`, 150) goes with it: 300 rooms took 550 MB at their fullest in a trial
   of ordinary play. Change the three together. Over the limit the container is killed, and
   every room with it. Changing any of them replaces the container.
3. **The location,** also before merging (it answers 502 until the container is there). Copy
   `deploy/net.duo.conf` to the site's `proxy/` folder as `duo.conf`, beside `multiplay.conf`,
   then `nginx -t` and `nginx -s reload` in the OpenResty container. On the mainland server add
   the location of `/ourtaiko.duo.v1.Duo/` from `mainland-proxy.conf` to its file and reload
   nginx there.
4. **Push to `main`.** The release puts the site up with what the scores of remote plays need,
   then starts `ourtaiko-net-duo`. `docker port ourtaiko-net-duo` shows
   `8081/tcp -> 127.0.0.1:8100`; `docker inspect -f '{{.State.StartedAt}}' ourtaiko-net-rooms`
   is as it was. When that release failed after step 1 was forgotten, run the deploy workflow by
   hand with its `duo` input: a later push does not start the container by itself.
5. **Check from outside**, at both addresses:
   `go run ./tools/duo-smoke -do probe -addr https://net.ourtaiko.org` (and
   `https://otnet.sakura-bot.cn`) must end with `the service is there`: without a session it is
   answered `UNAUTHENTICATED` `AUTH_REQUIRED`. Another answer came from the website's location.
   `curl https://net.ourtaiko.org/api/v2/game/duo` answers
   `{"url":"https://net.ourtaiko.org","protocol":1,"maxProtocol":1}` (at the mainland address
   that one), and two accounts can play.

### Closing it

In this order; closing the entrance alone does not keep players out:

1. `docker exec ourtaiko-net-duo ourtaiko-duo drain` on the server: new players are refused
   (`DRAINING`), no song begins, and it returns when no song is under way, after 20 minutes at
   most. It holds for 25 minutes from when it was run (the wait and 5 more); then the service
   takes players again by itself.
2. Comment `DUO_INTERNAL_ADDR` out and push: the game no longer finds the service. A game that
   asked before still knows the address, and the container remembers whose session is whose for 12
   hours, so that it would go on letting in those it has seen, without asking the site.
3. `docker stop ourtaiko-net-duo`. It stays stopped (`restart: unless-stopped`) until a release
   replaces it or somebody starts it.

If step 2 took longer than that, run the drain again before step 3, so that no song is
cut off. The score API keeps taking the scores of remote plays throughout: games send theirs
late.

### Releasing

As Multi-Enso's, by itself: the container is replaced only when a push changes `cmd/duo`,
`internal/duo`, `internal/multiplay` (which it takes players and songs from; tests,
`testdata` and Markdown aside), its own service in the Compose file or what stands outside `services`, or when the
workflow is run by hand with `duo`. `publish.sh` first runs `ourtaiko-duo drain`: no new song
begins, and it goes ahead when none is under way or after 20 minutes; whoever is still there is
told `DRAINING`. When both programs are replaced they are drained at the same time. `rollback.yml`
leaves the container as it is.

World mode is built from `internal/duo` too: a change there replaces both containers.

## World mode (gRPC)

The container `ourtaiko-net-world` (the program `ourtaiko-world` of the site's image; root
`README.md`, "World mode") listens on 8081 in clear text, mapped to `127.0.0.1:8101`. It and the
site ask one another on the private network `rooms`, over two ports nothing maps: the site answers
at `http://net:8086` (`WORLD_INTERNAL_ADDR`), the container at `http://world:8087`
(`WORLD_ADMIN_URL`), which has who is in the halls, taking a player out, and draining.

`WORLD_INTERNAL_ADDR` on the service `net` is the entrance. With it commented out the site answers
`404 WORLD_UNAVAILABLE` at `/api/v2/game/world`, the game does not try, and the container, which
then cannot ask whose a session is, lets nobody in. It is set: the mode is open ("Closing it"
below). The game itself keeps the mode's entrance behind a secret code.

### The first time

Nothing here is done on a server without the owner's go-ahead.

1. **Which containers the merge replaces.** Before merging, `deploy/changed-parts.sh <main>
   <branch>` says it. When `rooms` or `duo` is `true`, merge at an hour when few play: the publish
   waits for the songs under way, 20 minutes at most.
2. **Also before merging,** on the server: `ss -ltn 'sport = :8101'` shows nothing listening, and
   `free -m` shows more than the container's 256 MB to spare. As an administrator, copy
   `deploy/server/update-ci-sudoers.sh` there and run it: without it the publish stops before
   changing anything and says so.
3. **The location,** also before merging (it answers 502 until the container is there). Copy
   `deploy/net.world.conf` to the site's `proxy/` folder as `world.conf`, beside `multiplay.conf`
   and `duo.conf`, then `nginx -t` and `nginx -s reload` in the OpenResty container. On the
   mainland server add the location of `/ourtaiko.world.v1.World/` from `mainland-proxy.conf` to
   its file and reload nginx there.
4. **Merge.** The release puts the site up, then starts `ourtaiko-net-world`: its service is new
   in the Compose file. `docker port ourtaiko-net-world` shows `8081/tcp -> 127.0.0.1:8101`.
   When that release failed after step 2 was forgotten, run the deploy workflow by hand with its
   `world` input: a later push does not start the container by itself.
5. **Check from outside**, at both addresses, that a stream without a session is answered
   `Unauthenticated` `AUTH_REQUIRED`; another answer came from the website's location:

   ```sh
   grpcurl -import-path proto -proto ourtaiko/world/v1/world.proto -d '{}' \
     net.ourtaiko.org:443 ourtaiko.world.v1.World/Connect
   ```

6. **Open it:** set `WORLD_INTERNAL_ADDR` in `deploy/compose.production.yml` (it was commented
   out until the owner opened the mode) and release that. Only the site's container is replaced.
   `curl https://net.ourtaiko.org/api/v2/game/world` answers
   `{"url":"https://net.ourtaiko.org","protocol":1,"maxProtocol":1,"lobbies":[…]}` with a hall in
   it: an empty list means the site cannot reach `http://world:8087`. Two accounts can then enter
   and see one another.

### Closing it

In this order; closing the entrance alone does not keep players out:

1. `docker exec ourtaiko-net-world ourtaiko-world drain` on the server: everyone in a hall is told,
   nobody sits down at a cabinet or queues any more, and it returns when no song is under way,
   after 20 minutes at most. It holds for 25 minutes from when it was run; then the service takes
   players again by itself.
2. Comment `WORLD_INTERNAL_ADDR` out and release that: the game no longer finds the service. The
   container remembers whose session is whose for 12 hours and would go on letting in those it has
   seen.
3. `docker stop ourtaiko-net-world`. It stays stopped (`restart: unless-stopped`) until a release
   replaces it or somebody starts it.

If step 2 took longer than that, run the drain again before step 3. Scores are the site's: games
go on sending theirs. To open it again, `docker start ourtaiko-net-world` and step 6 above.

### Settings

- **Memory.** `mem_limit: 256m` with `GOMEMLIMIT` at about 90 % of it, on the service `world` of
  the Compose file; change the two together. Over the limit the container is killed, and the hall
  with it.
- **Everything else the program can be set to** is an environment variable of the same service,
  listed at the top of `cmd/world/main.go`. The game is told the values as a player enters
  (`Welcome`), so none needs a release of the game.
- **The address** the game dials: `WORLD_PUBLIC_URL` in `api.env`, by default the site's own.

A change to the service `world` replaces its container, as a release of it does; one to
`WORLD_…` on the service `net` replaces only the site's.

### Releasing

By itself, as the other two: the container is replaced only when a push changes `cmd/world`,
`internal/world`, `internal/duo` (the plays at its cabinets), `internal/multiplay` (tests and
Markdown aside), its own service in the Compose file or what stands outside `services`, or when
the workflow is run by hand with `world`. `publish.sh` first runs `ourtaiko-world drain`, as in
"Closing it"; then the streams end with `DRAINING` and the games come back by themselves. Who was
in the hall comes back to it anew: places in queues are gone, and so are removals by the
administrator that had not run out. `rollback.yml` leaves the container as it is.

## 段位 courses of both sources

`DAN_MIXED_SOURCES=true` in `api.env` lets a 段位 course take songs of both sources (`README.md`,
"段位 courses and packs"). It is off: a game from before the 段位 packs asks one source at a time
and would never see such a course. Turn it on, and make the container again, once the game that
knows the packs is what players have. Turned off later, the courses that mix already stay as they
are and no new one can be made.

## Players' models

Players upload models (`.glb`, at most 8 MB) of who strikes the drum in their recorded plays
(`net.player_models`). Each file is stored once, as `<SHA-256>.glb` under
`PLAYER_MODELS_S3_PREFIX`, and never changes; its picture is beside it, as
`<SHA-256>-<16 digits>.webp`. A model that is updated keeps the files it had, as
older versions, so do not clear them away; only a model that is deleted takes its files with it. Before uploads can be turned
on, in this order:

1. a key that may read, write and delete under that prefix. On the production server that is
   the shared `AWS_*` pair, which may write the whole bucket (since 2026-12-23); a key for this
   prefix alone goes in `PLAYER_MODELS_AWS_ACCESS_KEY_ID` and
   `PLAYER_MODELS_AWS_SECRET_ACCESS_KEY`;
2. the prefix readable by anyone at `PLAYER_MODELS_S3_PUBLIC_BASE_URL`, with a CORS answer that
   lets the website read it: the browser fetches the file, for whoever watches the play, so a
   private model can be read by whoever has its address;
3. the settings in `storage.env`, and the container started again.

Until then the server runs as before, and an upload answers 503 `FILES_READ_ONLY`.

## Files before the switch

Until the switch the database here is a copy of the old ones, refreshed by the import, while
the old sites go on changing theirs. The server does not only read files: in the background it
deletes the files its database says nothing refers to any more, moves files to new names, and
writes previews. Run on a copy that is hours old, with the right to write where the old sites
keep their files, it would delete or move files the old sites still use.

So before the switch the container gets no credentials for the files at all. `storage.env`
says `STORAGE_BACKEND=public`, with each source's prefix and the public address of that prefix
(`FANMADE_S3_PREFIX`, `FANMADE_S3_PUBLIC_BASE_URL`, and the same two for `OFFICIAL`): the old
sites' files are read over the address everyone reads them at, and cannot be written, moved or
deleted, because nothing here could sign such a request. In that mode the server starts none
of the background work above and answers the routes that store a file with 503
`FILES_READ_ONLY`.

What the preview then shows is the old sites' files as its copy of the database names them: a
chart uploaded or replaced there since the last import is missing or shows its old files, and
a file the old site has since deleted answers 403 from the public address.

`STORAGE_BACKEND=local` (the first days of the preview) serves no files at all.

## The switch (done on 2026-11-14)

What was done, in order; the scripts ran on the server from `/tmp` and are described here
because they are not needed again.

Before the window, with the old sites still serving:
1. The three `LEGACY_*_HOST` were set in `api.env` (they matter only to a request that reaches
   the container under one of those names) and the import was repeated.
2. `tools/compare-answers.py` asked the old sites and this server the same questions on the
   server itself (old `127.0.0.1:8080`, `8081`, `8093`; new `127.0.0.1:8096` by old host name
   and by new address). Fanmade: 347 charts, 1644 questions, the differences were `coverHash`
   added to the game's lists (on purpose) and one avatar missed once. Official: 150 charts one
   by one and every list, 1285 questions, `sso.service` (on purpose: the game asks the account
   center for a session of the service the catalogue names) and one nickname missed once.
   Players: 564 questions; links now lead to the new site, and the official source is called
   `official` where the old players' site said `database`.

The window, 04:05:34 to 04:06:05 UTC:
3. `docker stop` of `ourtaiko-fanmade`, `ourtaiko-database`, `ourtaiko-profile`.
4. `deploy/server/import.sh` a last time: 55 tables, check passed, 47,034 rows.
5. `storage.env` set to `s3`: the bucket and region of the old sites, each source's prefix and
   public address, and for each source the access key its old site used
   (`FANMADE_AWS_*`, `OFFICIAL_AWS_*`); the container recreated.
6. `net.locations.conf` installed as the proxy file of the three old sites
   (`fanmade…/proxy/root.conf`, `database…/database.conf`, `profile…/proxy/root.conf`), each
   old file kept beside it as `<name>.before-net`; `nginx -t`, reload.

Afterwards: a last backup of each old database by its own timer's service, and the daily
backup of `ourtaiko_net` (`deploy/server/install-backup.sh`, `cmd/backup`; 04:30 Asia/Tokyo,
30 days kept, uploaded under `net/backups/postgresql/` of the private bucket).

Not done by anyone yet: a released game from sign-in to a score; an upload on the website; a
restore drill of an `ourtaiko_net` backup.

## The database console

CloudBeaver (<https://postgre.ourtaiko.org>, `/opt/ourtaiko-cloudbeaver`) has two connections
to `ourtaiko_net`, with the two accounts it already used for the old databases
(`deploy/server/grant-console-access.sql`, run once on 2026-11-14):

- **OurTaikoNET (read only)**, as `ourtaiko_viewer`: reads all three schemas. Its queries name
  the schema (`fanmade.charts`, `official.charts`, `net.users`).
- **OurTaikoNET official songs (read-write)**, as `ourtaiko_database_editor`: reads all three,
  writes the schema `official` only, and cannot change the schema. A name without a schema is
  the official source's.

Both give up a transaction left open for five minutes, so a forgotten one cannot hold a lock
against a migration. An edit made there goes around the server: the database's own triggers
still apply (replacing a chart's file queues the old one for deletion), the server's checks do
not. The two connections to the old databases were removed with those databases.

## What is left of the old sites

Removed on 2026-11-14: the containers `ourtaiko-fanmade`, `ourtaiko-database` and
`ourtaiko-profile`, their images, `/opt/ourtaiko-{fanmade,database,profile}` and the daily
backup timers of their databases. The switch cannot be undone any more.

Dropped on 2026-11-14, 08:57 UTC: the databases `ourtaiko_fanmade`, `ourtaiko_database` and
`ourtaiko_profile`. Before that each of their tables was compared with its table here by
primary key (54 tables, 46,978 rows; the 56 players by id): nothing was missing but what this
server had removed since the switch — two chart files their authors replaced, and twelve
difficulty constants no chart used even in the old databases. The last dump of each, taken
minutes before, is `/var/backups/ourtaiko-{fanmade,database,profile}/daily/20261114T0856…/`
on the server and under `{fanmade,database,profile}/backups/postgresql/` in the private
bucket; nothing deletes them. `deploy/server/import.sh` has nothing left to read and must not
be pointed at a restored copy: it replaces what players have done since.

Removed after them, the same day: the old databases' roles (`ourtaiko`, `ourtaiko_database`,
`ourtaiko_profile`, `ourtaiko_database_viewer`), which owned nothing any more, and the units
`ourtaiko-{fanmade,database,profile}-backup.{service,timer}`. To read one of the last dumps,
restore it into a scratch database with `--no-owner`.

Still there, on purpose:

- The three old host names, their 1Panel sites and certificates, and `LEGACY_*_HOST` here:
  every released game before 2026-11-14 asks the old addresses.
- The roles `ourtaiko_viewer` and `ourtaiko_database_editor`: the console's accounts, in use.
- `/usr/local/libexec/ourtaiko-fanmade-backup`: the account center's daily backup runs it.
- The IAM user `ourtaiko-public` (the old Fanmade site's, renamed): this server signs everything with
  its key (`AWS_*` in `storage.env`, the only copy on the server), which may write the whole
  bucket since 2026-12-23. The old Database site's user is not used any more.
- The old sites' backups under `/var/backups/ourtaiko-*`, the last dumps among them.

Also removed on 2026-11-14: the old settings `/etc/ourtaiko-{fanmade,database,profile}`
(after the storage keys in them were found equal to this server's own), and the unit
`ourtaiko-fanmade.service` from before the sites ran in containers.

The repositories Fanmade, Database, OurTaikoProfile and OurTaikoSiteKit are archived on GitHub
(2026-11-14), so their workflows cannot run and nothing can publish them again.
