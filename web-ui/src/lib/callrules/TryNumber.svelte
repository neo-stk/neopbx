<!--
  Try a number: what a number dialled from an extension would do, with
  the same code the call engine routes calls with (POST
  /api/outbound-rules/dry-run, or /api/emergency/dry-run with emergency).
  It shows the decision, the rule that matched, and the trunks in the
  order they would be tried with the number and caller ID each would
  send, or why one is left out. The number goes without the spaces and
  dashes people write, as a keypad sends it. An emergency
  call that goes out without its caller ID gets a warning. Nothing is
  dialled.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { dryRun, emergencyDryRun, type DryRun, type OutboundRule } from '#lib/api/callrules.ts';
	import type { Device } from '#lib/api/extensions.ts';
	import { listDevices } from '#lib/api/phones.ts';
	import { destinationPage, listDestinations, type DestinationOption } from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { ltr } from '#lib/i18n/phone.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Combobox, { type ComboboxOption } from '#lib/ui/Combobox.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import { asDialled, decision, skippedKey } from './callrules.ts';

	interface Props {
		/** Only emergency numbers, through the emergency dry run */
		emergency?: boolean;
		/** The rules, to name the one that matched */
		rules?: OutboundRule[];
		/** A number to start with */
		number?: string;
	}

	let { emergency = false, rules = [], number: start = '' }: Props = $props();

	/** The extension it starts with, the first one */
	let first = $state.raw<ComboboxOption | null>(null);
	let extension = $state('');
	const option = (x: DestinationOption): ComboboxOption => ({ value: x.id, label: `${x.number} ${x.name}` });
	const PAGE = 50;
	async function extensions(q: string, offset: number, signal: AbortSignal) {
		const page = await destinationPage({ kind: 'extension', q, limit: PAGE, offset }, signal);
		return { items: page.items.map(option), total: page.total };
	}
	// The extension's phones: a phone at a site, or with a number of its
	// own, decides an emergency call's caller ID (#1859)
	let devices = $state.raw<Device[]>([]);
	let device = $state('');
	let number = $state(untrack(() => start));
	let anonymous = $state(false);
	let busy = $state(false);
	let result = $state.raw<DryRun | null>(null);
	let error = $state('');

	$effect(() => {
		const ctrl = new AbortController();
		listDestinations({ kind: 'extension', limit: 1 }, ctrl.signal).then(
			(list) => {
				if (extension || !list[0]) return;
				first = option(list[0]);
				extension = first.value;
			},
			() => undefined
		);
		return () => ctrl.abort();
	});

	$effect(() => {
		const id = extension;
		device = '';
		devices = [];
		if (!id) return;
		const ctrl = new AbortController();
		listDevices(id, ctrl.signal).then(
			(list) => (devices = list),
			() => (devices = [])
		);
		return () => ctrl.abort();
	});

	async function run(e: SubmitEvent) {
		e.preventDefault();
		if (!extension || !number.trim()) {
			error = t('callrules.try_need');
			return;
		}
		busy = true;
		error = '';
		try {
			const body = {
				extension_id: extension,
				number: asDialled(number),
				anonymous,
				...(device ? { device_id: device } : {})
			};
			result = await (emergency ? emergencyDryRun(body) : dryRun(body));
		} catch (err) {
			result = null;
			error = err instanceof Error && err.message ? err.message : t('callrules.try_failed');
		} finally {
			busy = false;
		}
	}

	const shown = $derived(result ? decision(result.kind) : null);
	const nameOf = (id: string) => rules.find((r) => r.id === id)?.name ?? '';
	const ruleName = $derived(result?.rule_id ? nameOf(result.rule_id) : '');

	// Where an emergency call's caller ID comes from (#1859)
	const SOURCE_KEYS = {
		device: 'callrules.try_source_device',
		extension: 'callrules.try_source_extension',
		site: 'callrules.try_source_site',
		department: 'callrules.try_source_department',
		server: 'callrules.try_source_server'
	} as const;
</script>

<form
	class="try"
	onsubmit={run}
	novalidate
	aria-label={emergency ? t('callrules.try_emergency_title') : t('callrules.try_title')}
