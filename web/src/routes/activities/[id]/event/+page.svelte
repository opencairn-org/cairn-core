<script lang="ts">
	import { m } from '#lib/paraglide/messages.js';
	import SportIcon from '#lib/components/SportIcon.svelte';
	import LoadError from '#lib/components/LoadError.svelte';
	import { loadFailure, type LoadFailure } from '#lib/backend.svelte.js';
	import { fetchJSON } from '#lib/http.js';
	import { sumKnown } from '#lib/multisport.js';
	import { humanize } from '#lib/activity-filter.svelte.js';
	import { formatDate, formatDistance, formatDuration, formatElevation } from '#lib/format.js';
	import type { PageData } from './$types';

	// The multisport event the activity belongs to: every leg, the transitions
	// included, in the order they were done, and what they add up to.
	let { data }: { data: PageData } = $props();
	const a = $derived(data.activity);

	type Leg = {
		id: string;
		leg_index: number;
		type: string;
		discipline: string;
		title: string;
		start_time: string;
		elapsed_duration_s: number;
		moving_duration_s: number;
		distance_m: number | null;
		elevation_gain_m: number | null;
		current: boolean;
	};

	let legs = $state<Leg[] | null>(null);
	let failure = $state<LoadFailure | null>(null);

	// Keyed on the activity: the page is reused when the route's id changes.
	$effect(() => {
		const id = a.id;
		legs = null;
		failure = null;
		fetchJSON<{ legs?: Leg[] }>(`/api/activities/${id}/legs`)
			.then((body) => {
				if (id === a.id) legs = body.legs ?? [];
			})
			.catch((e) => {
				if (id === a.id) failure = loadFailure(e);
			});
	});

	// Null when no leg has the value, so the page shows a dash and not a zero.
	const sum = (pick: (leg: Leg) => number | null) => sumKnown((legs ?? []).map(pick));
	const first = $derived(legs?.[0]);
	const transitions = $derived((legs ?? []).filter((leg) => leg.type === 'transition').length);

	function legName(leg: Leg): string {
		return leg.type === 'transition'
			? m.multisport_transition()
			: humanize(leg.discipline || leg.type);
	}
</script>

<svelte:head><title>{m.multisport_title()} · Cairn</title></svelte:head>

<div class="space-y-6">
	<header class="space-y-1">
		<a href={`/activities/${a.id}`} class="text-xs text-accent-400 hover:text-accent-300">
			← {m.multisport_back()}
		</a>
		<h1 class="text-2xl font-semibold tracking-tight">{m.multisport_title()}</h1>
		{#if first}
			<p class="text-sm text-zinc-500">{formatDate(first.start_time)}</p>
		{/if}
	</header>

	{#if failure}
		<LoadError {failure} />
	{:else if legs && legs.length === 0}
		<div
			class="rounded-lg border border-zinc-800 bg-zinc-900/40 p-8 text-center text-sm text-zinc-400"
		>
			{m.multisport_none()}
		</div>
	{:else if legs}
		<dl class="grid grid-cols-2 gap-3 sm:grid-cols-4">
			<div class="rounded-lg border border-zinc-800 bg-zinc-900/40 px-4 py-3">
				<dt class="text-xs text-zinc-500">{m.col_distance()}</dt>
				<dd class="mt-1 text-lg tabular-nums">{formatDistance(sum((leg) => leg.distance_m))}</dd>
			</div>
			<div class="rounded-lg border border-zinc-800 bg-zinc-900/40 px-4 py-3">
				<dt class="text-xs text-zinc-500">{m.col_duration()}</dt>
				<dd class="mt-1 text-lg tabular-nums">
					{formatDuration(sum((leg) => leg.elapsed_duration_s) ?? 0)}
				</dd>
			</div>
			<div class="rounded-lg border border-zinc-800 bg-zinc-900/40 px-4 py-3">
				<dt class="text-xs text-zinc-500">{m.detail_stat_moving()}</dt>
				<dd class="mt-1 text-lg tabular-nums">
					{formatDuration(sum((leg) => leg.moving_duration_s) ?? 0)}
				</dd>
			</div>
			<div class="rounded-lg border border-zinc-800 bg-zinc-900/40 px-4 py-3">
				<dt class="text-xs text-zinc-500">{m.col_elevation()}</dt>
				<dd class="mt-1 text-lg tabular-nums">
					{formatElevation(sum((leg) => leg.elevation_gain_m))}
				</dd>
			</div>
		</dl>
		<p class="text-xs text-zinc-500">
			{m.multisport_legs({ legs: legs.length - transitions, transitions })}
		</p>

		<ol class="space-y-3">
			{#each legs as leg (leg.id)}
				<li>
					<a
						href={`/activities/${leg.id}`}
						class="flex items-center gap-5 rounded-lg border px-5 py-4 transition-colors hover:border-zinc-700 hover:bg-zinc-900/80 {leg.type ===
						'transition'
							? 'border-zinc-800/60 bg-zinc-900/20'
							: 'border-zinc-800 bg-zinc-900/40'}"
					>
						<span class="w-5 shrink-0 text-right text-xs tabular-nums text-zinc-600">
							{leg.leg_index}
						</span>
						<div
							class="flex h-12 w-12 shrink-0 items-center justify-center rounded-full bg-zinc-800 text-zinc-300"
						>
							<SportIcon type={leg.discipline || leg.type} size={24} />
						</div>
						<div class="min-w-0 flex-1">
							<div class="truncate font-medium">{legName(leg)}</div>
							{#if leg.title}
								<div class="mt-0.5 truncate text-xs text-zinc-500">{leg.title}</div>
							{/if}
						</div>
						{#if leg.type !== 'transition'}
							<img
								src={`/api/activities/${leg.id}/map.png`}
								alt=""
								loading="lazy"
								class="hidden h-8 w-24 shrink-0 rounded border border-zinc-800 object-cover lg:block"
								onerror={(e) => ((e.currentTarget as HTMLImageElement).style.display = 'none')}
							/>
						{/if}
						<dl class="flex gap-6 text-right text-xs text-zinc-400">
							<div>
								<dt class="text-zinc-500">{m.col_duration()}</dt>
								<dd class="mt-0.5 text-sm tabular-nums text-zinc-100">
									{formatDuration(leg.elapsed_duration_s)}
								</dd>
							</div>
							<div class="hidden sm:block">
								<dt class="text-zinc-500">{m.col_distance()}</dt>
								<dd class="mt-0.5 text-sm tabular-nums text-zinc-100">
									{formatDistance(leg.distance_m)}
								</dd>
							</div>
							<div class="hidden md:block">
								<dt class="text-zinc-500">{m.col_elevation()}</dt>
								<dd class="mt-0.5 text-sm tabular-nums text-zinc-100">
									{formatElevation(leg.elevation_gain_m)}
								</dd>
							</div>
						</dl>
					</a>
				</li>
			{/each}
		</ol>
	{/if}
</div>
