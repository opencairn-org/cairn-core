// Backend reachability: one place that notices "the server is gone", so pages
// don't each have to — and don't mistake an outage for empty data or a
// missing configuration.
//
// installBackendWatch() (hooks.client.ts) wraps fetch. When a same-origin
// request fails at the network level or comes back 502/503/504, the wrapper
// probes PROBE_URL before handing the result to the caller. A 503 alone is no
// proof: the backend itself answers Connect Unavailable (503) for features an
// instance has switched off, so the probe decides. The caller still gets its
// original response or error, but by the time its catch runs,
// `backend.reachable` is settled: a page can check it to tell an outage (the
// banner covers that) from a real API error.
//
// While the backend is down, the probe repeats with back-off. A recovery the
// root layout load was waiting on (see whileReachable) just lets the
// navigation finish. Any other recovery leaves pages with stale errors, so it
// becomes 'restored', and BackendBanner offers to reload their data.

import { isSameOrigin } from '#lib/origin.js';
import { m } from '#lib/paraglide/messages.js';

export const PROBE_URL = '/api/version';
const PROBE_TIMEOUT_MS = 5000;
export const RETRY_MIN_MS = 2000;
export const RETRY_MAX_MS = 30000;

const GATEWAY_STATUSES = new Set([502, 503, 504]);

type Timer = ReturnType<typeof setTimeout>;

export type BackendState = 'up' | 'down' | 'restored';

export class BackendStatus {
	state = $state<BackendState>('up');
	// Bumped when pages should refetch after an outage; the root layout keys
	// its content on it, so pages remount and their onMount fetches run again.
	generation = $state(0);
	// When the next automatic probe runs (epoch ms; 0 = none scheduled).
	nextRetryAt = $state(0);

	#probe: () => Promise<boolean>;
	#inflight: Promise<boolean> | undefined;
	#retryTimer: Timer | undefined;
	#retryDelay = RETRY_MIN_MS;
	#waiters: (() => void)[] = [];

	constructor(probe: () => Promise<boolean>) {
		this.#probe = probe;
	}

	get reachable(): boolean {
		return this.state !== 'down';
	}

	// The probe must not run through a watched fetch: a failing probe would
	// wait on itself.
	useProbe(probe: () => Promise<boolean>) {
		this.#probe = probe;
	}

	// Probes now, sharing a probe already in flight, and records the result.
	check(): Promise<boolean> {
		this.#inflight ??= this.#probe()
			.catch(() => false)
			.then((ok) => {
				this.#inflight = undefined;
				this.#record(ok);
				return ok;
			});
		return this.#inflight;
	}

	// Resolves once the backend is reachable (immediately if it is).
	whenReachable(): Promise<void> {
		if (this.reachable) return Promise.resolve();
		return new Promise((resolve) => this.#waiters.push(resolve));
	}

	// Pages have refetched (or the user doesn't care): back to normal.
	settle(reloaded: boolean) {
		if (this.state !== 'restored') return;
		if (reloaded) this.generation++;
		this.state = 'up';
	}

	#record(ok: boolean) {
		clearTimeout(this.#retryTimer);
		this.#retryTimer = undefined;
		if (!ok) {
			this.state = 'down';
			this.nextRetryAt = Date.now() + this.#retryDelay;
			this.#retryTimer = setTimeout(() => void this.check(), this.#retryDelay);
			this.#retryDelay = Math.min(this.#retryDelay * 2, RETRY_MAX_MS);
			return;
		}
		this.nextRetryAt = 0;
		this.#retryDelay = RETRY_MIN_MS;
		if (this.state !== 'down') return;
		// A waiting load renders fresh data once it resumes; nothing is stale.
		const waiters = this.#waiters.splice(0);
		this.state = waiters.length > 0 ? 'up' : 'restored';
		for (const resolve of waiters) resolve();
	}
}

// Reachable = the backend itself answered. A proxy's own error page or a
// static fallback can be a 200 too, hence the JSON check.
export function probeBackend(base: typeof fetch): () => Promise<boolean> {
	return async () => {
		const res = await base(PROBE_URL, {
			cache: 'no-store',
			signal: AbortSignal.timeout(PROBE_TIMEOUT_MS)
		});
		return res.ok && (res.headers.get('Content-Type') ?? '').includes('application/json');
	};
}

// Until installBackendWatch() runs there is nothing feeding it, and it stays 'up'.
export const backend = new BackendStatus(probeBackend((...args) => fetch(...args)));

function isAbort(err: unknown, init: RequestInit | undefined): boolean {
	return (err as { name?: unknown })?.name === 'AbortError' || init?.signal?.aborted === true;
}

// Wraps fetch so a same-origin request that looks like an outage settles
// `status` before its caller sees the result. Cross-origin requests — map
// tiles, styles — say nothing about our backend and pass through.
export function watchBackend(
	base: typeof fetch,
	origin: string,
	status: BackendStatus = backend
): typeof fetch {
	return async (input, init) => {
		if (!isSameOrigin(input, origin)) return base(input, init);
		let res: Response;
		try {
			res = await base(input, init);
		} catch (err) {
			if (!isAbort(err, init)) await status.check();
			throw err;
		}
		if (GATEWAY_STATUSES.has(res.status)) await status.check();
		return res;
	};
}

// Runs work; if it fails because the backend is unreachable, waits for it to
// come back and runs it again. For loads whose failure would otherwise be
// mistaken for an answer — the root layout reading "logged out" sends every
// guarded page to /login.
export async function whileReachable<T>(
	work: () => Promise<T>,
	status: BackendStatus = backend
): Promise<T> {
	for (;;) {
		try {
			return await work();
		} catch (err) {
			if (status.reachable) throw err;
			await status.whenReachable();
		}
	}
}

const WATCHED = Symbol.for('cairn.backend.watched');

// Replaces the global fetch with the watching wrapper, and points the shared
// status's probe at the fetch it wraps, so probing is never observed (or
// counted by the loading bar) itself. Idempotent.
export function installBackendWatch(
	target: { fetch: typeof fetch; location: { origin: string } } = window,
	status: BackendStatus = backend
): void {
	if ((target.fetch as unknown as Record<symbol, boolean>)[WATCHED]) return;
	const base = target.fetch.bind(target);
	status.useProbe(probeBackend(base));
	const watched = watchBackend(base, target.location.origin, status);
	Object.defineProperty(watched, WATCHED, { value: true });
	target.fetch = watched;
}

export interface LoadFailure {
	// The backend was unreachable: the banner explains it, the page needn't.
	outage: boolean;
	message: string;
}

// Captures a failed load for the page to render (LoadError.svelte). Taken at
// failure time, so a later recovery doesn't turn an outage note into a raw
// network error while the page still shows stale state.
export function loadFailure(err: unknown, status: BackendStatus = backend): LoadFailure {
	const message = err instanceof Error ? err.message : String(err);
	return { outage: !status.reachable, message };
}

// One line for an action's error slot (a failed save, delete, toggle): the
// banner explains an outage, but the user still needs to know this didn't happen.
export function failureText(failure: LoadFailure): string {
	return failure.outage ? m.backend_action_unreachable() : failure.message || m.action_failed();
}
