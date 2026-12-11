<script lang="ts">
	import { untrack } from 'svelte';
	import Dialog from './Dialog.svelte';
	import Icon from './Icon.svelte';
	import { typeIcon } from './format';
	import { store } from './store.svelte';
	import type { Channel, ChannelType } from './types';

	let {
		open = $bindable(false),
		types,
		channel = null,
		onsaved
	}: { open?: boolean; types: ChannelType[]; channel?: Channel | null; onsaved: () => void } = $props();

	let ch = $state<Channel>(blank(''));
	let error = $state('');
	let test = $state<{ ok: boolean; msg: string } | null>(null);
	let busy = $state<'' | 'test' | 'save'>('');

	function blank(type: string): Channel {
		const t = types.find((x) => x.id === type);
		const config: Record<string, string> = {};
		for (const f of t?.fields ?? []) config[f.key] = f.default ?? '';
		return { name: t?.name ?? '', type, enabled: true, minSeverity: 'warning', sendResolved: true, config };
	}

	$effect(() => {
		if (!open) return;
		untrack(() => {
			ch = channel ? { ...channel, config: { ...channel.config } } : blank('');
			error = '';
			test = null;
		});
	});

	const type = $derived(types.find((t) => t.id === ch.type));
	const editing = $derived(!!channel?.id);

	function pick(id: string) {
		ch = blank(id);
		error = '';
		test = null;
	}

	function body(): Channel {
		const { secrets: _s, target: _t, lastSent: _a, lastError: _b, lastErrorAt: _c, ...rest } = ch;
		return rest;
	}

	async function sendTest() {
		busy = 'test';
		test = null;
		try {
			await store.host!.backend.post('/channels/test', body());
			test = { ok: true, msg: 'Sent. Check that it arrived.' };
		} catch (e) {
			test = { ok: false, msg: (e as Error).message };
		} finally {
			busy = '';
		}
	}

	async function save() {
		busy = 'save';
		error = '';
		try {
			if (editing) await store.host!.backend.put(`/channels/${ch.id}`, body());
			else await store.host!.backend.post('/channels', body());
			store.host?.toast('success', `${ch.name || type?.name} saved`);
			open = false;
			onsaved();
		} catch (e) {
			error = (e as Error).message;
		} finally {
			busy = '';
		}
	}

	const isSet = (key: string) => !!channel?.secrets?.includes(key) && channel?.type === ch.type;
</script>

<Dialog bind:open title={editing ? `Edit ${channel?.name}` : type ? `Add ${type.name}` : 'Where should alerts go?'}>
	{#if !type}
		<div class="types">
			{#each types as t (t.id)}
				<button class="type" onclick={() => pick(t.id)}>
					<span class="ic"><Icon name={typeIcon[t.id] ?? 'bell'} size={18} /></span>
					<span class="tn">{t.name}</span>
					<span class="td">{t.description}</span>
				</button>
			{/each}
		</div>
	{:else}
		{#if type.help}<p class="help"><Icon name="info" size={14} /> <span>{type.help}</span></p>{/if}
		<label class="field">
			<span>Name</span>
			<input class="input" bind:value={ch.name} maxlength="80" placeholder={type.name} />
		</label>
		{#each type.fields as f (f.key)}
			<label class="field">
				<span>{f.label}{#if !f.required}<small> (optional)</small>{/if}</span>
				{#if f.kind === 'select'}
					<select class="input" bind:value={ch.config[f.key]}>
						{#each f.options ?? [] as o (o)}<option value={o}>{o === 'starttls' ? 'STARTTLS' : o === 'tls' ? 'TLS' : 'None'}</option>{/each}
					</select>
				{:else}
					<input
						class="input"
						type={f.secret || f.kind === 'password' ? 'password' : f.kind === 'email' ? 'email' : f.kind === 'url' ? 'url' : 'text'}
						inputmode={f.kind === 'number' ? 'numeric' : undefined}
						autocomplete="off"
						bind:value={ch.config[f.key]}
						placeholder={isSet(f.key) ? 'Saved; leave empty to keep it' : (f.placeholder ?? '')}
					/>
				{/if}
				{#if f.help}<small>{f.help}</small>{/if}
			</label>
		{/each}

		<div class="field">
			<span>Which alerts</span>
			<div class="seg">
				<button class:on={ch.minSeverity === 'warning'} onclick={() => (ch.minSeverity = 'warning')}>Warnings and critical</button>
				<button class:on={ch.minSeverity === 'critical'} onclick={() => (ch.minSeverity = 'critical')}>Critical only</button>
			</div>
		</div>
		<label class="check"><input type="checkbox" bind:checked={ch.sendResolved} /> Also tell me when a problem is resolved</label>

		{#if test}
			<div class="alert" class:info={test.ok}><Icon name={test.ok ? 'check-circle' : 'alert'} size={14} /> {test.msg}</div>
		{/if}
		{#if error}<div class="alert"><Icon name="alert" size={14} /> {error}</div>{/if}
	{/if}

	{#snippet footer()}
		{#if type && !editing}
			<button class="btn ghost" onclick={() => pick('')}>Back</button>
		{/if}
		<span class="grow"></span>
		{#if type}
			<button class="btn" disabled={!!busy} onclick={sendTest}>
				<Icon name={busy === 'test' ? 'loader' : 'send'} size={14} spin={busy === 'test'} /> Send a test
			</button>
			<button class="btn primary" disabled={!!busy} onclick={save}>{editing ? 'Save' : 'Add'}</button>
		{:else}
			<button class="btn ghost" onclick={() => (open = false)}>Cancel</button>
		{/if}
	{/snippet}
</Dialog>

<style>
	.types {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(14rem, 1fr));
		gap: 0.6rem;
	}
	.type {
		all: unset;
		cursor: pointer;
		display: grid;
		grid-template-columns: auto 1fr;
		grid-template-rows: auto auto;
		gap: 0.15rem 0.7rem;
		padding: 0.8rem;
		border: 1px solid var(--border);
		border-radius: var(--radius);
		background: var(--surface-2);
	}
	.type:hover,
	.type:focus-visible {
		border-color: var(--accent);
	}
	.ic {
		grid-row: span 2;
		display: grid;
		place-items: center;
		width: 2.2rem;
		height: 2.2rem;
		border-radius: 9px;
		color: var(--accent);
		background: var(--accent-soft);
	}
	.tn {
		font-weight: 600;
	}
	.td {
		font-size: 0.75rem;
		color: var(--text-muted);
	}
	.help {
		display: flex;
		gap: 0.5rem;
		margin: 0 0 1rem;
		padding: 0.65rem 0.8rem;
		border-radius: var(--radius-sm);
		background: var(--accent-soft);
		font-size: 0.8125rem;
	}
	.help :global(svg) {
		margin-top: 0.1rem;
		color: var(--accent);
	}
	.check {
		font-size: 0.875rem;
		align-items: center;
	}
	.alert {
		margin-top: 0.5rem;
		align-items: center;
		font-size: 0.8125rem;
	}
	.grow {
		flex: 1;
	}
	.field small {
		font-weight: 400;
	}
</style>