>
	<div class="try-row">
		<Field label={t('callrules.try_extension')} width="host">
			{#snippet children(f)}<Combobox
					{...f}
					bind:value={extension}
					selected={first}
					load={extensions}
				/>{/snippet}
		</Field>
		{#if devices.length}
			<Field label={t('callrules.try_device')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={[
							{ value: '', label: t('callrules.try_device_any') },
							...devices.map((d) => ({ value: d.id, label: d.name }))
						]}
						bind:value={device}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('callrules.try_number')} width="medium">
			{#snippet children(f)}<Input
					{...f}
					class="try-number"
					inputmode="tel"
					placeholder={emergency ? '112' : '030 23125999'}
					bind:value={number}
				/>{/snippet}
		</Field>
		<div class="try-go">
			<Button type="submit" icon={ICONS.start} {busy}>{t('callrules.try_run')}</Button>
		</div>
	</div>
	{#if !emergency}<Checkbox label={t('callrules.try_anonymous')} bind:checked={anonymous} />{/if}
	<FormStatus message={error} tone="error" />
	{#if result && shown}
		<div class="result" aria-live="polite">
			<p class="result-head">
				<Status tone={shown.tone} label={t(shown.key)} />
				{#if result.number}<span>{t('callrules.try_goes_as', { number: ltr(result.number) })}</span>{/if}
				{#if ruleName}<span>{t('callrules.try_rule', { name: ruleName })}</span>{/if}
				{#if result.anonymous}<span>{t('callrules.try_hidden')}</span>{/if}
			</p>
			{#if result.caller_id_warning}
				<p><Status tone="warning" label={t('callrules.try_caller_id_warning')} /></p>
			{/if}
			{#if result.bridge}<p>{t('callrules.try_bridge')}</p>{/if}
			{#if result.destination}
				<p>
					{t('callrules.try_internal', { number: result.destination.number, name: result.destination.name })}
				</p>
			{/if}
			{#each result.passed_rules as passed (passed.rule_id)}
				<p class="muted">
					{t('callrules.try_rule_passed', { name: nameOf(passed.rule_id) || passed.rule_id })}
				</p>
				<ol class="trunks">
					{#each passed.trunks as tr, position (position)}
						<li class="skipped">
							<span class="trunk"
								>{tr.trunk_name ||
									tr.trunk_id ||
									t('incoming.step_hidden', { kind: t('numbers.trunk') })}</span
							>
							<span class="muted">{t(skippedKey(tr.skipped))}</span>
						</li>
					{/each}
				</ol>
			{/each}
			{#if result.trunks.length}
				<ol class="trunks">
					{#each result.trunks as tr, position (position)}
						<li class:skipped={!!tr.skipped}>
							<span class="trunk"
								>{tr.trunk_name ||
									tr.trunk_id ||
									t('incoming.step_hidden', { kind: t('numbers.trunk') })}</span
							>
							{#if tr.skipped}
								<span class="muted">{t(skippedKey(tr.skipped))}</span>
							{:else if tr.trunk_id}
								<span>{t('callrules.try_dials', { number: ltr(tr.number) })}</span>
								<span
									>{tr.bridge && result.rule_id
										? t('callrules.try_bridge_shows')
										: tr.carries_caller_id
											? t('callrules.try_caller_id', {
													number: ltr(tr.caller_id) || t('callrules.try_no_caller_id')
												})
											: t('callrules.try_caller_id_own_line')}</span
								>
							{/if}
							{#if tr.last_resort}<span class="muted">{t('callrules.try_last_resort')}</span>{/if}
							{#if tr.outgoing_off}<span class="muted">{t('callrules.try_outgoing_off')}</span>{/if}
							{#if tr.second_server === 'first'}<span class="muted">{t('callrules.try_second_first')}</span
								>{:else if tr.second_server === 'after'}<span class="muted"
									>{t('callrules.try_second_after')}</span
								>{/if}
						</li>
					{/each}
				</ol>
			{:else if result.kind === 'outbound' || result.kind === 'emergency' || result.kind === 'no_route'}
				<p class="muted">{t('callrules.try_no_trunk')}</p>
			{/if}
			{#if result.emergency && result.caller_id_source}
				<p class="muted">{t(SOURCE_KEYS[result.caller_id_source])}</p>
			{/if}
		</div>
	{/if}
</form>

<style>
	.try-row {
		display: flex;
		flex-wrap: wrap;
		align-items: end;
		gap: 0 var(--space-4);
	}
	.try-go {
		padding-block-end: var(--space-4);
	}
	.result {
		margin-block-start: var(--space-3);
		max-width: var(--measure);
	}
	.result p {
		margin: 0 0 var(--space-2);
	}
	.result-head {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-1) var(--space-3);
		align-items: center;
	}
	.trunks {
		margin: 0;
		padding-inline-start: 1.5em;
	}
	.trunks > li {
		padding: var(--space-1) 0;
	}
	.trunks > li > span + span {
		margin-inline-start: var(--space-3);
	}
	.trunk {
		font-weight: var(--strong);
	}
	.muted,
	.skipped {
		color: var(--text-muted);
	}
</style>
