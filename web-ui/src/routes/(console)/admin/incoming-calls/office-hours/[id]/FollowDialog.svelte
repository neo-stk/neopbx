<!--
  Send a number or an inbound rule by these office hours: while they are
  open its calls go where they go anyway; while closed, on a break or on a
  holiday, to the destinations chosen here. Numbers need number.edit,
  rules route.edit; the server checks both.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { allExtensions, allMenus, type Extension, type IVRMenu } from '#lib/api/ivr.ts';
	import {
		listInboundRules,
		setDIDHours,
		setInboundRuleHours,
		type DID,
		type InboundRule,
		type Schedule
	} from '#lib/api/schedules.ts';
	import { allDIDs, listVoicemailTargets, type DestinationOption } from '#lib/api/trunks.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import HoursRouting from '#lib/ivr/HoursRouting.svelte';
	import { destOf, destValue, targets } from '#lib/ivr/menu.ts';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Dialog from '#lib/ui/Dialog.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Select from '#lib/ui/Select.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';

	let { schedule, onclose, onsaved }: { schedule: Schedule; onclose: () => void; onsaved: () => void } =
		$props();

	let dids = $state.raw<DID[]>([]);
	let rules = $state.raw<InboundRule[]>([]);
	let extensions = $state.raw<Extension[]>([]);
	let menus = $state.raw<IVRMenu[]>([]);
	let boxes = $state.raw<DestinationOption[]>([]);
	/** Numbers also name the inbound rules; only who may change them can pick one */
	const pickNumbers = canWrite('number.edit');
	let loading = $state(true);
	let record = $state('');
	let closed = $state('');
	let breakTo = $state('');
	let holiday = $state('');
	let busy = $state(false);
	let error = $state('');
	let tried = $state(false);
	let scheduleId = $state(untrack(() => schedule.id));

	$effect(() => {
		const ctrl = new AbortController();
		Promise.all([
			can('number.view') ? allDIDs(ctrl.signal).then((list) => (dids = list)) : null,
			canWrite('route.edit') ? listInboundRules(ctrl.signal).then((list) => (rules = list)) : null,
			allExtensions(ctrl.signal).then((x) => (extensions = x)),
			allMenus(ctrl.signal)
				.then((m) => (menus = m))
				.catch(() => (menus = [])),
			listVoicemailTargets(ctrl.signal)
				.then((b) => (boxes = b))
				.catch(() => (boxes = []))
		]).then(
			() => (loading = false),
			(err) => {
				loading = false;
				error = failureText(err, t('officehours.follow_load_failed')) ?? '';
			}
		);
		return () => ctrl.abort();
	});

	const options = $derived([
		{
			value: '',
			label: loading ? t('officehours.follow_loading') : t('officehours.follow_choose'),
			disabled: true
		},
		...(pickNumbers ? dids : []).map((d) => {
			const formatted = phoneText(d.number);
			return {
				value: `did:${d.id}`,
				label: t('officehours.follow_did', { number: formatted, name: d.name || formatted })
			};
		}),
		...rules.map((r) => {
			const num = dids.find((d) => d.id === r.did_id)?.number;
			return {
				value: `rule:${r.id}`,
				label: t('officehours.follow_rule', {
					name: r.name || r.caller_pattern,
					number: num ? phoneText(num) : r.did_id
				})
			};
		})
	]);

	// A record that follows office hours already shows its destinations.
	$effect(() => {
		const [kind, rid] = record.split(':');
		const x = kind === 'did' ? dids.find((d) => d.id === rid) : rules.find((r) => r.id === rid);
		if (!x) return;
		closed = x.schedule_id ? destValue(x.closed_destination) : '';
		breakTo = x.schedule_id ? destValue(x.break_destination) : '';
		holiday = x.schedule_id ? destValue(x.holiday_destination) : '';
	});

	const places = $derived(targets(extensions, menus, boxes));

	async function save() {
		tried = true;
		if (!record || !closed) return;
		busy = true;
		error = '';
		const body = {
			schedule_id: schedule.id,
			closed_destination: destOf(closed),
			break_destination: destOf(breakTo),
			holiday_destination: destOf(holiday)
		};
		try {
			const [kind, rid = ''] = record.split(':');
			if (kind === 'did') await setDIDHours(rid, body);
			else await setInboundRuleHours(rid, body);
			toast.success(t('officehours.follow_done', { name: schedule.name }));
			onsaved();
			onclose();
		} catch (err) {
			error = failureText(err, t('officehours.action_failed')) ?? '';
		} finally {
			busy = false;
		}
	}
</script>

<Dialog
	class="follow-dialog"
	title={t('officehours.follow_title')}
	message={t('officehours.follow_text')}
	size="large"
	beforeclose={() => !busy}
	{onclose}
>
	<Field
		label={t('officehours.follow_record')}
		required
		error={tried && !record ? t('officehours.follow_record_required') : undefined}
		width="host"
	>
		{#snippet children(f)}<Select {...f} class="follow-record" {options} bind:value={record} />{/snippet}
	</Field>
	<HoursRouting
		bind:schedule={scheduleId}
		bind:closed
		bind:breakTo
		bind:holiday
		schedules={[schedule]}
		targets={places}
		fixedSchedule
		closedRequired
		closedError={tried && !closed ? t('officehours.follow_closed_required') : undefined}
	/>
	<FormStatus message={error} tone="error" />
	{#snippet footer()}
		<Button onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" class="follow-save" {busy} onclick={() => void save()}
			>{t('officehours.follow_save')}</Button
		>
	{/snippet}
</Dialog>
