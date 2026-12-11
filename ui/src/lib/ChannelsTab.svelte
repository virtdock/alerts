<script lang="ts">
	import ChannelDialog from './ChannelDialog.svelte';
	import Icon from './Icon.svelte';
	import Toggle from './Toggle.svelte';
	import { ago, typeIcon } from './format';
	import { store } from './store.svelte';
	import type { Channel, ChannelSet, Settings } from './types';

	let { addNow = $bindable(false) }: { addNow?: boolean } = $props();

	let set = $state<ChannelSet | null>(null);
	let error = $state('');
	let dialog = $state(false);
	let editing = $state<Channel | null>(null);
	let testing = $state('');
	let settings = $state<Settings>({ baseURL: '', remindMinutes: 0 });
	let savingSettings = $state(false);

	async function load() {
		try {
			set = await store.host!.backend.get<ChannelSet>('/channels');
			settings = { ...set.settings };
			error = '';
		} catch (e) {
			error = (e as Error).message;
		}
	}
	$effect(() => {
		void load();
	});

	// The page asks to open "Add channel" right away (from its banner).
	$effect(() => {
		if (addNow && set) {
			addNow = false;
			add();
		}
	});

	function add() {
		editing = null;
		dialog = true;
	}

	function edit(c: Channel) {
		editing = c;
		dialog = true;
	}

	function strip(c: Channel): Channel {
		const { secrets: _s, target: _t, lastSent: _a, lastError: _b, lastErrorAt: _c, ...rest } = c;
		return rest;
	}

	async function toggle(c: Channel, on: boolean) {
		await store.act(() => store.host!.backend.put(`/channels/${c.id}`, { ...strip(c), enabled: on }), `${c.name} ${on ? 'on' : 'off'}`);
		await load();
	}

	async function test(c: Channel) {
		testing = c.id!;
		await store.act(() => store.host!.backend.post('/channels/test', strip(c)), `Test sent to ${c.name}`);
		testing = '';
		await load();
	}

	async function remove(c: Channel) {
		if (!confirm(`Remove ${c.name}? Alerts won't be sent there any more.`)) return;
		await store.act(() => store.host!.backend.del(`/channels/${c.id}`), `${c.name} removed`);
		await load();
	}

	async function saveSettings() {
		savingSettings = true;
		const ok = await store.act(() => store.host!.backend.put('/settings', settings), 'Settings saved');
		savingSettings = false;
		if (ok) await load();
	}

	const reminders = [
		{ v: 0, l: 'Never' },
		{ v: 60, l: 'Every hour' },
		{ v: 240, l: 'Every 4 hours' },
		{ v: 720, l: 'Every 12 hours' },
		{ v: 1440, l: 'Once a day' }
	];
	const here = typeof location !== 'undefined' ? location.origin : '';
	const settingsChanged = $derived(!!set && (settings.baseURL !== set.settings.baseURL || settings.remindMinutes !== set.settings.remindMinutes));
</script>

