<!--
  The week grid of office hours (design/console Rail, "Office hours"): one
  row per weekday with a switch that opens or closes the day, its open
  ranges and its breaks as time fields, and a bar that draws the day with
  the time now on today's row. Every range is two native time fields and a
  remove button, so the grid works with the keyboard and a screen reader
  alone. A day's menu copies it to the weekdays or the whole week, or
  clears it. An end of 00:00 is midnight.
-->
<script lang="ts">
	import { DAYS, type Day, type ScheduleRange } from '#lib/api/schedules.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import IconButton from '#lib/ui/IconButton.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import { ICONS } from '#lib/util/display.ts';
	import {
		DAY_KEY,
		copyDay,
		dayRanges,
		nextRange,
		overlaps,
		rangeProblem,
		shownEnd,
		sortWeek,
		stretches,
		takenEnd
	} from './hours.ts';

	interface Props {
		hours: ScheduleRange[];
		breaks: ScheduleRange[];
		disabled?: boolean;
		/** Today and the minute now in the schedule's zone, for the mark on today's bar */
		now?: { day: Day; minutes: number } | null;
	}

	let { hours = $bindable(), breaks = $bindable(), disabled = false, now = null }: Props = $props();

	const WEEKDAYS: Day[] = ['monday', 'tuesday', 'wednesday', 'thursday', 'friday'];

	const badHours = $derived(overlaps(hours));
	const badBreaks = $derived(overlaps(breaks));

	function list(kind: 'hours' | 'breaks') {
		return kind === 'hours' ? hours : breaks;
	}
	function set(kind: 'hours' | 'breaks', next: ScheduleRange[]) {
		if (kind === 'hours') hours = sortWeek(next);
		else breaks = sortWeek(next);
	}
	function change(kind: 'hours' | 'breaks', r: ScheduleRange, field: 'start' | 'end', value: string) {
		set(
			kind,
			list(kind).map((x) => (x === r ? { ...x, [field]: field === 'end' ? takenEnd(value) : value } : x))
		);
	}
	function add(kind: 'hours' | 'breaks', day: Day) {
		set(kind, [...list(kind), nextRange(list(kind), day, kind)]);
	}
	function remove(kind: 'hours' | 'breaks', r: ScheduleRange) {
		set(
			kind,
			list(kind).filter((x) => x !== r)
		);
	}
	function copy(day: Day, to: Day[]) {
		hours = copyDay(hours, day, to);
		breaks = copyDay(breaks, day, to);
	}
	function toggle(day: Day) {
		if (dayRanges(hours, day).length) clear(day);
		else add('hours', day);
	}
	function clear(day: Day) {
		hours = hours.filter((r) => r.day !== day);
		breaks = breaks.filter((r) => r.day !== day);
	}

	function problem(kind: 'hours' | 'breaks', r: ScheduleRange): string {
		const p = rangeProblem(r);
		if (p === 'format') return t('officehours.range_format');
		if (p === 'order') return t('officehours.range_order');
		const bad = kind === 'hours' ? badHours : badBreaks;
		return bad.has(list(kind).indexOf(r)) ? t('officehours.range_overlap') : '';
	}
</script>

