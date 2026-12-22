<!--
  The presence rules of a department, on its page: who may pick up calls
  that ring at its extensions, and which other departments also see its
  people's presence and may put them on BLF keys. department.edit changes
  them; department.view reads them. In multi-company mode a company keeps
  its presence to itself, so the shares are off. The save is a plain
  button: the department's page has its own primary action.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { allDepartments, type Department } from '#lib/api/departments.ts';
	import { getPresenceRules, updatePresenceRules, type PresenceRules } from '#lib/api/presence.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { joinParts } from '#lib/i18n/parts.ts';
	import { canWrite } from '#lib/state/session.svelte.ts';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Button from '#lib/ui/Button.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import States from '#lib/ui/States.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';
	import { sharesChanged, shareChoices } from './rules.ts';

	interface Props {
		department: Department;
		/** Multi-company mode is on, when known */
		multiCompany?: boolean;
	}

	let { department, multiCompany = false }: Props = $props();

	const canEdit = canWrite('department.edit');

	let rules = $state.raw<PresenceRules | null>(null);
	let others = $state.raw<Department[]>([]);
	let loadError = $state<string | null>(null);

	async function load() {
		try {
			const [r, all] = await Promise.all([getPresenceRules(department.id), allDepartments()]);
			rules = r;
			others = all.filter((d) => d.id !== department.id);
			form.reset({ pickup: r.pickup, shared_with: [...r.shared_with] });
			loadError = null;
		} catch (err) {
			loadError = err instanceof Error && err.message ? err.message : t('presence.rules_failed');
		}
	}

	$effect(() => {
		void department.id;
		untrack(() => void load());
	});

	const form = createForm({
		initial: { pickup: 'department' as string, shared_with: [] as string[] },
		submit: async (v) => {
			const body: { pickup: string; shared_with?: string[] } = { pickup: v.pickup };
			if (rules && sharesChanged(rules.shared_with, v.shared_with)) body.shared_with = v.shared_with;
			rules = await updatePresenceRules(department.id, body);
			return { pickup: rules.pickup, shared_with: [...rules.shared_with] };
		},
		savedMessage: t('presence.rules_saved')
	});

	const pickupChoices = $derived([
		{
			value: 'department',
			title: t('presence.pickup_department'),
			description: t('presence.pickup_department_hint')
		},
		{
			value: 'permission',
			title: t('presence.pickup_permission'),
			description: t('presence.pickup_permission_hint')
		}
	]);
	const shares = $derived(shareChoices(others, department));
	const sharedNames = $derived(
		joinParts(others.filter((d) => rules?.shared_with.includes(d.id)).map((d) => d.name))
	);
</script>

<section class="section presence-rules" id="presence" aria-labelledby="presence-rules-title">
	<h2 id="presence-rules-title">{t('presence.rules_title')}</h2>
	<p class="note">{t('presence.rules_description')}</p>
	{#if loadError}
		<States kind="error" message={loadError} onretry={() => void load()} />
	{:else if !rules}
		<States kind="loading" message={t('presence.rules_loading')} lines={2} />
	{:else if !canEdit}
		<Facts
			items={[
				{
					label: t('presence.pickup_title'),
					value:
						rules.pickup === 'permission' ? t('presence.pickup_permission') : t('presence.pickup_department')
				},
				{ label: t('presence.shared_title'), value: sharedNames, empty: t('presence.shared_none') }
			]}
		/>
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<FormSection title={t('presence.pickup_title')}>
				<ChoiceList
					class="pickup-rule"
					label={t('presence.pickup_title')}
					choices={pickupChoices}
					bind:value={form.values.pickup}
				/>
			</FormSection>
			<FormSection title={t('presence.shared_title')}>
				{#if multiCompany}
					<p class="note">{t('presence.shared_companies')}</p>
				{:else if !shares.length}
					<p class="note">{t('presence.shared_no_others')}</p>
				{:else}
					<p class="note">
						{department.published
							? t('presence.shared_published', { name: department.name })
							: t('presence.shared_hint', { name: department.name })}
					</p>
					<ChoiceList
						class="shared-with"
						type="checkbox"
						label={t('presence.shared_title')}
						choices={shares}
						bind:selected={form.values.shared_with}
					/>
				{/if}
			</FormSection>
			<div class="save">
				<Button type="submit" form={form.id} busy={form.busy} disabled={!form.dirty}
					>{t('presence.rules_save')}</Button
				>
				<FormStatus status={form.status} />
			</div>
		</form>
	{/if}
</section>

<style>
	.save {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2) var(--space-3);
		margin-block-start: var(--space-3);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
		max-width: var(--measure);
	}
</style>