{#if error}
	<div class="alert"><Icon name="alert" size={14} /> {error}</div>
{:else if !set}
	<p class="muted"><Icon name="loader" spin size={14} /> Loading…</p>
{:else}
	<div class="head">
		<p class="muted">Where alerts are sent. Several alerts found in the same check arrive as one message.</p>
		<button class="btn primary" onclick={add}><Icon name="plus" size={14} /> Add channel</button>
	</div>

	{#if set.channels.length === 0}
		<div class="card">
			<div class="empty">
				<Icon name="bell" size={28} />
				<p>No channels yet, so alerts only show on this page.</p>
				<button class="btn primary" onclick={add}><Icon name="plus" size={14} /> Add a channel</button>
			</div>
		</div>
	{:else}
		<div class="card">
			{#each set.channels as c (c.id)}
				<div class="ch" class:off={!c.enabled}>
					<Toggle checked={c.enabled} label={c.enabled ? `Pause ${c.name}` : `Turn ${c.name} on`} onchange={(on) => toggle(c, on)} />
					<span class="ic"><Icon name={typeIcon[c.type] ?? 'bell'} size={17} /></span>
					<div class="what">
						<div class="name">{c.name} <span class="muted small">{c.target}</span></div>
						<div class="muted small">
							{c.minSeverity === 'critical' ? 'Critical alerts only' : 'Warnings and critical'}{c.sendResolved ? ', and when resolved' : ''}
						</div>
						{#if c.lastError}
							<div class="err small"><Icon name="alert" size={12} /> Failed {ago(c.lastErrorAt)}: {c.lastError}</div>
						{:else if c.lastSent}
							<div class="ok small"><Icon name="check" size={12} /> Last sent {ago(c.lastSent)}</div>
						{:else}
							<div class="muted small">Nothing sent yet</div>
						{/if}
					</div>
					<div class="acts">
						<button class="btn sm" disabled={testing === c.id} onclick={() => test(c)}>
							<Icon name={testing === c.id ? 'loader' : 'send'} size={13} spin={testing === c.id} /> Test
						</button>
						<button class="btn sm ghost icon" aria-label={`Edit ${c.name}`} onclick={() => edit(c)}><Icon name="edit" size={14} /></button>
						<button class="btn sm ghost icon" aria-label={`Remove ${c.name}`} onclick={() => remove(c)}><Icon name="trash" size={14} /></button>
					</div>
				</div>
			{/each}
		</div>
	{/if}

	<h3 class="section-title">Messages</h3>
	<div class="card">
		<div class="card-body">
			<div class="form-grid">
				<label class="field">
					<span>Link to virtdock</span>
					<input class="input" type="url" bind:value={settings.baseURL} placeholder="https://virtdock.example.com" />
					<small>
						Messages link to the alerts page at this address.
						{#if here && settings.baseURL !== here}<button class="linkbtn" onclick={() => (settings.baseURL = here)}>Use {here}</button>{/if}
					</small>
				</label>
				<label class="field">
					<span>Remind me about open alerts</span>
					<select class="input" bind:value={settings.remindMinutes}>
						{#each reminders as r (r.v)}<option value={r.v}>{r.l}</option>{/each}
					</select>
					<small>Until someone says they're on it, snoozes it, or it's resolved.</small>
				</label>
			</div>
			<div class="save">
				<button class="btn primary" disabled={!settingsChanged || savingSettings} onclick={saveSettings}>Save</button>
			</div>
		</div>
	</div>

	<ChannelDialog bind:open={dialog} types={set.types} channel={editing} onsaved={load} />
{/if}

<style>
	.muted {
		color: var(--text-muted);
	}
	p.muted {
		display: flex;
		gap: 0.4rem;
		align-items: center;
		margin: 0;
		font-size: 0.875rem;
	}
	.small {
		font-size: 0.75rem;
		font-weight: 400;
	}
	.head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		flex-wrap: wrap;
		margin-bottom: 0.9rem;
	}
	.empty {
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.6rem;
	}
	.empty p {
		margin: 0;
	}
	.ch {
		display: flex;
		align-items: center;
		gap: 0.85rem;
		padding: 0.8rem 1rem;
	}
	.ch + .ch {
		border-top: 1px solid var(--border);
	}
	.ch.off .ic,
	.ch.off .name {
		opacity: 0.55;
	}
	.ic {
		display: grid;
		place-items: center;
		width: 2.2rem;
		height: 2.2rem;
		border-radius: 9px;
		color: var(--accent);
		background: var(--accent-soft);
		flex-shrink: 0;
	}
	.what {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.15rem;
	}
	.name {
		font-weight: 600;
		overflow-wrap: anywhere;
	}
	.err {
		color: var(--critical-text);
		display: flex;
		gap: 0.3rem;
		align-items: center;
		overflow-wrap: anywhere;
	}
	.ok {
		color: var(--good-text);
		display: flex;
		gap: 0.3rem;
		align-items: center;
	}
	.acts {
		display: flex;
		gap: 0.3rem;
		flex-shrink: 0;
	}
	@media (max-width: 640px) {
		.ch {
			flex-wrap: wrap;
		}
		.acts {
			width: 100%;
			padding-left: 3rem;
		}
	}
	.save {
		display: flex;
		justify-content: flex-end;
	}
	.linkbtn {
		all: unset;
		cursor: pointer;
		color: var(--accent);
	}
	.linkbtn:hover {
		text-decoration: underline;
	}
</style>
