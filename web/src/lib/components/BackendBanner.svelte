<script lang="ts">
	import { invalidateAll } from '$app/navigation';
	import { backend } from '#lib/backend.svelte.js';
	import { m } from '#lib/paraglide/messages.js';

	// Mounted outside the SvelteKit tree (hooks.client.ts), so it shows even
	// while the root layout load is still waiting for the backend.

	let busy = $state(false);

	let now = $state(Date.now());
	$effect(() => {
		if (backend.state !== 'down') return;
		now = Date.now();
		const tick = setInterval(() => (now = Date.now()), 1000);
		return () => clearInterval(tick);
	});
	const retryIn = $derived(Math.max(0, Math.ceil((backend.nextRetryAt - now) / 1000)));

	// Loads rerun first, then the layout remounts pages so onMount fetches rerun too.
	async function reload() {
		busy = true;
		try {
			await invalidateAll();
		} finally {
			backend.settle(true);
			busy = false;
		}
	}

	async function retry() {
		busy = true;
		try {
			if ((await backend.check()) && backend.state === 'restored') await reload();
		} finally {
			busy = false;
		}
	}
</script>

{#if backend.state !== 'up'}
	<div
		class="fixed inset-x-0 bottom-4 z-50 flex justify-center px-4"
		role={backend.state === 'down' ? 'alert' : 'status'}
	>
		<div
			class="flex max-w-xl flex-wrap items-center gap-x-4 gap-y-2 rounded-lg border px-4 py-3 text-sm shadow-lg shadow-black/40"
			class:border-red-700={backend.state === 'down'}
			class:bg-red-950={backend.state === 'down'}
			class:text-red-100={backend.state === 'down'}
			class:border-emerald-700={backend.state === 'restored'}
			class:bg-emerald-950={backend.state === 'restored'}
			class:text-emerald-100={backend.state === 'restored'}
		>
			{#if backend.state === 'down'}
				<div class="min-w-0 flex-1">
					<div class="font-medium">{m.backend_down_title()}</div>
					<div class="mt-0.5 text-xs text-red-200/80">
						{m.backend_down_detail()}
						{#if retryIn > 0 && !busy}
							· {m.backend_retry_in({ seconds: retryIn })}
						{/if}
					</div>
				</div>
				<button
					type="button"
					onclick={retry}
					disabled={busy}
					class="rounded border border-red-600 px-3 py-1 text-xs font-medium hover:bg-red-900 disabled:opacity-50"
				>
					{busy ? m.backend_checking() : m.backend_retry_now()}
				</button>
			{:else}
				<div class="min-w-0 flex-1 font-medium">{m.backend_restored()}</div>
				<button
					type="button"
					onclick={reload}
					disabled={busy}
					class="rounded border border-emerald-600 px-3 py-1 text-xs font-medium hover:bg-emerald-900 disabled:opacity-50"
				>
					{m.backend_reload()}
				</button>
				<button
					type="button"
					onclick={() => backend.settle(false)}
					class="text-xs text-emerald-300/80 hover:text-emerald-100"
				>
					{m.backend_dismiss()}
				</button>
			{/if}
		</div>
	</div>
{/if}
