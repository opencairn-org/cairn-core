<script lang="ts">
	import type { LoadFailure } from '#lib/backend.svelte.js';
	import { m } from '#lib/paraglide/messages.js';

	// In place of data whose load failed — never an empty state. `inline` for
	// a small slot (a card, a sidebar list) instead of a page section.
	let { failure, inline = false }: { failure: LoadFailure; inline?: boolean } = $props();

	const text = $derived(
		failure.outage ? m.backend_unavailable() : m.load_failed({ message: failure.message || '—' })
	);
</script>

{#if inline}
	<p class="text-xs" class:text-zinc-500={failure.outage} class:text-red-300={!failure.outage}>
		{text}
	</p>
{:else if failure.outage}
	<div class="rounded-lg border border-zinc-800 bg-zinc-900/40 p-4 text-sm text-zinc-400">
		{text}
	</div>
{:else}
	<div class="rounded-lg border border-red-700/50 bg-red-950/30 p-4 text-sm text-red-300">
		{text}
	</div>
{/if}
