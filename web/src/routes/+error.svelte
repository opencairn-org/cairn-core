<script lang="ts">
	import { page } from '$app/state';
	import LoadError from '#lib/components/LoadError.svelte';
	import { m } from '#lib/paraglide/messages.js';

	// Load errors (thrown by a +page.ts / +layout.ts) render here, inside the
	// root layout. An outage gets the neutral note; the banner offers the retry.
	const message = $derived(page.error?.message ?? '');
</script>

<svelte:head><title>{page.status} · Cairn</title></svelte:head>

<div class="mx-auto max-w-xl space-y-4 py-12">
	{#if page.error?.outage}
		<LoadError failure={{ outage: true, message }} />
	{:else}
		<div class="text-xs uppercase tracking-widest text-zinc-500">{page.status}</div>
		<h1 class="text-2xl font-semibold tracking-tight">{m.error_page_title()}</h1>
		{#if message}
			<p class="text-sm text-zinc-400">{message}</p>
		{/if}
	{/if}
	<a href="/" class="inline-block text-sm text-accent-400 hover:text-accent-300">
		{m.error_page_back()}
	</a>
</div>
