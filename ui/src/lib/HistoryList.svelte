<script lang="ts">
	import Icon from './Icon.svelte';
	import { openFor, when } from './format';
	import { store } from './store.svelte';
	import type { Alert, NodeInfo } from './types';

	// Resolved alerts, all or one node's.
	let { node = '', nodes = [], limit = 500 }: { node?: string; nodes?: NodeInfo[]; limit?: number } = $props();

	let list = $state<Alert[] | null>(null);
	let error = $state('');
	let q = $state('');
	let sev = $state<'' | 'warning' | 'critical'>('');
	let onNode = $state('');

	async function load() {
		try {
			const p = new URLSearchParams({ limit: String(limit) });
			if (node) p.set('node', node);
			list = await store.host!.backend.get<Alert[]>(`/history?${p}`);
			error = '';
		} catch (e) {
			error = (e as Error).message;
		}
	}

	$effect(() => {
		void node;
		void load();
		const t = setInterval(load, 30000);
		return () => clearInterval(t);
	});

	const shown = $derived(
		(list ?? []).filter((a) => {
			if (sev && a.peak !== sev) return false;
			if (onNode && a.node !== onNode && !a.nodes?.includes(onNode)) return false;
			const s = q.trim().toLowerCase();
			return !s || `${a.title} ${a.detail ?? ''} ${a.nodeName ?? ''} ${a.ruleName}`.toLowerCase().includes(s);
		})
	);
</script>

{#if !node}
	<div class="filters">
		<div class="search">
			<Icon name="search" size={14} />
			<input class="input" bind:value={q} placeholder="Search" aria-label="Search history" />
		</div>
		{#if nodes.length > 1}
			<select class="input narrow" bind:value={onNode} aria-label="Node">
				<option value="">All nodes</option>
				{#each nodes as n (n.id)}<option value={n.id}>{n.name}</option>{/each}
			</select>
		{/if}
		<div class="seg">
			<button class:on={sev === ''} onclick={() => (sev = '')}>All</button>
			<button class:on={sev === 'critical'} onclick={() => (sev = 'critical')}>Critical</button>
			<button class:on={sev === 'warning'} onclick={() => (sev = 'warning')}>Warning</button>
		</div>
	</div>
{/if}

{#if error}
	<div class="alert"><Icon name="alert" size={14} /> {error}</div>
{:else if !list}
	<p class="muted"><Icon name="loader" spin size={14} /> Loading…</p>
{:else if shown.length === 0}
	<div class="empty">{list.length ? 'Nothing matches.' : 'No resolved alerts yet.'}</div>
{:else}
	<ul class="hist">
		{#each shown as a (a.id)}
			<li>
				<span class="dot {a.peak || a.severity}" title={a.peak === 'critical' ? 'Was critical' : 'Warning'}></span>
				<div class="what">
					<span class="t">{a.title}</span>
					<span class="muted small">
						{#if !node && a.nodeName}{a.nodeName} · {/if}{a.ruleName}{#if a.resolvedNote} · {a.resolvedNote}{/if}
					</span>
				</div>
				<span class="muted small when" title={`Started ${when(a.started)}, resolved ${when(a.resolved)}`}>{when(a.started)}</span>
				<span class="muted small dur">{a.event ? '' : openFor(a)}</span>
			</li>
		{/each}
	</ul>
	{#if list.length >= limit}<p class="muted small more">Showing the latest {limit}.</p>{/if}
{/if}

<style>
	.filters {
		margin-bottom: 0.9rem;
	}
	.search {
		position: relative;
		flex: 1;
		min-width: 12rem;
		max-width: 22rem;
	}
	.search :global(svg) {
		position: absolute;
		left: 0.65rem;
		top: 50%;
		transform: translateY(-50%);
		color: var(--text-muted);
	}
	.search .input {
		padding-left: 2rem;
	}
	.narrow {
		width: auto;
	}
	.muted {
		color: var(--text-muted);
	}
	p.muted {
		display: flex;
		gap: 0.4rem;
		align-items: center;
	}
	.small {
		font-size: 0.75rem;
	}
	.hist {
		list-style: none;
		margin: 0;
		padding: 0;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface);
	}
	.hist li {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) 9rem 6rem;
		align-items: center;
		gap: 0.8rem;
		padding: 0.6rem 1rem;
	}
	.hist li + li {
		border-top: 1px solid var(--border);
	}
	.what {
		display: flex;
		flex-direction: column;
		min-width: 0;
	}
	.t {
		font-weight: 500;
		overflow-wrap: anywhere;
	}
	.dur {
		text-align: right;
	}
	.dot {
		width: 0.6rem;
		height: 0.6rem;
		border-radius: 50%;
		background: var(--warning);
	}
	.dot.critical {
		background: var(--critical);
	}
	@media (max-width: 640px) {
		.hist li {
			grid-template-columns: auto minmax(0, 1fr) auto;
		}
		.when {
			display: none;
		}
	}
	.more {
		margin-top: 0.5rem;
	}
</style>
