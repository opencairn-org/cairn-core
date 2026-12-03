<script lang="ts">
	import { formatRelativeDate } from '#lib/format.js';
	import { failureText, loadFailure, type LoadFailure } from '#lib/backend.svelte.js';
	import { ensureOk, fetchJSON } from '#lib/http.js';
	import LoadError from '#lib/components/LoadError.svelte';

	type Report = {
		id: string;
		reporter: string;
		target_kind: string;
		target_id: string;
		reason: string;
		status: string;
		created_at: string;
	};

	let reports = $state<Report[]>([]);
	let statusFilter = $state('open');
	let loaded = $state(false);
	// "No reports." only after the queue answered.
	let failure = $state<LoadFailure | null>(null);
	// Per-report action failures, shown on the report's card.
	let actionError = $state<Record<string, string>>({});

	async function load() {
		failure = null;
		try {
			reports =
				(await fetchJSON<{ reports?: Report[] }>(`/api/admin/reports?status=${statusFilter}`))
					.reports ?? [];
		} catch (e) {
			failure = loadFailure(e);
		}
		loaded = true;
	}

	async function act(reportId: string, send: () => Promise<Response>): Promise<boolean> {
		actionError = { ...actionError, [reportId]: '' };
		try {
			await ensureOk(await send());
			return true;
		} catch (e) {
			actionError = { ...actionError, [reportId]: failureText(loadFailure(e)) };
			return false;
		}
	}

	async function resolve(id: string, status: string) {
		const ok = await act(id, () =>
			fetch(`/api/admin/reports/${id}/resolve`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ status })
			})
		);
		if (ok) reports = reports.filter((r) => r.id !== id);
	}

	async function hideActivity(r: Report) {
		const ok = await act(r.id, () =>
			fetch(`/api/admin/activities/${r.target_id}/hide`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify({ hidden: true })
			})
		);
		if (ok) alert('Activity hidden from all non-owner views.');
	}

	$effect(() => {
		void statusFilter;
		load();
	});
</script>

<svelte:head><title>Moderation · Cairn admin</title></svelte:head>

<div class="mx-auto max-w-3xl px-4 py-6">
	<div class="mb-4 flex items-center justify-between">
		<h1 class="text-xl font-semibold">Moderation queue</h1>
		<select bind:value={statusFilter} class="rounded border px-2 py-1 text-sm">
			<option value="open">Open</option>
			<option value="reviewed">Reviewed</option>
			<option value="dismissed">Dismissed</option>
			<option value="">All</option>
		</select>
	</div>

	{#if failure}
		<LoadError {failure} />
	{:else if loaded && reports.length === 0}
		<p class="rounded-lg border border-dashed p-8 text-center text-sm text-gray-500">No reports.</p>
	{/if}

	<div class="space-y-3">
		<!-- A failed reload under a new filter must not show the old filter's reports. -->
		{#each failure ? [] : reports as r (r.id)}
			<div class="rounded-lg border bg-white p-4 shadow-sm">
				<div
					class="mb-1 flex items-center justify-between text-xs text-gray-500 max-md:flex-wrap max-md:gap-1"
				>
					<span>{r.target_kind} · {formatRelativeDate(r.created_at)} · by {r.reporter}</span>
					<span class="rounded bg-gray-100 px-2 py-0.5">{r.status}</span>
				</div>
				<p class="mb-2 text-sm">{r.reason || '(no reason given)'}</p>
				<div class="text-xs text-gray-400 max-md:break-all">target: {r.target_id}</div>
				<div class="mt-3 flex gap-2 max-md:flex-wrap">
					{#if r.target_kind === 'activity'}
						<button
							onclick={() => hideActivity(r)}
							class="rounded border px-3 py-1 text-xs text-red-600 hover:bg-red-50"
						>
							Hide activity
						</button>
					{/if}
					<button
						onclick={() => resolve(r.id, 'reviewed')}
						class="rounded border px-3 py-1 text-xs hover:bg-gray-50"
					>
						Mark reviewed
					</button>
					<button
						onclick={() => resolve(r.id, 'dismissed')}
						class="rounded border px-3 py-1 text-xs text-gray-500 hover:bg-gray-50"
					>
						Dismiss
					</button>
				</div>
				{#if actionError[r.id]}
					<p class="mt-2 text-xs text-red-600">{actionError[r.id]}</p>
				{/if}
			</div>
		{/each}
	</div>
</div>
