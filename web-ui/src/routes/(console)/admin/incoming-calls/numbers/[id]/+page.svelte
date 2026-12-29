<!--
  One number from outside (/admin/incoming-calls/numbers/<id>, number.view):
  what happens when someone calls it, changed in place.

  - At the top the path as readable lines, the saved one
    (GET /api/incoming-paths/{id}) or, while something is changed, a
    preview of the changes (POST .../preview), which saves nothing.
  - 1 Schedule: the office hours the number follows (officehours.view
    lists them), with a link to change them.
  - 2 During office hours: where calls go. A menu's keys are changed here
    (ivr.edit) when the person sees the menu.
  - 3 If nobody answers: the menu's wait and where a caller who presses no
    key goes, the ring group's ring time and no-answer destination
    (ringgroup.edit), the queue's maximum wait and timeout destination
    (queue.edit); for a person it says what their forwarding does and links
    to it.
  - 4 Outside office hours, and during breaks and on holidays when they
    differ.

  Under the heading Fax, apart from the path and its Save, "Takes faxes"
  is one switch that acts at once
  (PUT/DELETE /api/fax/detection/{did}, number.edit): the server picks the
  box, the line under it names the box and Change picks another one. When
  the line's last calls never reached the number, one line says so.

  Save path saves each part through its own route: the number
  (PATCH /api/dids/{id}, number.edit), the menu, ring group or queue. The
  server checks every permission again. Number settings (number, line,
  department, name) and Delete keep what the old Numbers list offered.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listExceptions } from '#lib/api/forwarding.ts';
	import {
		getIncomingPath,
		previewIncomingPath,
		type IncomingPath,
		type IncomingPreview
	} from '#lib/api/incoming.ts';
	import { getMenu, updateMenu, type IVROption } from '#lib/api/ivr.ts';
	import { getQueue, updateQueue } from '#lib/api/queues.ts';
	import { getRingGroup, updateRingGroup } from '#lib/api/ringgroups.ts';
	import { allSchedules, type Destination, type Schedule } from '#lib/api/schedules.ts';
	import {
		deleteDID,
		getDID,
		listDestinations,
		listTrunks,
		updateDID,
		type DestinationOption,
		type DID,
		type Trunk
	} from '#lib/api/trunks.ts';
	import DestinationPicker from '#lib/callrules/DestinationPicker.svelte';
	import { allBoxes, listDetection, removeDetection, setDetection, type DIDFax } from '#lib/api/fax.ts';
	import FaxSwitch from '#lib/fax/FaxSwitch.svelte';
	import { numberNote, type Line } from '#lib/fax/listen.ts';
	import { formatWeekday } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import PathLine from '#lib/incoming/PathLine.svelte';
	import { relevantEvent } from '#lib/incoming/live.ts';
	import { editHref, nextText, optionText } from '#lib/incoming/path.ts';
	import { link } from '#lib/nav.ts';
	import { weekSummary } from '#lib/officehours/hours.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { onConsoleEvents } from '#lib/shell/live-events.svelte.ts';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import Button from '#lib/ui/Button.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Input from '#lib/ui/Input.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { changedFields, keepEdits, saveOnTop } from '#lib/util/edits.ts';
	import DIDSheet from '../../DIDSheet.svelte';

	const allowed = can('number.view');
	const canNumber = canWrite('number.edit');
	const canMenu = canWrite('ivr.edit');
	const canGroup = canWrite('ringgroup.edit');
	const canQueue = canWrite('queue.edit');
	const id = $derived(page.params.id ?? '');

	interface MenuPart {
		id: string;
		options: IVROption[];
		timeout_seconds: number;
		timeout_destination: Destination | null;
	}
	interface GroupPart {
		id: string;
		ring_seconds: number;
		no_answer_destination: Destination | null;
	}
	interface QueuePart {
		id: string;
		max_wait_seconds: number;
		timeout_destination: Destination | null;
	}
	/** What the number itself holds of the path */
	interface NumberPart {
		schedule_id: string;
		destination: Destination | null;
		closed: Destination | null;
		break: Destination | null;
		holiday: Destination | null;
	}
	interface Values extends NumberPart {
		menu: MenuPart | null;
		group: GroupPart | null;
		queue: QueuePart | null;
	}

	const same = (a: unknown, b: unknown) => JSON.stringify(a) === JSON.stringify(b);
	const numberPart = (d: DID): NumberPart => ({
		schedule_id: d.schedule_id,
		destination: d.destination,
		closed: d.closed_destination,
		break: d.break_destination,
		holiday: d.holiday_destination
	});
	const numberFields = (v: NumberPart) => ({
		destination: v.destination,
		schedule_id: v.schedule_id,
		closed_destination: v.schedule_id ? v.closed : null,
		break_destination: v.schedule_id ? v.break : null,
		holiday_destination: v.schedule_id ? v.holiday : null
	});

	let did = $state.raw<DID | null>(null);
	let path = $state.raw<IncomingPath | null>(null);
	let preview = $state.raw<IncomingPath | null>(null);
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let menuScheduleId = $state('');
	let forwardingExceptions = $state(0);
	/** The box the number's fax machines go to, null when it takes no faxes */
	let fax = $state.raw<DIDFax | null>(null);
	/** What the line's last calls say about the switch, when it is on */
	let faxNote = $state.raw<Line | null>(null);
	/** What is saved, to send only the parts that changed */
	let saved: Values | null = null;

	const form = createForm<Values>({
		initial: {
			schedule_id: '',
			destination: null,
			closed: null,
			break: null,
			holiday: null,
			menu: null,
			group: null,
			queue: null
		},
		submit: async (v) => {
			if (!did || !saved) return;
			const base = saved;
			const { menu: _menu, group: _group, queue: _queue, ...mine } = v;
			let numberSaved = false;
			if (canNumber && !same(numberFields(mine), numberFields(base))) {
				const result = await saveOnTop({
					record: did,
					mine,
					valuesOf: numberPart,
					send: (part, d) =>
						updateDID(d.id, changedFields(numberFields(part), numberFields(numberPart(d))), d.updated_at),
					read: () => getDID(id)
				});
				if ('fresh' in result) {
					await load();
					keepOnPage(v, base);
					throw new FormError(t('errors.changed_meanwhile'));
				}
				did = result.saved;
				saved = { ...base, ...numberPart(did) };
				numberSaved = true;
			}
			const known = parts.get(key(v.destination));
			try {
				if (canMenu && v.menu && !same(v.menu, known?.menu)) {
					const m = await updateMenu(v.menu.id, {
						options: v.menu.options,
						timeout_seconds: v.menu.timeout_seconds,
						timeout_destination: v.menu.timeout_destination
					});
					const nextMenuSchedule =
						m.schedule_id && (m.closed_destination || m.break_destination || m.holiday_destination)
							? m.schedule_id
							: '';
					parts.set(key(v.destination), { menu: menuPart(m), menuScheduleId: nextMenuSchedule });
					menuScheduleId = nextMenuSchedule;
				}
				if (canGroup && v.group && !same(v.group, known?.group)) {
					const g = await updateRingGroup(v.group.id, {
						ring_seconds: v.group.ring_seconds,
						no_answer_destination: v.group.no_answer_destination
					});
					parts.set(key(v.destination), {
						group: { id: g.id, ring_seconds: g.ring_seconds, no_answer_destination: g.no_answer_destination }
					});
				}
				if (canQueue && v.queue && !same(v.queue, known?.queue)) {
					const q = await updateQueue(v.queue.id, {
						max_wait_seconds: v.queue.max_wait_seconds,
						timeout_destination: v.queue.timeout_destination
					});
					parts.set(key(v.destination), {
						queue: {
							id: q.id,
							max_wait_seconds: q.max_wait_seconds,
							timeout_destination: q.timeout_destination
						}
					});
				}
			} catch (err) {
				if (!numberSaved) throw err;
				const currentSaved: Values = {
					...saved,
					menu: known?.menu ?? null,
					group: known?.group ?? null,
					queue: known?.queue ?? null
				};
				saved = currentSaved;
				path = await getIncomingPath(did.id).catch(() => path);
				form.reset(currentSaved);
				form.values = $state.snapshot(v) as Values;
				const reason = err instanceof Error && err.message ? err.message : t('numbers.action_failed');
				throw new FormError(t('incoming.saved_part_failed', { error: reason }));
			}
			toast.success(t('incoming.saved_done', { number: phoneText(did.number) }));
			if (numberSaved && !same(numberFields(numberPart(did)), numberFields(mine))) {
				// Somebody else changed another part of the path meanwhile: the page shows it
				await load();
				return saved ?? undefined;
			}
			saved = $state.snapshot(v) as Values;
			preview = null;
			path = await getIncomingPath(did.id);
		},
		savedMessage: t('incoming.saved')
	});

	const key = (d: Destination | null) => (d ? `${d.kind}:${d.id}` : '');
	/** The settings of the destinations loaded so far, by kind:id */
	// A cache, not something markup reads
	// eslint-disable-next-line svelte/prefer-svelte-reactivity
	const parts = new Map<
		string,
		{
			menu?: MenuPart;
			group?: GroupPart;
			queue?: QueuePart;
			menuScheduleId?: string;
			exceptions?: number;
		}
	>();

	function menuPart(m: {
		id: string;
		options: IVROption[];
		timeout_seconds: number;
		timeout_destination: Destination | null;
	}): MenuPart {
		return {
			id: m.id,
			options: m.options,
			timeout_seconds: m.timeout_seconds,
			timeout_destination: m.timeout_destination
		};
	}

	/** Reads what decides "if nobody answers" for a destination, once */
	async function loadPart(
		d: Destination | null,
		didNumber: string
	): Promise<{
		values: Pick<Values, 'menu' | 'group' | 'queue'>;
		menuScheduleId: string;
		exceptions: number;
	}> {
		const none = {
			values: { menu: null, group: null, queue: null },
			menuScheduleId: '',
			exceptions: 0
		};
		if (!d) return none;
		const k = key(d);
		let got = parts.get(k);
		if (!got) {
			try {
				if (d.kind === 'ivr_menu' && can('ivr.view')) {
					const m = await getMenu(d.id);
					got = {
						menu: menuPart(m),
						menuScheduleId:
							m.schedule_id && (m.closed_destination || m.break_destination || m.holiday_destination)
								? m.schedule_id
								: ''
					};
				} else if (d.kind === 'ring_group' && can('ringgroup.view')) {
					const g = await getRingGroup(d.id);
					got = {
						group: { id: g.id, ring_seconds: g.ring_seconds, no_answer_destination: g.no_answer_destination }
					};
				} else if (d.kind === 'queue' && can('queue.view')) {
					const q = await getQueue(d.id);
					got = {
						queue: {
							id: q.id,
							max_wait_seconds: q.max_wait_seconds,
							timeout_destination: q.timeout_destination
						}
					};
				} else if (
					d.kind === 'extension' &&
					(can('extension.view') || can('status.edit') || can('forwarding.edit') || can('extension.edit'))
				) {
					const ex = await listExceptions(d.id);
					got = { exceptions: ex.filter((x) => !x.did || x.did === didNumber).length };
				}
			} catch {
				// Another department's record or one the person may not see: the
				// path still says what it does.
			}
			got ??= {};
			parts.set(k, got);
		}
		return {
			values: { menu: got.menu ?? null, group: got.group ?? null, queue: got.queue ?? null },
			menuScheduleId: got.menuScheduleId ?? '',
			exceptions: got.exceptions ?? 0
		};
	}

	async function loadFaxNote(didId: string, on: boolean) {
		faxNote = null;
		if (!on) return;
		try {
			faxNote = numberNote((await listDetection()).find((x) => x.did_id === didId));
		} catch {
			// The line is a hint; the switch works without it
		}
	}

	async function load() {
		try {
			const [d, p] = await Promise.all([getDID(id), getIncomingPath(id)]);
			parts.clear();
			const part = await loadPart(d.destination, d.number);
			const v: Values = { ...numberPart(d), ...part.values };
			did = d;
			path = p;
			fax = d.fax_detection;
			void loadFaxNote(d.id, !!d.fax_detection);
			preview = null;
			menuScheduleId = part.menuScheduleId;
			forwardingExceptions = part.exceptions;
			lastDest = key(d.destination);
			saved = $state.snapshot(v) as Values;
			form.reset(v);
			loadError = null;
			notFound = false;
		} catch (err) {
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof ApiError && err.message ? err.message : t('incoming.load_failed');
		}
	}

	/** Puts what was changed on the page, made on the copy `was`, on the one just loaded */
	function keepOnPage(mine: Values, was: Values) {
		if (!saved) return;
		const next = keepEdits(saved, mine, was);
		// The menu, group or queue of another destination is not this one's
		if (!same(next.destination, mine.destination))
			Object.assign(next, { menu: saved.menu, group: saved.group, queue: saved.queue });
		form.values = next;
	}

	/** The settings sheet saved the number: what is changed on the page and not saved stays */
	async function reload() {
		const was = saved;
		const mine = form.dirty ? ($state.snapshot(form.values) as Values) : null;
		await load();
		if (mine && was) keepOnPage(mine, was);
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			did = null;
			void load();
		});
	});

	$effect(() => setPageTitle(did ? phoneText(did.number) : null));

	// A new destination brings its own "if nobody answers".
	let lastDest = '';
	$effect(() => {
		const d = form.values.destination;
		const k = key(d);
		untrack(() => {
			if (!did || k === lastDest) return;
			lastDest = k;
			void loadPart(d, did.number).then((part) => {
				if (key(form.values.destination) !== k) return;
				form.values.menu = part.values.menu;
				form.values.group = part.values.group;
				form.values.queue = part.values.queue;
				menuScheduleId = part.menuScheduleId;
				forwardingExceptions = part.exceptions;
			});
		});
	});

	// The preview of the changes, a moment after the last one
	let previewGen = 0;
	$effect(() => {
		const v = $state.snapshot(form.values) as Values;
		const dirty = form.dirty;
		const dId = did?.id;
		const gen = ++previewGen;
		if (!dId || !dirty) {
			untrack(() => (preview = null));
			return;
		}
		const body: IncomingPreview = {
			destination: v.destination,
			schedule_id: v.schedule_id,
			closed_destination: v.closed,
			break_destination: v.break,
			holiday_destination: v.holiday
		};
		if (v.menu) body.menu = v.menu;
		if (v.group) body.ring_group = v.group;
		if (v.queue) body.queue = v.queue;
		const timer = setTimeout(() => {
			previewIncomingPath(dId, body).then(
				(p) => {
					if (gen === previewGen) preview = p;
				},
				() => {}
			);
		}, 350);
		return () => clearTimeout(timer);
	});

	// Live events that change the saved path reload it once.
	$effect(() => {
		if (!allowed) return;
		let timer: ReturnType<typeof setTimeout> | undefined;
		const off = onConsoleEvents((e) => {
			const p = untrack(() => path);
			if (!p || !relevantEvent(e, [p])) return;
			clearTimeout(timer);
			timer = setTimeout(() => {
				untrack(() => {
					getIncomingPath(p.did_id).then(
						(next) => (path = next),
						() => {}
					);
				});
			}, 800);
		});
		return () => {
			off();
			clearTimeout(timer);
		};
	});

	// What the pickers offer, the office hours and the lines, once.
	let choices = $state.raw<DestinationOption[] | undefined>(undefined);
	let schedules = $state.raw<Schedule[]>([]);
	let trunks = $state.raw<Trunk[]>([]);
	let departments = $state.raw<Department[]>([]);
	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		untrack(() => {
			listDestinations({}, ctrl.signal).then(
				(list) => (choices = list),
				() => (choices = [])
			);
			if (can('officehours.view'))
				allSchedules(ctrl.signal).then(
					(list) => (schedules = list),
					() => (schedules = [])
				);
			if (can('trunk.view'))
				listTrunks(ctrl.signal).then(
					(list) => (trunks = list),
					() => (trunks = [])
				);
			if (can('department.view'))
				allDepartments(ctrl.signal).then(
					(list) => (departments = list),
					() => (departments = [])
				);
		});
		return () => ctrl.abort();
	});

	const shown = $derived(preview ?? path);
	const schedule = $derived(schedules.find((s) => s.id === form.values.schedule_id) ?? null);
	const trunkName = $derived(trunks.find((x) => x.id === did?.trunk_id)?.name ?? '');
	const scheduleOptions = $derived([
		{ value: '', label: t('incoming.always_open') },
		...schedules.map((s) => ({ value: s.id, label: s.name })),
		...(form.values.schedule_id && !schedules.some((s) => s.id === form.values.schedule_id)
			? [{ value: form.values.schedule_id, label: t('incoming.schedule_hidden') }]
			: [])
	]);
	const summary = $derived(
		schedule
			? weekSummary(schedule.hours, (i) => formatWeekday((i + 1) % 7, { short: true, words: true }), t)
			: ''
	);
	/** The saved path's step after the first, for a person's forwarding */
	const personNext = $derived(
		form.values.destination?.kind === 'extension' ? (shown?.open[1] ?? null) : null
	);
	const destKind = $derived(form.values.destination?.kind ?? '');
	const canSave = $derived(
		canNumber ||
			(form.values.menu && canMenu) ||
			(form.values.group && canGroup) ||
			(form.values.queue && canQueue)
	);

	function setKey(i: number, d: Destination | null) {
		const m = form.values.menu;
		if (!m) return;
		form.values.menu = {
			...m,
			options: m.options.map((o, j) =>
				j === i ? { ...o, action: d ? 'destination' : 'end_call', destination: d } : o
			)
		};
	}

	let editing = $state(false);

	async function remove() {
		if (!did) return;
		const number = phoneText(did.number);
		const ok = await confirm({
			title: t('numbers.delete_title'),
			message: t('numbers.delete_confirm', { number }),
			confirmLabel: t('numbers.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await deleteDID(did.id);
			toast.success(t('numbers.deleted_done', { number }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/incoming-calls'));
		} catch (err) {
			toast.error(err instanceof Error && err.message ? err.message : t('numbers.action_failed'));
		}
	}
</script>

{#snippet back()}
	<a class="back-link" href={link('/admin/incoming-calls')}>
		<Icon name="arrow_back" />
		<span>{t('incoming.back')}</span>
	</a>
{/snippet}

<StepUpHost />
{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page page-reading">
		{@render back()}
		<div class="page-head"><h1>{t('incoming.not_found_title')}</h1></div>
		<p class="muted">{t('incoming.not_found')}</p>
	</div>
{:else if loadError}
	<div class="page page-reading">
		{@render back()}
		<States kind="error" message={loadError} onretry={() => void load()} />
	</div>
{:else if !did || !shown}
	<div class="page page-reading">
		{@render back()}
		<States kind="loading" message={t('incoming.loading_one')} />
	</div>
{:else}
	<div class="page page-reading number-page">
		{@render back()}
		<div class="page-head">
			<div class="page-head-copy">
				<h1 class="number-title">{phoneText(did.number)}</h1>
				<p class="meta-line">
					{#if did.name}<span>{did.name}</span>{/if}
					{#if trunkName}<span>{t('incoming.provider', { name: trunkName })}</span>{/if}
				</p>
			</div>
			{#if canNumber}
				<div class="page-actions">
					<Button icon={ICONS.edit} onclick={() => (editing = true)}>{t('incoming.number_settings')}</Button>
				</div>
			{/if}
		</div>

		<section class="path-preview" aria-labelledby="path-preview-title" aria-live="polite">
			<h2 id="path-preview-title" class="path-preview-label">
				{preview ? t('incoming.preview_title') : t('incoming.what_happens')}
			</h2>
			<PathLine path={shown} />
			{#if shown.caller_rules > 0}
				<p class="note">
					{t('incoming.caller_rules', { count: shown.caller_rules })}
					{#if can('route.view')}
						<a class="link-action" href={link('/admin/lines/outgoing-rules?tab=inbound')}
							>{t('incoming.caller_rules_link')}</a
						>
					{/if}
				</p>
			{/if}
			{#if forwardingExceptions > 0}
				<p class="note">
					{t('incoming.forwarding_exceptions', { count: forwardingExceptions })}
					{#if destKind === 'extension' && form.values.destination?.id}
						<a class="link-action" href={link(editHref('extension', form.values.destination.id) ?? '')}
							>{t('incoming.edit_forwarding')}</a
						>
					{/if}
				</p>
			{/if}
			{#if menuScheduleId && menuScheduleId !== form.values.schedule_id}
				{@const menuSchedName = schedules.find((s) => s.id === menuScheduleId)?.name ?? ''}
				<p class="note">
					{menuSchedName ? t('incoming.menu_own_hours', { name: menuSchedName }) : t('incoming.own_hours')}
					{#if destKind === 'ivr_menu' && form.values.destination?.id}
						<a class="link-action" href={link(editHref('ivr_menu', form.values.destination.id) ?? '')}
							>{t('incoming.edit_there')}</a
						>
					{/if}
				</p>
			{/if}
		</section>

		<section class="number-fax-section" aria-labelledby="number-fax-title">
			<h2 id="number-fax-title" class="path-preview-label">{t('fax.section')}</h2>
			<FaxSwitch
				class="number-fax"
				label={t('fax.switch_number_label')}
				bind:value={fax}
				editable={canNumber}
				turnOn={(box) => setDetection(did?.id ?? '', box)}
				turnOff={() => removeDetection(did?.id ?? '').then(() => {})}
				loadBoxes={() => allBoxes()}
				note={faxNote ? t(faxNote.key, faxNote.values) : ''}
				onchange={(v) => {
					if (did) {
						void loadFaxNote(did.id, !!v);
						getIncomingPath(did.id).then(
							(next) => (path = next),
							() => {}
						);
					}
				}}
			/>
		</section>

		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<ol class="flow-chain">
				<li class="flow-step">
					<span class="flow-dot" aria-hidden="true">1</span>
					<div class="flow-body">
						<div class="flow-head">
							<h3 id="step-schedule">{t('incoming.step1_schedule')}</h3>
							{#if form.values.schedule_id && can('officehours.view')}
								<a
									class="link-action"
									href={link(
										`/admin/incoming-calls/office-hours/${encodeURIComponent(form.values.schedule_id)}`
									)}>{t('incoming.edit_hours')}</a
								>
							{/if}
						</div>
						<div class="flow-inline">
							<Select
								class="schedule-select"
								aria-labelledby="step-schedule"
								options={scheduleOptions}
								disabled={!canNumber}
								bind:value={form.values.schedule_id}
							/>
							{#if summary}<span class="muted">{summary}</span>{/if}
							{#if !form.values.schedule_id && shown.closed && !menuScheduleId}<span class="muted"
									>{t('incoming.own_hours')}</span
								>{/if}
						</div>
					</div>
				</li>

				<li class="flow-step">
					<span class="flow-dot" aria-hidden="true">2</span>
					<div class="flow-body">
						<div class="flow-head">
							<h3 id="step-open">
								{form.values.schedule_id ? t('incoming.step2_open') : t('incoming.step2_always')}
							</h3>
							{#if editHref(destKind, form.values.destination?.id ?? '')}
								<a
									class="link-action"
									href={link(editHref(destKind, form.values.destination?.id ?? '') ?? '')}
									>{t('incoming.edit_there')}</a
								>
							{/if}
						</div>
						<div class="flow-inline">
							<DestinationPicker
								aria-label={form.values.schedule_id ? t('incoming.step2_open') : t('incoming.step2_always')}
								none={t('incoming.dest_none')}
								{choices}
								disabled={!canNumber}
								bind:value={form.values.destination}
							/>
						</div>
						{#if form.values.menu}
							<div class="menu-keys" role="group" aria-label={t('incoming.menu_keys')}>
								{#each form.values.menu.options as o, i (o.key)}
									<div class="menu-key-row">
										<span class="key-cap">{o.key}</span>
										{#if o.action === 'destination' || o.action === 'end_call'}
											<DestinationPicker
												aria-label={t('incoming.key_label', { key: o.key })}
												none={t('incoming.step_hang_up')}
												{choices}
												disabled={!canMenu}
												value={o.destination}
												onchange={(d) => setKey(i, d)}
											/>
										{:else}
											<span class="muted">{optionText(o, t)}</span>
										{/if}
									</div>
								{/each}
							</div>
						{/if}
					</div>
				</li>

				<li class="flow-step">
					<span class="flow-dot" aria-hidden="true">3</span>
					<div class="flow-body">
						<div class="flow-head">
							<h3 id="step-no-answer">
								{form.values.menu ? t('incoming.step3_no_key') : t('incoming.step3_no_answer')}
							</h3>
						</div>
						{#if form.values.menu}
							<div class="flow-inline">
								<span class="muted">{t('incoming.wait_before')}</span>
								<Input
									type="number"
									class="seconds"
									min={1}
									max={60}
									disabled={!canMenu}
									aria-label={t('incoming.menu_wait_label')}
									bind:value={form.values.menu.timeout_seconds}
								/>
								<span class="muted">{t('incoming.wait_after_send')}</span>
								<DestinationPicker
									aria-label={t('incoming.no_key_label')}
									none={t('incoming.step_hang_up')}
									{choices}
									disabled={!canMenu}
									bind:value={form.values.menu.timeout_destination}
								/>
							</div>
						{:else if form.values.group}
							<div class="flow-inline">
								<span class="muted">{t('incoming.after')}</span>
								<Input
									type="number"
									class="seconds"
									min={5}
									max={600}
									disabled={!canGroup}
									aria-label={t('incoming.ring_seconds_label')}
									bind:value={form.values.group.ring_seconds}
								/>
								<span class="muted">{t('incoming.seconds_send_to')}</span>
								<DestinationPicker
									aria-label={t('incoming.no_answer_label')}
									none={t('incoming.step_end')}
									{choices}
									disabled={!canGroup}
									bind:value={form.values.group.no_answer_destination}
								/>
							</div>
						{:else if form.values.queue}
							<div class="flow-inline">
								<span class="muted">{t('incoming.after')}</span>
								<Input
									type="number"
									class="seconds"
									min={0}
									max={86400}
									disabled={!canQueue}
									aria-label={t('incoming.max_wait_label')}
									bind:value={form.values.queue.max_wait_seconds}
								/>
								<span class="muted">{t('incoming.seconds_send_to')}</span>
								<DestinationPicker
									aria-label={t('incoming.no_answer_label')}
									none={t('incoming.step_end')}
									{choices}
									disabled={!canQueue}
									bind:value={form.values.queue.timeout_destination}
								/>
							</div>
							{#if form.values.queue.max_wait_seconds === 0}
								<p class="muted">{t('incoming.queue_waits')}</p>
							{/if}
						{:else if personNext}
							<p class="flow-text">
								{nextText(personNext, t)}
								{#if form.values.destination && editHref('extension', form.values.destination.id)}
									<a class="link-action" href={link(editHref('extension', form.values.destination.id) ?? '')}
										>{t('incoming.edit_forwarding')}</a
									>
								{/if}
							</p>
						{:else}
							<p class="muted">{t('incoming.nothing_to_set')}</p>
						{/if}
					</div>
				</li>

				{#if form.values.schedule_id}
					<li class="flow-step">
						<span class="flow-dot" aria-hidden="true">4</span>
						<div class="flow-body">
							<div class="flow-head"><h3 id="step-closed">{t('incoming.step4_closed')}</h3></div>
							<div class="flow-inline">
								<DestinationPicker
									aria-label={t('incoming.step4_closed')}
									none={t('incoming.same_as_open')}
									{choices}
									disabled={!canNumber}
									bind:value={form.values.closed}
								/>
							</div>
							<div class="flow-pair">
								<label class="pair-label" for="dest-break">{t('incoming.during_breaks')}</label>
								<DestinationPicker
									id="dest-break"
									none={t('incoming.same_as_closed')}
									{choices}
									disabled={!canNumber}
									bind:value={form.values.break}
								/>
								<label class="pair-label" for="dest-holiday">{t('incoming.on_holidays')}</label>
								<DestinationPicker
									id="dest-holiday"
									none={t('incoming.same_as_closed')}
									{choices}
									disabled={!canNumber}
									bind:value={form.values.holiday}
								/>
							</div>
						</div>
					</li>
				{/if}
			</ol>
			{#if canSave}
				<SaveBar {form} label={t('incoming.save')}>
					{#if !form.dirty && form.status.state !== 'saved' && form.status.state !== 'error'}
						<span class="save-note">{t('incoming.applies_now')}</span>
					{/if}
				</SaveBar>
			{/if}
		</form>

		{#if canNumber}
			<DangerZone
				title={t('incoming.danger_title')}
				rows={[
					{
						title: t('incoming.delete_title'),
						consequence: t('incoming.delete_consequence'),
						action: t('numbers.delete_menu'),
						onclick: () => void remove()
					}
				]}
			/>
		{/if}
	</div>

	{#if editing}
		<DIDSheet {did} {trunks} {departments} onclose={() => (editing = false)} onsaved={() => void reload()} />
	{/if}
{/if}

<style>
	.number-page {
		gap: var(--space-4);
		max-width: var(--np-reading-w);
	}
	.number-page > .page-head {
		margin-block-start: calc(-1 * var(--space-2));
	}
	.back-link {
		align-self: start;
		display: inline-flex;
		align-items: center;
		gap: 6px;
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 500;
		text-decoration: none;
	}
	.back-link:hover {
		color: var(--np-ink);
	}
	.number-title {
		font-variant-numeric: tabular-nums;
	}
	.meta-line {
		display: flex;
		flex-wrap: wrap;
		gap: 4px 12px;
		margin: 4px 0 0;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.path-preview {
		display: grid;
		gap: 8px;
		padding-block: 12px;
	}
	.number-fax-section {
		display: grid;
		gap: var(--space-2);
	}
	.path-preview-label {
		margin: 0;
		color: var(--np-ink-2);
		font-size: 12px;
		font-weight: var(--strong);
	}
	.note,
	.muted {
		margin: 0;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.flow-chain {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--np-line);
	}
	.flow-step {
		position: relative;
		display: grid;
		grid-template-columns: 36px minmax(0, 1fr);
		gap: 14px;
		padding: 12px 0;
		border-bottom: 1px solid var(--np-line);
	}
	.flow-step::before {
		content: '';
		position: absolute;
		inset-inline-start: 17.5px;
		top: 38px;
		bottom: -12px;
		width: 1px;
		background: var(--np-line-strong);
	}
	.flow-step:last-child::before {
		display: none;
	}
	.flow-dot {
		position: relative;
		z-index: 1;
		display: grid;
		place-items: center;
		justify-self: center;
		width: 24px;
		height: 24px;
		border: 1px solid var(--np-line-strong);
		border-radius: 50%;
		background: var(--np-bg);
		color: var(--np-ink-2);
		font-size: 12px;
		font-weight: 600;
	}
	.flow-body {
		display: grid;
		gap: 8px;
		min-width: 0;
	}
	.flow-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 12px;
	}
	.flow-head h3 {
		margin: 0;
		font-size: 15px;
		font-weight: 600;
	}
	.flow-inline {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 10px;
	}
	.flow-inline :global(.form-select) {
		width: auto;
		max-width: 100%;
	}
	.flow-inline :global(.seconds) {
		width: 76px;
	}
	.flow-text {
		margin: 0;
		font-size: 14px;
	}
	.flow-pair {
		display: grid;
		grid-template-columns: max-content minmax(0, 1fr);
		align-items: center;
		gap: 8px 12px;
		max-width: 520px;
	}
	.pair-label {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.link-action {
		color: var(--np-blue-ink);
		font-size: 13px;
		font-weight: 500;
	}
	.flow-text .link-action {
		margin-inline-start: 8px;
	}
	.menu-keys {
		display: grid;
		gap: 6px;
		max-width: 420px;
		padding-block: 10px;
	}
	.menu-key-row {
		display: grid;
		grid-template-columns: 56px minmax(0, 1fr);
		align-items: center;
		gap: 12px;
	}
	/* The key a caller presses: a bold digit, not a key cap in a box */
	.key-cap {
		color: var(--np-ink);
		font-size: 15px;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		text-align: center;
	}
	.save-note {
		margin-inline-end: auto;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.number-page :global(.save-status:empty) {
		position: absolute;
		margin: 0;
	}
	@media (max-width: 640px) {
		.flow-pair {
			grid-template-columns: minmax(0, 1fr);
		}
	}
</style>
