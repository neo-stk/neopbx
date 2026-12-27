<!--
  The site's own line for emergency calls while its gateway can't reach the
  server (docs/sbc.md): how it is, the last test call, and with trunk.edit
  from a system role Add or Edit, Test call and Remove, each with a step-up.
  A site without a line says what its emergency calls need.
-->
<script lang="ts">
	import { removeSiteLine, type Site, type SiteEmergencyLine, type SiteLineStatus } from '#lib/api/sites.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import { LINE_KEY, LINE_TONE, lineTestKey } from '#lib/sites/sites.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts, { type Fact } from '#lib/ui/Facts.svelte';
	import Status from '#lib/ui/Status.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import LineSheet from './LineSheet.svelte';
	import LineTestDialog from './LineTestDialog.svelte';

	let {
		site,
		status,
		canEdit,
		busy,
		act,
		onsaved,
		ontested
	}: {
		site: Site;
		status: SiteLineStatus | null;
		canEdit: boolean;
		/** The page's action that runs, '' for none */
		busy: string;
		act: (name: string, run: () => Promise<string>) => Promise<void>;
		onsaved: (s: Site, message: string) => void;
		ontested: () => void;
	} = $props();

	let editing = $state(false);
	let testing = $state(false);
	const line = $derived(site.emergency_line);

	const facts = $derived.by<Fact[]>(() => {
		if (!line) return [];
		const out: Fact[] = [];
		// What the gateway last said counts only while it is there
		if (site.state === 'connected' && status) out.push({ label: t('sites.fact_state'), value: stateValue });
		out.push({ label: t('sites.col_device'), value: deviceValue });
		if (line.user) out.push({ label: t('trunks.username'), value: line.user });
		if (line.calls > 1) out.push({ label: t('lines.max_calls'), value: line.calls });
		if (status?.test) out.push({ label: t('sites.line_test_last'), value: testValue });
		return out;
	});
	const device = (l: SiteEmergencyLine) =>
		l.address.includes(':') ? `[${l.address}]:${l.port}` : `${l.address}:${l.port}`;

	async function remove() {
		const ok = await confirm({
			title: t('sites.line_remove_title'),
			message: t('sites.line_remove_confirm', { name: site.name }),
			confirmLabel: t('sites.line_remove_title'),
			danger: true
		});
		if (!ok) return;
		await act('line-remove', async () => {
			onsaved(await withStepUp(() => removeSiteLine(site.id)), t('sites.line_removed'));
			return t('sites.line_removed');
		});
	}
</script>

{#snippet stateValue()}{#if status}<Status
			tone={LINE_TONE[status.state]}
			label={t(LINE_KEY[status.state])}
		/>{/if}{/snippet}
{#snippet deviceValue()}{#if line}<span class="mono" dir="ltr">{device(line)}</span>{/if}{/snippet}
{#snippet testValue()}{#if status?.test}{t(lineTestKey(status.test), {
			number: phoneText(status.test.number),
			status: status.test.status
		})}
		{#if status.test.outcome}<span class="sub"><Time value={status.test.at} /></span>{/if}{/if}{/snippet}

<section class="section" aria-labelledby="site-line-title">
	<div class="section-head">
		<h2 id="site-line-title">{t('sites.line_title')}</h2>
		{#if canEdit}
			<div class="actions">
				{#if line}
					<Button
						class="test-line"
						size="sm"
						disabled={site.state !== 'connected' || status?.test?.outcome === ''}
						onclick={() => (testing = true)}>{t('sites.line_test')}</Button
					>
					<Button class="edit-line" size="sm" onclick={() => (editing = true)}>{t('extensions.edit')}</Button>
					<Button class="remove-line" size="sm" busy={busy === 'line-remove'} onclick={() => void remove()}
						>{t('settings_ui.remove')}</Button
					>
				{:else}
					<Button class="add-line" size="sm" onclick={() => (editing = true)}>{t('sites.line_add')}</Button>
				{/if}
			</div>
		{/if}
	</div>
	{#if line}
		<Facts items={facts} label={t('sites.line_title')} />
	{:else}
		<p class="none">{t('sites.line_none')}</p>
	{/if}
</section>

{#if editing}
	<LineSheet
		{site}
		onclose={() => (editing = false)}
		onsaved={(s) => {
			editing = false;
			onsaved(s, t('sites.line_saved'));
		}}
	/>
{/if}
{#if testing}
	<LineTestDialog id={site.id} onclose={() => (testing = false)} {ontested} />
{/if}

<style>
	.section-head,
	.actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.section-head {
		justify-content: space-between;
	}
	.none {
		margin: 0;
		max-width: var(--measure);
	}
	.mono {
		font-family: var(--mono);
	}
	.sub {
		margin-inline-start: var(--space-2);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