{#snippet ranges(kind: 'hours' | 'breaks', day: Day)}
	<ul class={['ranges', `is-${kind}`]}>
		{#each dayRanges(list(kind), day) as r, i (kind + day + i)}
			{@const why = problem(kind, r)}
			<li class={['range', why && 'is-invalid']}>
				{#if kind === 'breaks'}<span class="range-kind">{t('officehours.break_word')}</span>{/if}
				<Input
					type="time"
					small
					class="time"
					value={r.start}
					{disabled}
					aria-label={t(kind === 'hours' ? 'officehours.open_from' : 'officehours.break_from', {
						day: t(DAY_KEY[day])
					})}
					aria-invalid={why ? true : undefined}
					onchange={(e) => change(kind, r, 'start', e.currentTarget.value)}
				/>
				<span class="dash">{t('officehours.range_to')}</span>
				<Input
					type="time"
					small
					class="time"
					value={shownEnd(r.end)}
					{disabled}
					aria-label={t(kind === 'hours' ? 'officehours.open_until' : 'officehours.break_until', {
						day: t(DAY_KEY[day])
					})}
					aria-invalid={why ? true : undefined}
					onchange={(e) => change(kind, r, 'end', e.currentTarget.value)}
				/>
				{#if !disabled}
					<IconButton
						icon={ICONS.delete}
						class="remove-range"
						label={t(kind === 'hours' ? 'officehours.remove_range' : 'officehours.remove_break', {
							day: t(DAY_KEY[day])
						})}
						onclick={() => remove(kind, r)}
					/>
				{/if}
				{#if why}<span class="why" role="alert">{why}</span>{/if}
			</li>
		{/each}
	</ul>
{/snippet}

{#snippet adds(day: Day)}
	<div class="adds">
		{#each ['hours', 'breaks'] as const as kind (kind)}
			<Button
				size="sm"
				variant="ghost"
				icon={ICONS.add}
				class={kind === 'hours' ? 'add-range' : 'add-break'}
				aria-label={t(kind === 'hours' ? 'officehours.add_range_to' : 'officehours.add_break_to', {
					day: t(DAY_KEY[day])
				})}
				onclick={() => add(kind, day)}
				>{t(kind === 'hours' ? 'officehours.add_range' : 'officehours.add_break')}</Button
			>
		{/each}
	</div>
{/snippet}

<div class="week-wrap">
	<table class="week">
		<caption class="sr-only">{t('officehours.week_caption')}</caption>
		<thead>
			<tr>
				<th scope="col">{t('officehours.day')}</th>
				<th scope="col">{t('officehours.open_col')}</th>
				<th scope="col">{t('officehours.hours')}</th>
				<th scope="col" class="col-bar">
					<span class="sr-only">{t('officehours.day_bar')}</span>
					<span class="ticks" aria-hidden="true"
						>{#each ['00:00', '06:00', '12:00', '18:00', '24:00'] as tick (tick)}<span>{tick}</span
							>{/each}</span
					>
				</th>
				{#if !disabled}<th scope="col"><span class="sr-only">{t('officehours.day_actions')}</span></th>{/if}
			</tr>
		</thead>
		<tbody>
			{#each DAYS as day (day)}
				{@const open = dayRanges(hours, day).length > 0}
				{@const today = now?.day === day}
				<tr data-day={day} class={[today && 'is-today']}>
					<th scope="row" class="day">
						{t(DAY_KEY[day])}{#if today}<span class="today">{t('officehours.today_mark')}</span>{/if}
					</th>
					<td class="col-open">
						<button
							type="button"
							class="toggle"
							role="switch"
							aria-checked={open}
							aria-label={t('officehours.day_open', { day: t(DAY_KEY[day]) })}
							{disabled}
							onclick={() => toggle(day)}
						>
							<span class="track" aria-hidden="true"></span>
						</button>
					</td>
					<td class="col-hours">
						{#if open}
							{@render ranges('hours', day)}
							{@render ranges('breaks', day)}
							{#if !disabled}{@render adds(day)}{/if}
						{:else}
							<span class="closed">{t('officehours.state_closed')}</span>
						{/if}
					</td>
					<td class="col-bar" aria-hidden="true">
						<span class="bar">
							{#each stretches(hours, breaks, day) as s, i (i)}
								<span
									class={['stretch', `is-${s.kind}`]}
									style:inset-inline-start="{s.left}%"
									style:width="{s.width}%"
								></span>
							{/each}
							{#if today && now}<span class="now" style:inset-inline-start="{(now.minutes / 1440) * 100}%"
								></span>{/if}
						</span>
					</td>
					{#if !disabled}
						<td class="actions">
							<MenuButton kebab label={t('officehours.day_menu', { day: t(DAY_KEY[day]) })}>
								<MenuItem icon={ICONS.copy} onselect={() => copy(day, WEEKDAYS)}
									>{t('officehours.copy_weekdays')}</MenuItem
								>
								<MenuItem icon={ICONS.duplicate} onselect={() => copy(day, [...DAYS])}
									>{t('officehours.copy_week')}</MenuItem
								>
								<MenuItem icon={ICONS.delete} danger onselect={() => clear(day)}
									>{t('officehours.clear_day')}</MenuItem
								>
							</MenuButton>
						</td>
					{/if}
				</tr>
			{/each}
		</tbody>
	</table>
</div>

<style>
	.week-wrap {
		/* Positioned, so the hidden headings stay inside the scroll area
		   instead of widening the page on a phone. */
		position: relative;
		overflow-x: auto;
	}
	.week {
		width: 100%;
		border-collapse: collapse;
	}
	.week th,
	.week td {
		padding: 8px 8px 8px 0;
		border-block-end: 1px solid var(--np-line);
		text-align: start;
		vertical-align: middle;
	}
	.week thead th {
		padding-block: 0 8px;
		color: var(--np-ink-2);
		font-size: 11px;
		font-weight: 500;
	}
	.day {
		width: 9rem;
		font-size: 14px;
		font-weight: 500;
		white-space: nowrap;
	}
	.is-today .day {
		font-weight: 600;
	}
	.today {
		margin-inline-start: 4px;
		font-weight: 600;
	}
	.col-open {
		width: 56px;
	}
	.col-hours {
		width: 1%;
		min-width: 25rem;
		white-space: nowrap;
	}
	.closed {
		color: var(--np-ink-2);
		font-size: 14px;
	}
	.toggle {
		display: inline-flex;
		align-items: center;
		min-height: 32px;
		padding: 0;
		border: 0;
		background: none;
		cursor: pointer;
	}
	.toggle:disabled {
		cursor: default;
		opacity: 0.6;
	}
	.toggle:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: 2px;
		border-radius: var(--np-radius-round);
	}
	.track {
		display: flex;
		flex: none;
		width: 40px;
		height: 24px;
		padding: 2px;
		border: 1px solid var(--np-line-strong);
		border-radius: var(--np-radius-round);
		background: var(--np-bg);
		transition:
			background-color var(--np-motion-fill),
			border-color var(--np-motion-fill);
	}
	.track::before {
		content: '';
		width: 18px;
		height: 18px;
		border-radius: 50%;
		background: var(--np-ink-2);
		transition: transform var(--np-motion-fill) var(--np-ease-out);
	}
	.toggle[aria-checked='true'] .track {
		border-color: var(--np-ink);
		background: var(--np-ink);
	}
	.toggle[aria-checked='true'] .track::before {
		transform: translateX(16px);
		background: var(--np-inverse);
	}
	:global([dir='rtl']) .toggle[aria-checked='true'] .track::before {
		transform: translateX(-16px);
	}
	.col-bar {
		min-width: 12rem;
	}
	.ticks {
		display: flex;
		justify-content: space-between;
		font-variant-numeric: tabular-nums;
	}
	.bar {
		position: relative;
		display: block;
		height: 10px;
		border-radius: 5px;
		background: var(--np-fill);
	}
	.stretch {
		position: absolute;
		inset-block: 0;
		border-radius: 5px;
	}
	.stretch.is-open {
		background: var(--np-ink);
		opacity: 0.78;
	}
	.stretch.is-break {
		background: var(--np-fill);
		opacity: 1;
	}
	.now {
		position: absolute;
		inset-block: -4px;
		width: 2px;
		border-radius: 1px;
		background: var(--np-lime);
	}
	.ranges {
		display: grid;
		gap: var(--space-1);
		margin: 0;
		padding: 0;
		list-style: none;
	}
	.ranges.is-breaks:not(:empty) {
		margin-block-start: var(--space-1);
	}
	.adds {
		display: flex;
		gap: var(--space-1);
		margin-block-start: var(--space-1);
		margin-inline-start: -8px;
	}
	.range {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 8px;
	}
	.range :global(.time) {
		width: 7.5rem;
		font-variant-numeric: tabular-nums;
	}
	.range-kind {
		min-width: 3rem;
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.dash {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.why {
		flex-basis: 100%;
		white-space: normal;
		color: var(--danger);
		font-size: var(--text-sm);
	}
	.actions {
		width: 1%;
	}
	@media (max-width: 720px) {
		/* One day is a line with its name, its switch and its menu, and the
		   hours under it */
		.week thead {
			position: absolute;
			width: 1px;
			height: 1px;
			overflow: hidden;
			clip-path: inset(50%);
		}
		.week tr {
			display: grid;
			grid-template-columns: max-content auto minmax(0, 1fr) auto;
			column-gap: 8px;
			align-items: center;
			border-block-end: 1px solid var(--np-line);
		}
		.week th,
		.week td {
			display: block;
			border: 0;
		}
		.day {
			width: auto;
		}
		.col-bar {
			min-width: 0;
		}
		.range :global(.time) {
			width: 6.75rem;
		}
		.range-kind {
			min-width: 0;
		}
		.col-hours {
			grid-column: 1 / -1;
			grid-row: 2;
			width: auto;
			min-width: 0;
			padding-block-start: 0;
		}
	}
</style>
