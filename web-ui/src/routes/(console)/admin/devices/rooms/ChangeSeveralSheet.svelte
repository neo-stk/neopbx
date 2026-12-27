<!--
  Change the selected extensions at once (extension.edit,
  POST /api/extensions/bulk/update): the department, on or off, outside
  calls, showing the number, the ring time, where one status forwards calls
  and the voicemail greeting. A field left at No change stays as each
  extension has it. All or nothing: when one cannot take the
  change, the server names it and none is changed.
-->
<script lang="ts">
	import type { Department } from '#lib/api/departments.ts';
	import { OUTBOUND_CALLS, type OutboundCalls, type ShowNumber } from '#lib/api/extensions.ts';
	import { STATUSES, getStatusNames, type StatusNames, type StatusValue } from '#lib/api/forwarding.ts';
	import { untrack } from 'svelte';
	import { updateExtensions, type ExtensionsChange } from '#lib/api/imports.ts';
	import { allItems } from '#lib/api/pages.ts';
	import { listDestinations, type DestinationOption } from '#lib/api/trunks.ts';
	import { listBoxes, type Box } from '#lib/api/voicemail.ts';
	import { OUTBOUND_KEY } from '#lib/extensions/labels.ts';
	import {
		CONDITIONS,
		statusLabel,
		targetIncomplete,
		targetOf,
		type Condition,
		type TargetForm
	} from '#lib/forwarding/forwarding.ts';
	import TargetPicker from '#lib/forwarding/TargetPicker.svelte';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Field from '#lib/ui/Field.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import type { RecordingTranscripts } from '#lib/api/speech.ts';
	import { StepUpCancelled, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	interface Props {
		ids: string[];
		departments: readonly Department[];
		onclose: () => void;
		onsaved: () => void;
	}

	let { ids, departments, onclose, onsaved }: Props = $props();

	/** The greeting select's value for the standard greeting; other values are extension ids */
	const STANDARD = 'standard';
	const CONDITION_KEY: Record<Condition, string> = {
		no_answer: 'forwarding.when_no_answer',
		busy: 'forwarding.when_busy',
		unregistered: 'forwarding.when_unregistered'
	};
	const keepRule = (): TargetForm => ({ kind: 'keep', extension: '', number: '' });

	const canGreet = can('voicemail.edit');
	let names = $state.raw<StatusNames>({ custom_1: '', custom_2: '' });
	/** The numbers of the phone system a rule may name */
	let places = $state.raw<DestinationOption[]>([]);
	const extensions = $derived(places.filter((x) => x.kind === 'extension'));
	let greeted = $state.raw<Box[]>([]);
	$effect(() => {
		untrack(() => {
			getStatusNames().then(
				(n) => (names = n),
				() => undefined
			);
			listDestinations({}).then(
				(list) => (places = list),
				() => undefined
			);
			if (canGreet)
				allItems((limit, offset) => listBoxes({ kind: 'extension', limit, offset })).then(
					(list) => (greeted = list.filter((b) => b.extension_id && b.greetings.includes('unavailable'))),
					() => undefined
				);
		});
	});

	/** The rules a change names: those not left at No change, the same for every caller */
	function rulesOf(v: Record<Condition, TargetForm>) {
		return Object.fromEntries(
			CONDITIONS.filter((c) => v[c].kind !== 'keep').map((c) => {
				// Voicemail is each extension's own mailbox
				const to = v[c].kind === 'voicemail' ? { kind: 'voicemail', id: '' } : targetOf(v[c]);
				return [c, { internal: to, external: to }];
			})
		);
	}

	const form = createForm({
		initial: {
			department_id: '',
			enabled: '',
			outbound_calls: '',
			show_number: '',
			hide_in_phonebook: '',
			recording_mail: '',
			recording_transcripts: '',
			voicemail_transcripts: '',
			ring_seconds: '',
			status: '',
			no_answer: keepRule(),
			busy: keepRule(),
			unregistered: keepRule(),
			greeting: ''
		},
		validate: (v) => {
			const ring = v.ring_seconds.trim();
			const wrong = (c: Condition) =>
				v.status && v[c].kind !== 'voicemail' && targetIncomplete(v[c])
					? t('forwarding.target_missing')
					: undefined;
			return {
				no_answer: wrong('no_answer'),
				busy: wrong('busy'),
				unregistered: wrong('unregistered'),
				ring_seconds:
					!ring || (/^\d+$/.test(ring) && Number(ring) <= 600) ? undefined : t('extensions.ring_invalid')
			};
		},
		submit: async (v) => {
			const change: ExtensionsChange = {};
			if (v.department_id) change.department_id = v.department_id;
			if (v.enabled) change.enabled = v.enabled === 'on';
			if (v.outbound_calls) change.outbound_calls = v.outbound_calls as OutboundCalls;
			if (v.show_number) change.show_number = v.show_number as ShowNumber;
			if (v.hide_in_phonebook) change.hide_in_phonebook = v.hide_in_phonebook === 'yes';
			if (v.recording_mail) change.recording_mail = v.recording_mail === 'yes';
			if (v.recording_transcripts)
				change.recording_transcripts = v.recording_transcripts as RecordingTranscripts;
			if (v.voicemail_transcripts)
				change.voicemail_transcripts = v.voicemail_transcripts as RecordingTranscripts;
			if (v.ring_seconds.trim()) change.ring_seconds = Number(v.ring_seconds);
			const forward = rulesOf(v);
			if (v.status && Object.keys(forward).length > 0)
				change.forwarding = { status: v.status as StatusValue, forward };
			if (v.greeting)
				change.greeting = {
					kind: 'unavailable',
					from_extension_id: v.greeting === STANDARD ? '' : v.greeting
				};
			let done;
			try {
				done = await withStepUp(() => updateExtensions(ids, change));
			} catch (err) {
				if (err instanceof StepUpCancelled) return;
				throw err;
			}
			toast.success(tn('extensions.changed_one', 'extensions.changed_other', done.changed));
			onsaved();
			onclose();
		}
	});

	const keep = $derived({ value: '', label: t('imports.no_change') });
	const touched = $derived.by(() => {
		const { status, no_answer, busy, unregistered, ...fields } = form.values;
		return (
			Object.values(fields).some((x) => x.trim() !== '') ||
			(status !== '' && [no_answer, busy, unregistered].some((r) => r.kind !== 'keep'))
		);
	});
</script>

<Sheet
	class="change-several-sheet"
	title={tn('extensions.change_title_one', 'extensions.change_title_other', ids.length)}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if departments.length > 1}
			<Field label={t('extensions.department')}>
				{#snippet children(f)}<Select
						{...f}
						options={[keep, ...departments.map((d) => ({ value: d.id, label: d.name }))]}
						bind:value={form.values.department_id}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('extensions.filter_status')}>
			{#snippet children(f)}<Select
					{...f}
					options={[
						keep,
						{ value: 'on', label: t('extensions.status_on') },
						{ value: 'off', label: t('extensions.status_off') }
					]}
					bind:value={form.values.enabled}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.outbound')} hint={t('extensions.outbound_hint')}>
			{#snippet children(f)}<Select
					{...f}
					options={[keep, ...OUTBOUND_CALLS.map((o) => ({ value: o, label: t(OUTBOUND_KEY[o]) }))]}
					bind:value={form.values.outbound_calls}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.show_number')}>
			{#snippet children(f)}<Select
					{...f}
					options={[
						keep,
						{ value: 'department', label: t('extensions.show_number_department') },
						{ value: 'always', label: t('extensions.show_number_always') },
						{ value: 'never', label: t('extensions.show_number_never') }
					]}
					bind:value={form.values.show_number}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.hide_in_phonebook')}>
			{#snippet children(f)}<Select
					{...f}
					options={[keep, { value: 'yes', label: t('phones.yes') }, { value: 'no', label: t('phones.no') }]}
					bind:value={form.values.hide_in_phonebook}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.recording_mail')} hint={t('extensions.recording_mail_hint')}>
			{#snippet children(f)}<Select
					{...f}
					options={[keep, { value: 'yes', label: t('phones.yes') }, { value: 'no', label: t('phones.no') }]}
					bind:value={form.values.recording_mail}
				/>{/snippet}
		</Field>
		<Field label={t('speech.recording_transcripts')}>
			{#snippet children(f)}<Select
					{...f}
					options={[
						keep,
						{ value: 'server', label: t('speech.transcripts_server') },
						...(canWrite('server.config') ? [{ value: 'on', label: t('common.on') }] : []),
						{ value: 'off', label: t('common.off') }
					]}
					bind:value={form.values.recording_transcripts}
				/>{/snippet}
		</Field>
		<Field label={t('speech.voicemail_transcripts')}>
			{#snippet children(f)}<Select
					{...f}
					options={[
						keep,
						{ value: 'server', label: t('speech.transcripts_server') },
						...(canWrite('server.config') ? [{ value: 'on', label: t('common.on') }] : []),
						{ value: 'off', label: t('common.off') }
					]}
					bind:value={form.values.voicemail_transcripts}
				/>{/snippet}
		</Field>
		<Field
			label={t('extensions.ring_seconds')}
			hint={t('extensions.ring_seconds_hint')}
			error={form.errors.ring_seconds}
		>
			{#snippet children(f)}<Input
					{...f}
					inputmode="numeric"
					placeholder={t('imports.no_change')}
					bind:value={form.values.ring_seconds}
				/>{/snippet}
		</Field>
		<Field label={t('extensions.change_forwarding')}>
			{#snippet children(f)}<Select
					{...f}
					options={[keep, ...STATUSES.map((s) => ({ value: s, label: statusLabel(s, names, t) }))]}
					bind:value={form.values.status}
				/>{/snippet}
		</Field>
		{#if form.values.status}
			<div class="forward-rules">
				{#each CONDITIONS as c (c)}
					<TargetPicker
						label={t(CONDITION_KEY[c])}
						keep={t('imports.no_change')}
						{extensions}
						{places}
						selfId=""
						error={form.errors[c]}
						bind:value={form.values[c]}
					/>
				{/each}
			</div>
		{/if}
		{#if canGreet}
			<Field label={t('extensions.change_greeting')}>
				{#snippet children(f)}<Select
						{...f}
						options={[
							keep,
							{ value: STANDARD, label: t('voicemail.greeting_default') },
							...greeted.map((b) => ({
								value: b.extension_id ?? '',
								label: t('extensions.change_greeting_of', { number: b.number, name: b.name })
							}))
						]}
						bind:value={form.values.greeting}
					/>{/snippet}
			</Field>
		{/if}
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy} disabled={!touched}
			>{t('imports.change')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.forward-rules {
		display: grid;
		gap: var(--space-4);
		margin-block-end: var(--space-4);
	}
</style>
