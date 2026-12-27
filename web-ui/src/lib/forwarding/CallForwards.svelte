<!--
  The call forwards of an extension: a number for all calls, for the ones
  nobody answers and for the ones while it is busy. Each is switched on
  and off on its own, here or by dial code, and holds in every status.
-->
<script lang="ts">
	import {
		FORWARD_CASES,
		setCallForward,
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
