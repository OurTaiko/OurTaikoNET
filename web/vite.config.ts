import { defineConfig, loadEnv, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import tailwindcss from '@tailwindcss/vite'
import { createReadStream, existsSync, readFileSync, statSync } from 'node:fs'
import { cp } from 'node:fs/promises'
import { createRequire } from 'node:module'
import { dirname, join, normalize, resolve, sep } from 'node:path'
import { fileURLToPath, URL } from 'node:url'

const from = (path: string) => fileURLToPath(new URL(path, import.meta.url))
// @sitekit: what both song sources share. @fanmade and @official: each source's own parts.
// @players: the pages about players, whichever source they play.
export const alias = {
  '@sitekit': from('./src/kit'),
  '@fanmade': from('./src/sources/fanmade'),
  '@official': from('./src/sources/official'),
  '@players': from('./src/players'),
}

// The chart player (the `otview` package) brings its skin as files, which a page is to serve:
// here under assets/otview/<version>/skin/, by the dev server and copied into a build. The
// version is in the address because the site serves assets/ as files that never change.
const otviewPackage = createRequire(import.meta.url).resolve('otview/package.json')
const otviewVersion = (JSON.parse(readFileSync(otviewPackage, 'utf8')) as { version: string })
  .version
export const otviewAssetsPath = `assets/otview/${otviewVersion}/`

function otviewSkin(): Plugin {
  const skin = join(dirname(otviewPackage), 'skin')
  let out = ''
  return {
    name: 'ourtaiko-otview-skin',
    configResolved(config) {
      out = resolve(config.root, config.build.outDir)
    },
    configureServer(server) {
      server.middlewares.use(`/${otviewAssetsPath}skin`, (request, response, next) => {
        const file = normalize(join(skin, decodeURIComponent((request.url ?? '').split('?')[0])))
        if (!file.startsWith(skin + sep) || !existsSync(file) || !statSync(file).isFile())
          return next()
        response.setHeader('Cache-Control', 'no-cache')
        createReadStream(file).pipe(response)
      })
    },
    async closeBundle() {
      // Not for a build that writes no files (vitest reads this config for its alias only).
      if (existsSync(out)) await cp(skin, join(out, otviewAssetsPath, 'skin'), { recursive: true })
    },
  }
}

export default defineConfig(({ mode }) => {
  const env = loadEnv(mode, process.cwd(), 'VITE_')

  return {
    plugins: [react(), tailwindcss(), otviewSkin()],
    resolve: { alias },
    // The commit this build is made from, shown under About in the settings (src/kit/revision.ts).
    // GitHub Actions gives it to the deploy workflow's build; other builds have none.
    define: {
      'import.meta.env.VITE_REVISION': JSON.stringify(process.env.GITHUB_SHA ?? ''),
      // Where the chart player's skin is served, under the site's base (kit/chart-player-assets.ts).
      'import.meta.env.VITE_OTVIEW_ASSETS_PATH': JSON.stringify(otviewAssetsPath),
    },
    server: {
      watch: { usePolling: env.VITE_USE_POLLING === 'true' },
      proxy: {
        // OurTaikoNet, the one backend.
        '/api': {
          target: env.VITE_API_TARGET || 'http://127.0.0.1:8090',
          changeOrigin: true,
        },
      },
    },
  }
})
