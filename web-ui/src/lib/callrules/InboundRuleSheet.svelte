<!--
  Add or change an inbound rule (route.edit): for calls to one DID, a
  caller pattern (anonymous, *, or digits with a * at the start or the
  end) and where those calls go. Rules of a DID are tried by position;
  a call no rule takes goes to the DID's own destination. Office hours
  per rule come with the office hours feature.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { createInboundRule, updateInboundRule, type InboundRule } from '#lib/api/callrules.ts';
	import type { DID, Destination } from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import DestinationPicker from './DestinationPicker.svelte';
	import { patternOk } from './callrules.ts';

	interface Props {
		rule: InboundRule | null;
		dids: DID[];
		/** The DID a new rule is for, when the list shows one */
		didId?: string;
		onclose: () => void;
		onsaved: () => void;
	}

	let { rule, dids, didId = '', onclose, onsaved }: Props = $props();
	const adding = untrack(() => rule === null);

	interface Values {
		did_id: string;
		name: string;
		caller_pattern: string;
		position: string;
		destination: Destination | null;
	}

	const form = createForm<Values>({
		initial: untrack(() => ({
			did_id: rule?.did_id ?? (didId || dids[0]?.id || ''),
			name: rule?.name ?? '',
			caller_pattern: rule?.caller_pattern ?? '',
			position: rule ? String(rule.position) : '',
			destination: rule?.destination ?? null
		})),
		validate: (v) => {
			const pos = Number(v.position || 0);
			return {
				did_id: v.did_id ? undefined : t('callrules.did_required'),
				caller_pattern: patternOk(v.caller_pattern) ? undefined : t('callrules.pattern_invalid'),
				position:
					Number.isInteger(pos) && pos >= 0 && pos <= 10000 ? undefined : t('callrules.position_invalid'),
				destination: v.destination ? undefined : t('callrules.destination_required')
			};
		},
		submit: async (v) => {
			if (!v.destination) return;
			const body = {
				did_id: v.did_id,
				name: v.name.trim(),
				caller_pattern: v.caller_pattern.trim(),
				position: Number(v.position || 0),
				destination: v.destination
			};
			if (rule) await updateInboundRule(rule.id, body);
			else await createInboundRule(body);
			toast.success(
				t(adding ? 'callrules.inbound_added' : 'callrules.inbound_saved', { pattern: body.caller_pattern })
			);
			onsaved();
			onclose();
		}
	});
</script>

<Sheet
	class="inbound-rule-sheet"
	title={adding ? t('callrules.add_inbound_title') : t('callrules.edit_inbound_title')}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<Field label={t('callrules.did')} error={form.errors.did_id} required width="host">
			{#snippet children(f)}<Select
					{...f}
					options={dids.map((d) => ({
						value: d.id,
						label: d.name ? `${phoneText(d.number)} ${d.name}` : phoneText(d.number)
					}))}
					bind:value={form.values.did_id}
				/>{/snippet}
		</Field>
		<Field
			label={t('callrules.caller_pattern')}
			hint={t('callrules.caller_pattern_hint')}
			error={form.errors.caller_pattern}
			required
			width="medium"
		>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					placeholder="+4940*"
					bind:value={form.values.caller_pattern}
				/>{/snippet}
		</Field>
		<Field label={t('callrules.destination')} error={form.errors.destination} required>
			{#snippet children(f)}<DestinationPicker {...f} bind:value={form.values.destination} />{/snippet}
		</Field>
		<Field label={t('callrules.rule_name')} hint={t('callrules.inbound_name_hint')}>
			{#snippet children(f)}<Input {...f} bind:value={form.values.name} />{/snippet}
		</Field>
		<Field
			label={t('callrules.position')}
			hint={t('callrules.position_hint')}
			error={form.errors.position}
			width="short"
		>
			{#snippet children(f)}<Input {...f} inputmode="numeric" bind:value={form.values.position} />{/snippet}
		</Field>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{adding ? t('callrules.add_inbound') : t('callrules.save')}</Button
		>
	{/snippet}
</Sheet>
