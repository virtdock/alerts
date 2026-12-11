<script lang="ts">
	import Icon from './Icon.svelte';
	import RuleDialog from './RuleDialog.svelte';
	import Toggle from './Toggle.svelte';
	import { plural, ruleSummary } from './format';
	import { store } from './store.svelte';
	import type { NodeInfo, Rule, RuleDef, RuleSet } from './types';

	let { nodes }: { nodes: NodeInfo[] } = $props();

	let set = $state<RuleSet | null>(null);
	let error = $state('');
	let editing = $state<RuleDef | null>(null);
	const admin = $derived(store.can('admin'));

	async function load() {
		try {
			set = await store.host!.backend.get<RuleSet>('/rules');
			error = '';
		} catch (e) {
			error = (e as Error).message;
		}
	}
	$effect(() => {
		void load();
	});

	const ruleOf = (id: string) => set?.rules.find((r) => r.id === id);
	const nodeName = (id: string) => nodes.find((n) => n.id === id)?.name ?? id;
	const groups = $derived.by(() => {
		const out: { name: string; defs: RuleDef[] }[] = [];
		for (const d of set?.defs ?? []) {
			let g = out.find((x) => x.name === d.category);
			if (!g) out.push((g = { name: d.category, defs: [] }));
			g.defs.push(d);
		}
		return out;
	});
	const anyExec = $derived(nodes.some((n) => n.exec));

	function saved(r: Rule) {
		if (!set) return;
		set.rules = set.rules.map((x) => (x.id === r.id ? r : x));
		void store.refresh();
	}

	async function toggle(d: RuleDef, on: boolean) {
		const r = ruleOf(d.id);
		if (!r) return;
		try {
			saved(await store.host!.backend.put<Rule>(`/rules/${d.id}`, { ...r, enabled: on }));
			store.host?.toast('success', `${d.name} ${on ? 'on' : 'off'}`);
		} catch (e) {
			store.host?.toast('error', (e as Error).message);
		}
	}
</script>

{#if error}
	<div class="alert"><Icon name="alert" size={14} /> {error}</div>
{:else if !set}
	<p class="muted"><Icon name="loader" spin size={14} /> Loading…</p>
{:else}
	<p class="intro muted">
		What virtdock watches. Each rule starts with settings that suit most clusters{admin ? '; change them to fit yours' : ''}.
	</p>
	{#each groups as g (g.name)}
		<h3 class="section-title">{g.name}</h3>
		<div class="card">
			{#each g.defs as d (d.id)}
				{@const r = ruleOf(d.id)}
				{#if r}
					<div class="rule" class:off={!r.enabled}>
						<Toggle checked={r.enabled} disabled={!admin} label={r.enabled ? `Turn ${d.name} off` : `Turn ${d.name} on`} onchange={(on) => toggle(d, on)} />
						<div class="what">
							<div class="name">
								{d.name}
								{#if set.open[d.id]}<span class="badge warn">{plural(set.open[d.id], 'open alert')}</span>{/if}
							</div>
							<div class="desc">{d.description}</div>
							{#if r.enabled}
								<div class="sum">{ruleSummary(d, r, nodeName)}</div>
								{#if d.needsExec && !anyExec}<div class="sum warn">No node can be checked: this needs a node virtdock reaches over SSH.</div>{/if}
							{/if}
						</div>
						{#if admin}
							<button class="btn sm ghost" onclick={() => (editing = d)} aria-label={`Change ${d.name}`}><Icon name="edit" size={14} /> Change</button>
						{/if}
					</div>
				{/if}
			{/each}
		</div>
	{/each}
{/if}

{#if editing && set}
	{@const r = ruleOf(editing.id)}
	{#if r}
		<RuleDialog bind:open={() => !!editing, (v) => { if (!v) editing = null; }} def={editing} rule={r} {nodes} onsaved={saved} />
	{/if}
{/if}

<style>
	.intro {
		margin: 0 0 0.25rem;
		font-size: 0.875rem;
	}
	.muted {
		color: var(--text-muted);
	}
	p.muted:not(.intro) {
		display: flex;
		gap: 0.4rem;
		align-items: center;
	}
	.section-title {
		margin-top: 1.25rem;
	}
	.rule {
		display: flex;
		align-items: flex-start;
		gap: 0.9rem;
		padding: 0.85rem 1rem;
	}
	.rule + .rule {
		border-top: 1px solid var(--border);
	}
	.rule :global(.sw) {
		margin-top: 0.1rem;
	}
	.what {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.2rem;
	}
	.name {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		font-weight: 600;
	}
	.off .name {
		color: var(--text-muted);
	}
	.desc {
		font-size: 0.8125rem;
		color: var(--text-muted);
	}
	.sum {
		font-size: 0.8125rem;
		font-weight: 500;
	}
	.sum.warn {
		color: var(--critical-text);
	}
</style>
