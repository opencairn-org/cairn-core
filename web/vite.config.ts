import adapterNode from '@sveltejs/adapter-node';
import adapterStatic from '@sveltejs/adapter-static';
import { vitePreprocess } from '@sveltejs/vite-plugin-svelte';
import { sveltekit } from '@sveltejs/kit/vite';
import tailwindcss from '@tailwindcss/vite';
import { paraglideVitePlugin } from '@inlang/paraglide-js';
import { defineConfig } from 'vitest/config';
import { svelteTesting } from '@testing-library/svelte/vite';

// Where the Go server listens during dev. Override with CAIRN_API_ORIGIN when
// :8080 is taken (e.g. `export CAIRN_API_ORIGIN=http://localhost:8090` to match
// CAIRN_HTTP_ADDR=0.0.0.0:8090). `make dev-web` sources dev.env, which sets it.
const apiOrigin = process.env.CAIRN_API_ORIGIN || 'http://localhost:8080';

// Dev (default): adapter-node — the SvelteKit Node server, SSR on, run in
// the cairn-web container behind Caddy.
//
// Prod: CAIRN_WEB_TARGET=static → adapter-static, a self-contained SPA
// (fallback index.html) that the Go binary embeds and serves. Pages opt
// out of SSR for this target via src/routes/+layout.ts so there's nothing
// to prerender against a live backend at build time.
const target = process.env.CAIRN_WEB_TARGET ?? 'node';

const adapter =
	target === 'static'
		? adapterStatic({
				pages: 'build',
				assets: 'build',
				fallback: 'index.html',
				precompress: false,
				strict: false
			})
		: adapterNode({ out: 'build' });

export default defineConfig({
	plugins: [
		tailwindcss(),
		paraglideVitePlugin({
			project: './project.inlang',
			outdir: './src/lib/paraglide',
			// cookie + Accept-Language header + baseLocale fallback.
			// No URL strategy: the operator UI lives on a single path tree
			// and the cookie + header are enough.
			strategy: ['cookie', 'preferredLanguage', 'baseLocale']
		}),
		sveltekit({
			preprocess: vitePreprocess(),
			adapter,
			// CSP shipped by the app itself (v0.8.2). Moved into core from the proxy:
			// defence in depth that does not depend on every operator configuring
			// Caddy, and the strongest mitigation for an injected-script / malicious
			// OAuth redirect on our own origin. Hash mode hashes SvelteKit's inline
			// bootstrap, so script-src stays 'self' (no 'unsafe-inline').
			csp: {
				mode: 'hash',
				directives: {
					'default-src': ['self'],
					'script-src': ['self'],
					// MapLibre/uPlot inject inline styles at runtime; Tailwind is a stylesheet.
					'style-src': ['self', 'unsafe-inline'],
					'img-src': ['self', 'data:', 'blob:'],
					'font-src': ['self', 'data:'],
					// Map tiles/style/glyphs/sprite (OpenFreeMap by default). An operator who
					// points VITE_MAP_STYLE_URL at another host must add it here.
					'connect-src': ['self', 'https://tiles.openfreemap.org'],
					'worker-src': ['self', 'blob:'],
					'manifest-src': ['self'],
					'object-src': ['none'],
					'base-uri': ['self'],
					'form-action': ['self'],
					'frame-ancestors': ['none']
				}
			}
		})
	],
	server: {
		// CAIRN_WEB_PORT lets this dev server avoid colliding with another
		// project's vite on the same origin (a shared :5173 mixes module graphs
		// in the browser). `make dev-web` sources dev.env, which sets it.
		port: Number(process.env.CAIRN_WEB_PORT) || 5173,
		strictPort: true,
		proxy: {
			// Proxy backend-owned URL prefixes to the Go server during dev.
			// In production a reverse proxy (Caddy / nginx) does the same
			// split. NB: `/admin` is intentionally NOT proxied — the
			// SvelteKit /admin route lives at that path and is reached
			// via the Connect-RPC cairn.v1.AdminService instead of the
			// legacy /admin/* HTTP endpoints. Operators who want the
			// legacy endpoints (smoketest, manual curl) hit the Go server
			// directly on :8080.
			'/auth': apiOrigin,
			'/api': apiOrigin,
			'/webhooks': apiOrigin,
			'/cairn.v1.': apiOrigin,
			'/cairn.worker.v1.': apiOrigin,
			// OAuth 2.1 authorization server (backend). NB: /oauth/consent is a
			// SvelteKit route (the consent UI), so it is intentionally NOT
			// proxied — only the backend endpoints below are.
			'/oauth/authorize': apiOrigin,
			'/oauth/token': apiOrigin,
			'/oauth/register': apiOrigin,
			'/oauth/revoke': apiOrigin,
			'/.well-known': apiOrigin,
			// MCP server (OAuth-protected, read-only).
			'/mcp': apiOrigin
		}
	},
	test: {
		// Pure modules and route loads run in node; components (*.svelte.test.ts)
		// mount in jsdom against Svelte's browser build.
		projects: [
			{
				extends: true,
				test: {
					name: 'node',
					include: ['src/**/*.test.ts'],
					exclude: ['src/**/*.svelte.test.ts'],
					environment: 'node'
				}
			},
			{
				extends: true,
				plugins: [svelteTesting()],
				test: {
					name: 'dom',
					include: ['src/**/*.svelte.test.ts'],
					environment: 'jsdom',
					setupFiles: ['./src/vitest-setup-dom.ts']
				}
			}
		],
		coverage: {
			provider: 'v8',
			// Thresholds hold the pure TS modules; components are tested (dom project) but not gated.
			include: ['src/lib/*.ts', 'src/routes/**/streamSeries.ts'],
			thresholds: { lines: 95, functions: 95, branches: 95, statements: 95 }
		}
	}
});
