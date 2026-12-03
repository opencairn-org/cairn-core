<script lang="ts">
	import { onMount } from 'svelte';
	import { formatRelativeDate } from '#lib/format.js';
	import LoadError from '#lib/components/LoadError.svelte';
	import { failureText, loadFailure, type LoadFailure } from '#lib/backend.svelte.js';
	import { ensureOk, fetchJSON } from '#lib/http.js';

	// Kudos + comments for an activity. Self-contained: it probes the social
	// endpoints; if the viewer isn't permitted (403) it renders nothing.
	let { activityId }: { activityId: string } = $props();

	type Card = { id: string; username: string; display_name: string; avatar_url: string };
	type Comment = { id: string; body: string; created_at: string; author: Card };

	let permitted = $state(true);
	let count = $state(0);
	let hasKudos = $state(false);
	let kudosers = $state<Card[]>([]);
	let comments = $state<Comment[]>([]);
	let draft = $state('');
	let busy = $state(false);
	// Load failures replace the count / "no comments" (which would read as
	// none); action errors sit next to the control that failed.
	let kudosFailure = $state<LoadFailure | null>(null);
	let commentsFailure = $state<LoadFailure | null>(null);
	let kudosError = $state<string | null>(null);
	let commentError = $state<string | null>(null);

	async function loadKudos() {
		const res = await fetch(`/api/activities/${activityId}/kudos`);
		if (res.status === 403) {
			permitted = false;
			return;
		}
		const b = await (await ensureOk(res)).json();
		count = b.count;
		hasKudos = b.has_kudos;
		kudosers = b.kudosers ?? [];
		kudosFailure = null;
	}
	// Keeps the last good list on failure; the failure note shows beside it.
	async function loadComments() {
		try {
			const b = await fetchJSON<{ comments?: Comment[] }>(`/api/activities/${activityId}/comments`);
			comments = b.comments ?? [];
			commentsFailure = null;
		} catch (e) {
			commentsFailure = loadFailure(e);
		}
	}

	async function toggleKudos() {
		busy = true;
		kudosError = null;
		try {
			const b = await fetchJSON<{ count: number; has_kudos: boolean }>(
				`/api/activities/${activityId}/kudos`,
				{
					method: hasKudos ? 'DELETE' : 'POST',
					headers: { 'Content-Type': 'application/json' }
				}
			);
			count = b.count;
			hasKudos = b.has_kudos;
			kudosFailure = null;
			// Only refreshes the names; the toggle itself is done, so a failed
			// refresh just leaves them stale.
			await loadKudos().catch(() => {});
		} catch (e) {
			kudosError = failureText(loadFailure(e));
		} finally {
			busy = false;
		}
	}

	async function postComment() {
		const text = draft.trim();
		if (!text) return;
		busy = true;
		commentError = null;
		try {
			await ensureOk(
				await fetch(`/api/activities/${activityId}/comments`, {
					method: 'POST',
					headers: { 'Content-Type': 'application/json' },
					body: JSON.stringify({ body: text })
				})
			);
			draft = '';
			await loadComments();
		} catch (e) {
			// The draft stays, so nothing typed is lost.
			commentError = failureText(loadFailure(e));
		} finally {
			busy = false;
		}
	}

	async function deleteComment(id: string) {
		commentError = null;
		try {
			await ensureOk(await fetch(`/api/comments/${id}`, { method: 'DELETE' }));
			comments = comments.filter((c) => c.id !== id);
		} catch (e) {
			commentError = failureText(loadFailure(e));
		}
	}

	onMount(async () => {
		try {
			await loadKudos();
		} catch (e) {
			kudosFailure = loadFailure(e);
		}
		if (permitted) await loadComments();
	});
</script>

{#if permitted}
	<section class="mt-6 rounded-lg border border-zinc-800 p-4">
		<div class="mb-4 flex items-center gap-3">
			<button
				onclick={toggleKudos}
				disabled={busy}
				class={`flex items-center gap-2 rounded-full px-4 py-2 text-sm font-medium ${hasKudos ? 'bg-orange-600 text-white' : 'border border-zinc-700 text-zinc-300 hover:border-orange-600'} disabled:opacity-50`}
			>
				<span>👏</span>
				<span>{hasKudos ? 'Given' : 'Kudos'}</span>
			</button>
			{#if kudosFailure}
				<LoadError failure={kudosFailure} inline />
			{:else}
				<span class="text-sm text-zinc-400">{count} {count === 1 ? 'kudos' : 'kudos'}</span>
			{/if}
			{#if kudosError}<span class="text-xs text-red-300">{kudosError}</span>{/if}
		</div>
		{#if kudosers.length > 0}
			<div class="mb-4 flex flex-wrap gap-2 text-xs text-zinc-400">
				{#each kudosers as k (k.id)}
					<a href={`/u/${k.username}`} class="hover:underline">{k.display_name || k.username}</a>
				{/each}
			</div>
		{/if}

		<h3 class="mb-2 text-sm font-semibold text-zinc-300">Comments</h3>
		<div class="space-y-3">
			{#each comments as c (c.id)}
				<div class="rounded border border-zinc-800 p-3 text-sm">
					<div class="mb-1 flex items-center justify-between text-xs text-zinc-500">
						<a href={`/u/${c.author?.username}`} class="font-medium text-zinc-300 hover:underline">
							{c.author?.display_name || c.author?.username}
						</a>
						<span>{formatRelativeDate(c.created_at)}</span>
					</div>
					<p class="whitespace-pre-line text-zinc-200">{c.body}</p>
					<button
						onclick={() => deleteComment(c.id)}
						class="mt-1 text-xs text-zinc-600 hover:text-red-400"
					>
						Delete
					</button>
				</div>
			{/each}
			{#if commentsFailure}
				<LoadError failure={commentsFailure} inline />
			{:else if comments.length === 0}
				<p class="text-sm text-zinc-500">No comments yet.</p>
			{/if}
		</div>

		<div class="mt-3 flex gap-2">
			<input
				bind:value={draft}
				placeholder="Add a comment…"
				onkeydown={(e) => e.key === 'Enter' && postComment()}
				class="flex-1 rounded border border-zinc-700 bg-zinc-900 px-3 py-2 text-sm text-zinc-100"
			/>
			<button
				onclick={postComment}
				disabled={busy || !draft.trim()}
				class="rounded bg-blue-600 px-4 py-2 text-sm font-medium text-white hover:bg-blue-700 disabled:opacity-50"
			>
				Post
			</button>
		</div>
		{#if commentError}<p class="mt-2 text-xs text-red-300">{commentError}</p>{/if}
	</section>
{/if}
