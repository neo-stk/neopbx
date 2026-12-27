<!--
  The call forwards of an extension: a number for all calls, for the ones
  nobody answers and for the ones while it is busy. Each is switched on
  and off on its own, here or by dial code, and holds in every status.
-->
<script lang="ts">
	import {
		FORWARD_CASES,
		setCallForward,
		updateForwarding,
		type FeatureCode,
		type ForwardCase,
		type Forwarding
	} from '#lib/api/forwarding.ts';
	import { formatPhone } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import LinesThatCannotHide from '#lib/callrules/LinesThatCannotHide.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { ACTIVE_KEY, CASE_KEY } from './forwarding.ts';

	interface Props {
		forwarding: Forwarding;
		codes: readonly FeatureCode[];
		writable: boolean;
		onchanged: (f: Forwarding) => void;
	}

	let { forwarding, codes, writable, onchanged }: Props = $props();

	const uid = $props.id();
	let typed = $state<Partial<Record<ForwardCase, string>>>({});
	let errors = $state<Partial<Record<ForwardCase, string>>>({});
	let busy = $state<ForwardCase | null>(null);
	let done = $state('');
	let shownError = $state('');
	let outsideError = $state('');

	const code = (feature: string) => codes.find((c) => c.feature === feature && c.enabled)?.code ?? '';
	function codeHint(c: ForwardCase): string | undefined {
		const on = code(`forward.${c}`);
		const off = code(`forward.${c}_off`);
		return on && off ? t('forwarding.calls_codes', { on, off }) : undefined;
	}
	const shown = (c: ForwardCase) => typed[c] ?? formatPhone(forwarding.forwards[c].number);

	async function save(c: ForwardCase, enabled: boolean) {
		if (busy) return;
		if (enabled && typed[c] !== undefined && !typed[c]?.trim()) {
			errors = { ...errors, [c]: t('api_errors.forward_number_missing') };
			return;
		}
		busy = c;
		done = '';
		errors = { ...errors, [c]: '' };
		try {
			const number = typed[c]?.trim();
			const f = await setCallForward(forwarding.extension_id, c, {
				enabled,
				...(enabled && number ? { number } : {})
			});
			typed = { ...typed, [c]: undefined };
			done = enabled
				? t(ACTIVE_KEY[c], { number: formatPhone(f.forwards[c].number) })
				: t('forwarding.turned_off');
			onchanged(f);
		} catch (err) {
			errors = {
				...errors,
				[c]: err instanceof Error && err.message ? err.message : t('forwarding.action_failed')
			};
		} finally {
			busy = null;
		}
	}

	/** Saved at once, like the switches above, on the version the page has */
	async function chooseShown(select: HTMLSelectElement) {
		done = shownError = outsideError = '';
		try {
			const forwarded_caller = select.value as Forwarding['forwarded_caller'];
			onchanged(await updateForwarding(forwarding.extension_id, { forwarded_caller }, forwarding.updated_at));
			done = t('forwarding.saved');
		} catch (err) {
			select.value = forwarding.forwarded_caller;
			shownError = err instanceof Error && err.message ? err.message : t('forwarding.action_failed');
		}
	}

	/** Off ends the forwards the phone set, which the answer shows */
	async function chooseOutside(select: HTMLSelectElement) {
		done = shownError = outsideError = '';
		try {
			const phone_forwards_outside = select.value as 'server' | 'on' | 'off';
			onchanged(
				await updateForwarding(forwarding.extension_id, { phone_forwards_outside }, forwarding.updated_at)
			);
			done = t('forwarding.saved');
		} catch (err) {
			select.value = forwarding.phone_forwards_outside ?? 'server';
			outsideError = err instanceof Error && err.message ? err.message : t('forwarding.action_failed');
		}
	}
</script>

<section class="section" aria-labelledby="{uid}-title">
	<h2 id="{uid}-title">{t('forwarding.calls_title')}</h2>
	<p class="note">{t('forwarding.calls_note')}</p>
	{#each FORWARD_CASES as c (c)}
		{@const f = forwarding.forwards[c]}
		<form class="case" data-case={c} onsubmit={(e) => (e.preventDefault(), void save(c, true))} novalidate>
			{#if writable}
				<Field label={t(CASE_KEY[c])} hint={codeHint(c)} error={errors[c]} width="medium">
					{#snippet children(field)}<Input
							{...field}
							type="tel"
							autocomplete="off"
							value={shown(c)}
							oninput={(e: Event) => (typed = { ...typed, [c]: (e.currentTarget as HTMLInputElement).value })}
						/>{/snippet}
				</Field>
			{:else}
				<strong>{t(CASE_KEY[c])}</strong>
			{/if}
			<div class="state">
				<Status
					tone={f.enabled ? 'ok' : 'neutral'}
					label={f.enabled ? t(ACTIVE_KEY[c], { number: formatPhone(f.number) }) : t('dialcodes.off')}
				/>
				{#if writable && (!f.enabled || typed[c] !== undefined)}
					<Button type="submit" busy={busy === c}
						>{f.enabled ? t('forwarding.save') : t('forwarding.turn_on')}</Button
					>
				{/if}
				{#if writable && f.enabled}
					<Button busy={busy === c} onclick={() => void save(c, false)}>{t('forwarding.turn_off')}</Button>
				{/if}
			</div>
		</form>
	{/each}
	{#if forwarding.phone_forwards_outside}
		<Field
			label={t('forwarding.phone_outside')}
			hint={t('forwarding.phone_outside_hint')}
			error={outsideError}
			width="host"
		>
			{#snippet children(field)}<Select
					{...field}
					disabled={!writable}
					options={[
						{
							value: 'server',
							label: t(
								forwarding.phones_forward_outside
									? 'forwarding.phone_outside_server_on'
									: 'forwarding.phone_outside_server_off'
							)
						},
						{ value: 'on', label: t('supervisor.tone_on') },
						{ value: 'off', label: t('supervisor.tone_off') }
					]}
					value={forwarding.phone_forwards_outside}
					onchange={(e) => void chooseOutside(e.currentTarget)}
				/>{/snippet}
		</Field>
	{/if}
	<Field label={t('extensions.forwarded_caller')} error={shownError} width="host">
		{#snippet children(field)}<Select
				{...field}
				disabled={!writable}
				options={[
					{ value: 'server', label: t('extensions.forwarded_server') },
					{ value: 'own', label: t('extensions.forwarded_own') },
					{ value: 'caller', label: t('extensions.forwarded_caller_number') }
				]}
				value={forwarding.forwarded_caller}
				onchange={(e) => void chooseShown(e.currentTarget)}
			/>{/snippet}
	</Field>
	{#if forwarding.lines_with_own_number?.length}
		<LinesThatCannotHide lines={forwarding.lines_with_own_number} text="extensions.lines_own_number" />
	{/if}
	<FormStatus message={done} tone="ok" />
</section>

<style>
	h2 {
		margin: 0 0 var(--space-2);
		font-size: var(--text-md);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		max-width: var(--measure);
	}
	.case {
		display: flex;
		flex-direction: column;
		gap: var(--space-2);
		max-width: var(--measure);
		margin-block-end: var(--space-4);
	}
	.case > :global(:first-child) {
		margin-block-end: 0;
	}
	.state {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-3);
	}
</style>
