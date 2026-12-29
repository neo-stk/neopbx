<!--
  One schedule of office hours (/office-hours/<id>, officehours.view).

  - Now: the state, and Open now and Close now for a while or until taken
    back (officehours.override).
  - The week grid of hours and breaks, the schedule's own holidays and open
    days in one list, and its public holiday sets, saved together (officehours.edit), and the
    holidays of a year as they fall.
  - What follows the schedule: DIDs, inbound rules and IVR menus; numbers
    and rules are sent by these hours from here (number.edit, route.edit).
  - Settings (the sheet) and delete, apart at the end, only while nothing
    follows the schedule.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { page } from '$app/state';
	import { goto } from '$app/navigation';
	import { allAnnouncements, type Announcement } from '#lib/api/announcements.ts';
	import { ApiError } from '#lib/api/client.ts';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { listFeatureCodes } from '#lib/api/forwarding.ts';
	import { hoursCodes } from '#lib/dialcodes/dialcodes.ts';
	import {
		clearOverride,
		deleteSchedule,
		getSchedule,
		listHolidaySets,
		listScheduleHolidays,
		setDIDHours,
		setInboundRuleHours,
		updateSchedule,
		type HolidayDate,
		type HolidaySet,
		type Schedule,
		type ScheduleHoliday,
		type ScheduleOpenDay,
		type ScheduleUse
	} from '#lib/api/schedules.ts';
	import { dayKey, formatDate, formatDateTime, regionName, formatWords } from '#lib/i18n/format.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import { link } from '#lib/nav.ts';
	import WeekEditor from '#lib/officehours/WeekEditor.svelte';
	import {
		groupSets,
		overlaps,
		rangeProblem,
		rangesText,
		stateTone,
		zoneNow
	} from '#lib/officehours/hours.ts';
	import { minuteNow } from '#lib/ui/clock.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import { failureText } from '#lib/people/step-up.svelte.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import { can, canWrite } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import DangerZone from '#lib/ui/DangerZone.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import SaveBar from '#lib/ui/SaveBar.svelte';
	import Select from '#lib/ui/Select.svelte';
	import States from '#lib/ui/States.svelte';
	import Table from '#lib/ui/Table.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { createForm, FormError } from '#lib/ui/form.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import { changedFields, saveOnTop } from '#lib/util/edits.ts';
	import ScheduleSheet from '../ScheduleSheet.svelte';
	import FollowDialog from './FollowDialog.svelte';
	import HolidayDialog from './HolidayDialog.svelte';
	import OpenDayDialog from './OpenDayDialog.svelte';
	import OverrideDialog from './OverrideDialog.svelte';

	const allowed = can('officehours.view');
	const id = $derived(page.params.id ?? '');
	const canEdit = canWrite('officehours.edit');
	const canOverride = canWrite('officehours.override');
	const canFollow = canWrite('number.edit') || canWrite('route.edit');

	let schedule = $state.raw<Schedule | null>(null);
	// The office hours codes are rows of the dial code table (#395)
	let codes = $state.raw({ open: '', closed: '', resume: '' });
	let loadError = $state<string | null>(null);
	let notFound = $state(false);
	let departments = $state.raw<Department[]>([]);
	let sets = $state.raw<HolidaySet[]>([]);
	/** The server's country: its sets come first and open */
	let home = $state('DE');

	/** What the save button saves; the name, the override and the rest save on their own */
	const daysOf = (s: Schedule) => ({
		hours: s.hours,
		breaks: s.breaks,
		holidays: s.holidays,
		holiday_sets: s.holiday_sets,
		open_days: s.open_days
	});
	/** The copy the week and the days were filled from */
	let base: Schedule | null = null;

	const form = createForm({
		initial: {
			hours: [] as Schedule['hours'],
			breaks: [] as Schedule['breaks'],
			holidays: [] as ScheduleHoliday[],
			holiday_sets: [] as string[],
			open_days: [] as ScheduleOpenDay[]
		},
		validate: (v) => {
			const bad =
				[...v.hours, ...v.breaks].some((r) => rangeProblem(r)) ||
				overlaps(v.hours).size + overlaps(v.breaks).size > 0;
			return { hours: bad ? t('officehours.week_invalid') : undefined };
		},
		submit: async (v) => {
			if (!base) return;
			const { id } = base;
			const result = await saveOnTop({
				record: base,
				mine: v,
				valuesOf: daysOf,
				send: (mine, s) => updateSchedule(s.id, changedFields(mine, daysOf(s)), s.updated_at),
				read: () => getSchedule(id)
			}).catch((err: unknown) => {
				throw new FormError(failureText(err, t('officehours.save_failed')) ?? '');
			});
			schedule = base = 'fresh' in result ? result.fresh : result.saved;
			void loadCalendar();
			if ('saved' in result) return daysOf(result.saved);
			form.reset(daysOf(result.fresh));
			form.values = result.values;
			throw new FormError(t('errors.changed_meanwhile'));
		}
	});

	/** Shows a schedule; a week or days being changed stay, on the copy they were made on */
	function fill(s: Schedule) {
		schedule = s;
		if (base?.id === s.id && form.dirty) return;
		base = s;
		form.reset(daysOf(s));
	}

	/** What follows the hours, read again; a week that is being changed stays as it is */
	async function loadUses() {
		try {
			schedule = await getSchedule(id);
		} catch {
			// The list keeps what it had
		}
	}

	async function load() {
		const asked = id;
		try {
			const s = await getSchedule(asked);
			if (asked !== id) return;
			fill(s);
			loadError = null;
			notFound = false;
		} catch (err) {
			if (asked !== id) return;
			if (err instanceof ApiError && err.status === 404) notFound = true;
			else loadError = err instanceof Error && err.message ? err.message : t('officehours.load_failed');
		}
	}

	/** Open or closed now, which changes on its own with the clock */
	async function loadState() {
		const now = await getSchedule(id);
		if (schedule?.id === now.id) schedule = { ...schedule, state: now.state, override: now.override };
	}

	$effect(() => {
		if (!allowed) return;
		void id;
		untrack(() => {
			schedule = null;
			calendar = [];
			picked = null;
			void load().then(() => void loadCalendar());
		});
		return poll(loadState, { every: 30_000, immediate: false });
	});

	$effect(() => {
		if (!allowed) return;
		const ctrl = new AbortController();
		if (can('prompt.view'))
			allAnnouncements(ctrl.signal).then(
				(a) => (announcements = a),
				() => (announcements = [])
			);
		listHolidaySets(ctrl.signal).then(
			(p) => {
				sets = p.items;
				home = p.country;
			},
			() => (sets = [])
		);
		listFeatureCodes(ctrl.signal).then(
			(list) => (codes = hoursCodes(list)),
			() => {}
		);
		if (can('department.view'))
			allDepartments(ctrl.signal).then(
				(d) => (departments = d),
				() => (departments = [])
			);
		return () => ctrl.abort();
	});

	$effect(() => setPageTitle(schedule?.name ?? null));

	/* ── The holidays of a year as they fall ── */

	/** The year now where the schedule applies, not where the browser is */
	const thisYear = $derived(Number(dayKey(Date.now(), { timeZone: schedule?.state.time_zone }).slice(0, 4)));
	let picked = $state<number | null>(null);
	const year = $derived(picked ?? thisYear);
	let calendar = $state.raw<HolidayDate[]>([]);
	let calendarLoading = $state(true);
	let calendarError = $state<string | null>(null);

	let calendarAsked = 0;

	async function loadCalendar() {
		if (!schedule) return;
		const asked = ++calendarAsked;
		calendarLoading = true;
		try {
			const { items } = await listScheduleHolidays(schedule.id, year);
			if (asked !== calendarAsked) return;
			calendar = items;
			calendarError = null;
		} catch (err) {
			if (asked !== calendarAsked) return;
			calendarError = err instanceof Error && err.message ? err.message : t('officehours.calendar_failed');
		} finally {
			if (asked === calendarAsked) calendarLoading = false;
		}
	}

	function showYear(y: number) {
		picked = y;
		calendar = [];
		void loadCalendar();
	}

	const yearOptions = $derived(
		[thisYear - 1, thisYear, thisYear + 1, thisYear + 2].map((y) => ({ value: y, label: String(y) }))
	);
	const setName = (sid: string) => sets.find((s) => s.id === sid)?.name ?? sid;

	/* ── Now: open or close by hand ── */

	let overriding = $state<'open' | 'closed' | null>(null);
	let line = $state<{ message: string; tone: 'ok' | 'error' | 'neutral' }>({ message: '', tone: 'neutral' });

	async function resume() {
		if (!schedule) return;
		try {
			fill(await clearOverride(schedule.id));
			line = { message: t('officehours.resumed'), tone: 'ok' };
		} catch (err) {
			line = { message: failureText(err, t('officehours.action_failed')) ?? '', tone: 'error' };
		}
	}

	/* ── Holidays and open days of the schedule's own ── */

	let announcements = $state.raw<Announcement[]>([]);
	const announcementName = (key: string) => announcements.find((a) => a.key === key)?.name ?? key;
	let addingHoliday = $state(false);
	let addingOpenDay = $state(false);

	/** A line of the list: a holiday, or an open day when it has hours */
	type SpecialDay = ScheduleHoliday | ScheduleOpenDay;
	const isOpenDay = (d: SpecialDay): d is ScheduleOpenDay => 'hours' in d;
	const byDate = (a: SpecialDay, b: SpecialDay) => a.date.localeCompare(b.date);
	const specialDays = $derived<SpecialDay[]>(
		[...form.values.holidays, ...form.values.open_days].sort(byDate)
	);
	function dayText(d: SpecialDay): string {
		if (isOpenDay(d))
			return t(d.yearly ? 'officehours.open_day_hours_yearly' : 'officehours.open_day_hours', {
				hours: rangesText(d.hours, t)
			});
		return t(d.yearly ? 'officehours.holiday_closed_yearly' : 'officehours.holiday_closed');
	}
	function removeDay(d: SpecialDay) {
		if (isOpenDay(d)) form.values.open_days = form.values.open_days.filter((x) => x !== d);
		else form.values.holidays = form.values.holidays.filter((x) => x !== d);
	}

	/* ── What follows the schedule ── */

	let following = $state(false);
	let editing = $state(false);
	let busy = $state('');

	const USE_KEY: Record<ScheduleUse['kind'], string> = {
		did: 'officehours.use_did',
		inbound_rule: 'officehours.use_rule',
		ivr_menu: 'officehours.use_menu',
		live_chat_widget: 'officehours.use_widget',
		queue: 'officehours.use_queue',
		ring_group: 'officehours.use_ring_group',
		sms_number: 'officehours.use_sms_number'
	};

	const useName = (u: ScheduleUse) => (u.kind === 'did' ? phoneText(u.name) : u.name);
	/** Numbers and inbound rules leave the office hours here; a menu, a queue or a widget on its own page */
	const mayStop = (u: ScheduleUse) =>
		(u.kind === 'did' && canWrite('number.edit')) || (u.kind === 'inbound_rule' && canWrite('route.edit'));

	async function stopFollowing(u: ScheduleUse) {
		const name = useName(u);
		const ok = await confirm({
			title: t('officehours.follow_stop_title'),
			message: t('officehours.follow_stop_confirm', { name }),
			confirmLabel: t('officehours.follow_stop'),
			danger: true
		});
		if (!ok) return;
		const body = {
			schedule_id: '',
			closed_destination: null,
			break_destination: null,
			holiday_destination: null
		};
		try {
			if (u.kind === 'did') await setDIDHours(u.id, body);
			else await setInboundRuleHours(u.id, body);
			toast.success(t('officehours.follow_stopped', { name }));
			await loadUses();
		} catch (err) {
			toast.error(failureText(err, t('officehours.action_failed')) ?? '');
		}
	}

	async function removeSchedule() {
		if (!schedule) return;
		const ok = await confirm({
			title: t('officehours.delete_title'),
			message: t('officehours.delete_confirm', { name: schedule.name }),
			confirmLabel: t('officehours.delete'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		busy = 'delete';
		try {
			await deleteSchedule(schedule.id);
			toast.success(t('officehours.deleted_done', { name: schedule.name }));
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(link('/admin/incoming-calls/office-hours'));
		} catch (err) {
			toast.error(failureText(err, t('officehours.action_failed')) ?? '');
		} finally {
			busy = '';
		}
	}

	/** Today and the minute now in the schedule's zone, for the week's bars */
	const now = $derived(schedule ? zoneNow(schedule.state.time_zone, minuteNow()) : null);
	const STATUS_KEY: Record<string, string> = {
		open: 'officehours.status_open',
		closed: 'officehours.status_closed',
		break: 'officehours.status_break',
		holiday: 'officehours.status_holiday'
	};
	const statusDetail = $derived.by(() => {
		if (!schedule) return '';
		const st = schedule.state;
		const parts: string[] = [];
		if (st.state === 'holiday' && st.holiday) parts.push(st.holiday);
		if (st.open_day) parts.push(st.open_day);
		if (st.reason === 'override') parts.push(t('officehours.by_hand'));
		if (st.until) {
			// What comes next is no opening when a holiday or a break follows
			let key = 'officehours.until';
			if (st.next === 'open') key = 'officehours.opens_at';
			else if (st.state === 'open') key = 'officehours.closes_at';
			parts.push(t(key, { time: formatDateTime(st.until) }));
		}
		return joinParts(parts);
	});
	/** The numbers that follow these hours, for the line by the save button */
	const usedNumbers = $derived(
		(schedule?.used_by ?? []).filter((u) => u.kind === 'did').map((u) => phoneText(u.name))
	);

	const facts = $derived(
		schedule
			? [
					{
						label: t('officehours.department'),
						value: departments.find((d) => d.id === schedule?.department_id)?.name ?? ''
					},
					{
						label: t('officehours.time_zone'),
						value: schedule.time_zone.replace(/_/g, ' '),
						empty: t('officehours.zone_default')
					},
					{
						label: t('officehours.department_hours'),
						value: schedule.department_hours ? t('officehours.yes') : t('officehours.no')
					},
					{
						label: t('officehours.code'),
						value:
							schedule.code && codes.open && codes.closed && codes.resume
								? t('officehours.codes_text', {
										open: `${codes.open}${schedule.code}`,
										closed: `${codes.closed}${schedule.code}`,
										resume: `${codes.resume}${schedule.code}`
									})
								: schedule.code,
						empty: t('officehours.code_none')
					}
				]
			: []
	);

	const calendarColumns = $derived<Column<HolidayDate>[]>([
		{ id: 'date', label: t('officehours.holiday_date'), cell: cDate, class: 'col-nowrap' },
		{ id: 'name', label: t('officehours.holiday_name'), cell: cName, primary: true },
		{ id: 'source', label: t('officehours.holiday_source'), cell: cSource }
	]);
	const useColumns = $derived<Column<ScheduleUse>[]>([
		{ id: 'kind', label: t('officehours.use_kind'), cell: uKind },
		{ id: 'name', label: t('officehours.use_name'), cell: uName, primary: true },
		...(canFollow
			? [
					{
						id: 'actions',
						label: t('callrules.actions'),
						labelHidden: true,
						cell: uActions,
						align: 'actions'
					} as Column<ScheduleUse>
				]
			: [])
	]);
</script>

{#snippet hDates(h: SpecialDay)}{h.end_date
		? t('officehours.date_range', { from: formatDate(h.date), to: formatDate(h.end_date) })
		: formatDate(h.date)}{/snippet}
{#snippet hRemove(h: SpecialDay)}<IconButton
		icon={ICONS.delete}
		class="remove-holiday"
		label={t('officehours.remove_holiday', { name: h.name })}
		onclick={() => removeDay(h)}
	/>{/snippet}
{#snippet cDate(d: HolidayDate)}{formatDate(d.date)}{/snippet}
{#snippet cName(d: HolidayDate)}{d.name}{/snippet}
{#snippet cSource(d: HolidayDate)}{d.set ? setName(d.set) : t('officehours.own_holiday')}{/snippet}
{#snippet uKind(u: ScheduleUse)}{t(USE_KEY[u.kind])}{/snippet}
{#snippet uActions(u: ScheduleUse)}{#if mayStop(u)}<MenuButton
			kebab
			label={t('callrules.actions_for', { name: useName(u) })}
			><MenuItem class="stop-following" icon={ICONS.delete} danger onselect={() => void stopFollowing(u)}
				>{t('officehours.follow_stop_menu')}</MenuItem
			></MenuButton
		>{/if}{/snippet}
{#snippet uName(u: ScheduleUse)}{#if u.kind === 'ivr_menu'}<a
			href={link(`/admin/incoming-calls/menus/${encodeURIComponent(u.id)}`)}>{u.name}</a
		>{:else if u.kind === 'did'}{#if can('number.view')}<a
				href={link(`/admin/incoming-calls/numbers/${encodeURIComponent(u.id)}`)}>{phoneText(u.name)}</a
			>{:else}{phoneText(u.name)}{/if}{:else if u.kind === 'live_chat_widget' && can('chat.edit')}<a
			href={link('/admin/messaging/live-chat')}>{u.name}</a
		>{:else if u.kind === 'sms_number'}{#if can('chat.edit')}<a href={link('/admin/messaging/sms')}
				>{phoneText(u.name)}</a
			>{:else}{phoneText(u.name)}{/if}{:else}{u.name}{/if}{/snippet}

{#if !allowed}
	<NoAccess />
{:else if notFound}
	<div class="page">
		<div class="page-head"><h1>{t('officehours.not_found_title')}</h1></div>
		<p>{t('officehours.not_found')}</p>
		<p>
			<Button href={link('/admin/incoming-calls/office-hours')} icon={ICONS.open}
				>{t('officehours.back_to_list')}</Button
			>
		</p>
	</div>
{:else if loadError}
	<div class="page"><States kind="error" message={loadError} onretry={() => void load()} /></div>
{:else if !schedule}
	<div class="page"><States kind="loading" message={t('officehours.loading_one')} /></div>
{:else}
	<div class="page schedule-page">
		<a class="back-link" href={link('/admin/incoming-calls/office-hours')}>
			<Icon name="arrow_back" />
			<span>{t('server.nav.office_hours')}</span>
		</a>
		<div class="page-head">
			<h1>{schedule.name}</h1>
			{#if canEdit}
				<div class="page-actions">
					<Button class="edit-schedule" icon={ICONS.settings} onclick={() => (editing = true)}
						>{t('officehours.edit_settings')}</Button
					>
				</div>
			{/if}
		</div>

		<section
			class={['hours-status-bar', `is-${stateTone(schedule.state.state)}`]}
			aria-labelledby="now-title"
		>
			<h2 id="now-title" class="sr-only">{t('officehours.now_title')}</h2>
			<div class="status-main">
				<span class="status-dot" aria-hidden="true"></span>
				<strong
					>{t(STATUS_KEY[schedule.state.state] ?? 'officehours.status_closed', {
						name: schedule.name
					})}</strong
				>
				{#if statusDetail}<span class="muted">{statusDetail}</span>{/if}
			</div>
			<span class="muted zone">{schedule.state.time_zone.replace(/_/g, ' ')}</span>
			{#if canOverride}
				<div class="override-actions">
					{#if schedule.state.reason === 'override'}
						<Button size="sm" class="resume" icon={ICONS.reset} onclick={() => void resume()}
							>{t('officehours.resume')}</Button
						>
					{:else}
						<Button size="sm" class="close-now" icon={ICONS.stop} onclick={() => (overriding = 'closed')}
							>{t('officehours.close_now')}</Button
						>
						<Button size="sm" class="open-now" icon={ICONS.start} onclick={() => (overriding = 'open')}
							>{t('officehours.open_now')}</Button
						>
					{/if}
				</div>
			{/if}
			<FormStatus message={line.message} tone={line.tone} />
		</section>

		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<section class="section" aria-labelledby="week-title">
				<h2 id="week-title">{t('officehours.week_title')}</h2>
				<WeekEditor
					bind:hours={form.values.hours}
					bind:breaks={form.values.breaks}
					disabled={!canEdit}
					{now}
				/>
				{#if form.errors.hours}<p class="error" role="alert">{form.errors.hours}</p>{/if}
			</section>

			<section class="section" aria-labelledby="holidays-title">
				<div class="section-head">
					<h2 id="holidays-title">{t('officehours.holidays_title')}</h2>
					{#if canEdit}
						<div class="add-days">
							<Button class="add-open-day" size="sm" icon={ICONS.add} onclick={() => (addingOpenDay = true)}
								>{t('officehours.add_open_day')}</Button
							>
							<Button class="add-holiday" size="sm" icon={ICONS.add} onclick={() => (addingHoliday = true)}
								>{t('officehours.add_holiday')}</Button
							>
						</div>
					{/if}
				</div>
				{#if specialDays.length}
					<ul class="holiday-list" aria-label={t('officehours.holidays_title')}>
						{#each specialDays as h (h)}
							<li class="holiday-row">
								<span class="holiday-main">
									<span class="holiday-name">{h.name}</span>
									<span class="muted">{dayText(h)}</span>
									{#if !isOpenDay(h) && h.prompt}<span class="muted holiday-plays"
											>{t('announcements.option', { name: announcementName(h.prompt) })}</span
										>{/if}
								</span>
								<span class="holiday-dates">{@render hDates(h)}</span>
								{#if canEdit}{@render hRemove(h)}{/if}
							</li>
						{/each}
					</ul>
				{:else}
					<p class="muted">{t('officehours.holidays_empty')}</p>
				{/if}
				<h3 class="sets-title">{t('officehours.sets_title')}</h3>
				<p class="note">{t('officehours.sets_note')}</p>
				{#each groupSets(sets, home) as group (group.country)}
					<Disclosure
						title={regionName(group.country, t('officehours.sets_of', { country: group.country }))}
						open={group.country === home || group.sets.some((s) => form.values.holiday_sets.includes(s.id))}
					>
						<div class="sets">
							{#each group.sets as s (s.id)}
								<Checkbox
									label={s.name}
									class="set-{s.id}"
									disabled={!canEdit}
									checked={form.values.holiday_sets.includes(s.id)}
									onchange={(e) =>
										(form.values.holiday_sets = e.currentTarget.checked
											? [...form.values.holiday_sets, s.id]
											: form.values.holiday_sets.filter((x) => x !== s.id))}
								/>
							{/each}
						</div>
					</Disclosure>
				{/each}
			</section>
			{#if canEdit}
				<SaveBar {form} label={t('officehours.save')}>
					{#if usedNumbers.length && !form.dirty && form.status.state === 'idle'}
						<span class="save-note">{t('officehours.used_by', { numbers: formatWords(usedNumbers) })}</span>
					{/if}
				</SaveBar>
			{/if}
		</form>

		<section class="section" aria-labelledby="facts-title">
			<h2 id="facts-title">{t('officehours.facts_title')}</h2>
			<Facts items={facts} />
		</section>

		<section class="section" aria-labelledby="calendar-title">
			<div class="section-head">
				<h2 id="calendar-title">{t('officehours.calendar_title', { year })}</h2>
				<Select
					small
					class="calendar-year"
					width="short"
					aria-label={t('officehours.year')}
					options={yearOptions}
					bind:value={() => year, showYear}
				/>
			</div>
			<Table
				rows={calendar}
				columns={calendarColumns}
				key={(d) => d.date}
				label={t('officehours.calendar_title', { year })}
				loading={calendarLoading && !calendar.length}
				loadingText={t('officehours.calendar_loading')}
				error={calendarError}
				onretry={() => void loadCalendar()}
				emptyText={t('officehours.calendar_empty')}
			/>
		</section>

		<section class="section" aria-labelledby="uses-title">
			<div class="section-head">
				<h2 id="uses-title">{t('officehours.uses_title')}</h2>
				{#if canFollow}
					<Button class="follow" size="sm" icon={ICONS.link} onclick={() => (following = true)}
						>{t('officehours.follow')}</Button
					>
				{/if}
			</div>
			<p class="note">{t('officehours.uses_note')}</p>
			<Table
				rows={schedule.used_by ?? []}
				columns={useColumns}
				key={(u) => u.kind + u.id}
				label={t('officehours.uses_title')}
				emptyText={t('officehours.uses_empty')}
			/>
		</section>

		{#if canEdit}
			<DangerZone
				title={t('officehours.danger_title')}
				rows={[
					{
						title: t('officehours.delete'),
						consequence: schedule.used_by?.length
							? t('officehours.delete_in_use')
							: t('officehours.delete_consequence'),
						action: t('officehours.delete_menu'),
						disabled: !!schedule.used_by?.length,
						busy: busy === 'delete',
						onclick: () => void removeSchedule()
					}
				]}
			/>
		{/if}
	</div>

	{#if editing}
		<ScheduleSheet {schedule} {departments} onclose={() => (editing = false)} onsaved={(s) => fill(s)} />
	{/if}
	{#if overriding}
		<OverrideDialog
			{schedule}
			target={overriding}
			onclose={() => (overriding = null)}
			onsaved={(s) => {
				fill(s);
				line = {
					message: t(s.state.state === 'open' ? 'officehours.opened' : 'officehours.closed_done'),
					tone: 'ok'
				};
			}}
		/>
	{/if}
	{#if addingHoliday}
		<HolidayDialog
			{announcements}
			onclose={() => (addingHoliday = false)}
			onadd={(h) => (form.values.holidays = [...form.values.holidays, h].sort(byDate))}
		/>
	{/if}
	{#if addingOpenDay}
		<OpenDayDialog
			hours={form.values.hours}
			openDays={form.values.open_days}
			zone={schedule.state.time_zone}
			onclose={() => (addingOpenDay = false)}
			onadd={(d) => (form.values.open_days = [...form.values.open_days, d].sort(byDate))}
		/>
	{/if}
	{#if following}
		<FollowDialog {schedule} onclose={() => (following = false)} onsaved={() => void loadUses()} />
	{/if}
{/if}

<style>
	.back-link {
		align-self: start;
		display: inline-flex;
		align-items: center;
		gap: 6px;
		margin-block-end: calc(-1 * var(--space-4));
		color: var(--np-ink-2);
		font-size: 13px;
		font-weight: 500;
		text-decoration: none;
	}
	.back-link:hover {
		color: var(--np-ink);
	}
	.hours-status-bar {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		gap: 10px 16px;
		padding-block: 13px 13px;
	}
	.is-good .status-dot {
		background: var(--np-lime);
	}
	.is-warning .status-dot,
	.is-waiting .status-dot {
		background: var(--np-amber);
	}
	.status-main {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 4px 10px;
	}
	.status-dot {
		width: 8px;
		height: 8px;
		border-radius: 50%;
		background: var(--np-ink-2);
	}
	.muted {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.zone {
		justify-self: end;
	}
	.hours-status-bar .override-actions {
		grid-column: 1 / -1;
	}
	@media (max-width: 640px) {
		.hours-status-bar {
			grid-template-columns: minmax(0, 1fr);
		}
		.zone {
			justify-self: start;
		}
	}
	.add-days {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.holiday-list {
		margin: 0;
		padding: 0;
		list-style: none;
		border-top: 1px solid var(--np-line);
	}
	.holiday-row {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto auto;
		align-items: center;
		gap: 12px;
		min-height: 54px;
		border-bottom: 1px solid var(--np-line);
	}
	.holiday-main {
		display: grid;
		gap: 2px;
	}
	.holiday-name {
		font-size: 14px;
		font-weight: var(--strong);
	}
	.holiday-dates {
		color: var(--np-ink-2);
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	.save-note {
		margin-inline-end: auto;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.schedule-page :global(.save-status:empty) {
		position: absolute;
		margin: 0;
	}
	.schedule-page > form {
		display: flex;
		flex-direction: column;
		gap: var(--space-6);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
	.state {
		margin: 0 0 var(--space-3);
	}
	.override-actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-2);
	}
	.error {
		color: var(--danger);
		margin: var(--space-2) 0 0;
	}
	.sets-title {
		margin: var(--space-5) 0 var(--space-2);
		font-size: var(--text-md);
	}
	.sets {
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(16rem, 1fr));
		gap: var(--space-2) var(--space-4);
		padding-block: var(--space-2);
	}
	.schedule-page :global(td.col-nowrap) {
		white-space: nowrap;
	}
</style>
