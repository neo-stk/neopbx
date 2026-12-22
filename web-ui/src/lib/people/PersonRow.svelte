<!--
  One person in the People list: the initials with a mark for what a caller
  meets now, the name and extension, a quiet line with the department and
  the devices (or which devices are offline, in amber), and at the end the
  state with the direct number or the role. The line never repeats the
  state. The row is one link to the person's page; actions, when given,
  are the row menu at its end, and select the checkbox before it, both
  outside the link (#1244).
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import type { Person } from '#lib/api/people.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { phoneText } from '#lib/i18n/phone.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import PersonMark from './PersonMark.svelte';
	import { deviceWords, markOf, personState } from './reach.ts';

	interface Props {
		person: Person;
		href: string;
		actions?: Snippet<[Person]>;
		/** The checkbox of a list whose rows can be selected */
		select?: Snippet<[Person]>;
	}

	let { person, href, actions, select }: Props = $props();

	const shown = $derived(personState(person));
	const warn = $derived(
		person.reach === 'unreachable' || person.reach === 'no_device' || person.reach === 'extension_off'
	);
	const department = $derived(
		person.extension?.department_name ?? person.user.memberships[0]?.department_name ?? ''
	);
	const sub = $derived.by(() => {
		const parts: string[] = [];
		if (department) parts.push(department);
		// No device, no extension and a switched-off extension are the state at the end already
		if (person.reach === 'unreachable') {
			const off = (person.devices ?? []).filter((d) => d.enabled);
			parts.push(
				off.length === 1
					? t('people.sub_device_offline', { device: t(deviceWords(off)[0] ?? 'own_devices.kind_other') })
					: t('people.sub_devices_offline')
			);
		} else if (person.reach !== 'no_device' && person.reach !== 'extension_off' && person.devices)
			parts.push(...deviceWords(person.devices).map((k) => t(k)));
		return joinParts(parts);
	});
	const meta = $derived(
		person.direct_numbers?.length
			? phoneText(person.direct_numbers[0] ?? '')
			: person.user.system_role_label || person.user.memberships[0]?.role_label || ''
	);
	const mark = $derived(markOf(person));
</script>

<li class={['person-row', actions && 'has-actions', select && 'has-select']}>
	{#if select}<span class="select">{@render select(person)}</span>{/if}
	<a class="row" {href}>
		<PersonMark name={person.user.display_name} {mark} id={person.user.id} />
		<span class="main">
			<span class="title-line">
				<span class="name">{person.user.display_name}</span>
				{#if person.extension}<span class="ext">{person.extension.number}</span>{/if}
			</span>
			{#if sub}<span class={['sub', warn && 'warn']}>{sub}</span>{/if}
		</span>
		<span class="end">
			<span class={['state', `is-${shown.tone}`, mark === 'live' && 'is-live']}>{t(shown.key)}</span>
			{#if meta}<span class="meta">{meta}</span>{/if}
		</span>
		{#if !actions}<Icon name="chevron_right" class="chev" />{/if}
	</a>
	{#if actions}<span class="actions">{@render actions(person)}</span>{/if}
</li>

<style>
	.person-row {
		display: block;
	}
	.person-row.has-actions {
		display: grid;
		grid-template-columns: minmax(0, 1fr) auto;
		align-items: center;
		border-bottom: 1px solid var(--np-line);
	}
	.person-row.has-actions .row {
		grid-template-columns: auto minmax(0, 1fr) auto;
		border-bottom: none;
	}
	.person-row.has-select {
		display: grid;
		grid-template-columns: 2.25rem minmax(0, 1fr);
		align-items: center;
		border-bottom: 1px solid var(--np-line);
	}
	.person-row.has-select.has-actions {
		grid-template-columns: 2.25rem minmax(0, 1fr) auto;
	}
	.person-row.has-select .row {
		border-bottom: none;
	}
	.select {
		display: flex;
		align-items: center;
		justify-content: center;
	}
	.actions {
		display: flex;
		align-items: center;
		padding: 0 4px;
	}
	.row {
		display: grid;
		grid-template-columns: auto minmax(0, 1fr) auto auto;
		align-items: center;
		gap: var(--np-space-3, 12px) 20px;
		min-height: 64px;
		padding: 12px 10px;
		border-bottom: 1px solid var(--np-line);
		color: var(--np-ink);
		text-decoration: none;
		transition: background-color var(--np-motion-fill, 0.12s);
	}
	.row:hover {
		background: var(--np-hover);
	}
	.row:focus-visible {
		outline: 2px solid var(--np-focus);
		outline-offset: -2px;
	}
	.main {
		display: grid;
		gap: 2px;
		min-width: 0;
	}
	.title-line {
		display: flex;
		align-items: baseline;
		gap: 10px;
		min-width: 0;
	}
	.name {
		overflow: hidden;
		color: var(--np-ink);
		font-size: 15px;
		font-weight: 500;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.ext,
	.meta {
		flex: none;
		color: var(--np-ink-2);
		font-size: 13px;
		font-variant-numeric: tabular-nums;
	}
	.sub {
		overflow: hidden;
		color: var(--np-ink-2);
		font-size: 13px;
		text-overflow: ellipsis;
		white-space: nowrap;
	}
	.sub.warn {
		color: var(--np-amber);
	}
	.end {
		display: flex;
		flex-direction: column;
		align-items: flex-end;
		gap: 2px;
		white-space: nowrap;
	}
	.state {
		color: var(--np-ink-2);
		font-size: 13px;
	}
	.state.is-good {
		color: var(--np-lime-ink);
		font-weight: 500;
	}
	.state.is-warning {
		color: var(--np-amber);
		font-weight: 500;
	}
	.state.is-live {
		color: var(--np-ink);
		font-weight: 500;
	}
	.row :global(.chev) {
		color: var(--np-ink-2);
	}
	@media (max-width: 640px) {
		.row,
		.person-row.has-actions .row {
			grid-template-columns: auto minmax(0, 1fr) auto;
			gap: 12px;
			padding: 12px 4px;
		}
		.row :global(.chev) {
			display: none;
		}
		.meta {
			display: none;
		}
	}
</style>
