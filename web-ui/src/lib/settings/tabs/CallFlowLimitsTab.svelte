<!--
  Settings › Server › Calling, under More (server.config): the five limits
  on what call flows send across calls (decision P99): texts and mails per
  flow and hour and per recipient and day in a department, and team chat
  posts and webhook events together per flow and hour (GET and PATCH
  /api/call-flows/settings, docs/call-flows.md). Each is a whole number
  from 1 to 10,000. Every message a flow tries counts, also one that is not
  delivered. A save needs a step-up and applies to the next message.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { getSettings, saveSettings, type Settings } from '#lib/api/callflows.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import SettingsMore from '#lib/settings/SettingsMore.svelte';
	import Input from '#lib/ui/Input.svelte';
	import States from '#lib/ui/States.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import SettingRow from '#lib/ui/settings/SettingRow.svelte';
	import SettingsBody from '#lib/ui/settings/SettingsBody.svelte';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { SettingsDraft, saveAndConfirm } from '#lib/ui/settings/draft.svelte.ts';
	import { LIMITS, MAX_LIMIT, limitOf, type LimitKey } from './call-flow-limits.ts';

	type Values = Record<LimitKey, string>;

	function valuesOf(s: Settings | null): Values {
		const out = {} as Values;
		for (const l of LIMITS) out[l.key] = String(s?.[l.key] ?? l.default);
		return out;
	}

	const draft = new SettingsDraft<Values>(
		valuesOf(null),
		Object.fromEntries(LIMITS.map((l) => [l.key, { label: t(l.label) }])) as Record<
			LimitKey,
			{ label: string }
		>
	);
	$effect(() => draft.track());

	let loaded = $state(false);
	let error = $state<string | null>(null);

	async function load() {
		try {
			draft.load(valuesOf(await getSettings()));
			loaded = true;
			error = null;
		} catch (err) {
			error = err instanceof Error && err.message ? err.message : t('settings.load_failed');
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	async function save() {
		await saveAndConfirm(draft, async (changes) => {
			const body: Partial<Settings> = {};
			for (const c of changes) {
				const n = limitOf(draft.values[c.field as LimitKey]);
				if (n === null) throw new Error(t('certs.fix_fields'));
				body[c.field as LimitKey] = n;
			}
			draft.load(valuesOf(await withStepUp(() => saveSettings(body))));
		});
	}
</script>

{#if error}
	<States kind="error" message={error} onretry={() => void load()} />
{:else if !loaded}
	<States kind="loading" />
{:else}
	<SettingsBody>
		<SettingsMore id="call-flow-limits-more" title={t('settings.call_flow_limits.more')}>
			<SettingsGroup
				id="call-flow-limits-group"
				title={t('settings.call_flow_limits.title')}
				facts
				description={t('settings.call_flow_limits.description')}
				consequence={t('settings.call_flow_limits.applies')}
			>
				{#each LIMITS as l (l.key)}
					<SettingRow
						id={`call-flow-${l.key}`}
						label={t(l.label)}
						help={t('settings.call_flow_limits.range', {
							default: formatNumber(l.default),
							max: formatNumber(MAX_LIMIT)
						})}
						changed={draft.isChanged(l.key)}
						error={limitOf(draft.values[l.key]) === null
							? t('settings.call_flow_limits.invalid', { max: formatNumber(MAX_LIMIT) })
							: ''}
					>
						{#snippet control(f)}
							<Input
								id={f.id}
								describedby={f.describedby}
								invalid={f.invalid}
								width="short"
								inputmode="numeric"
								value={draft.values[l.key]}
								oninput={(e) => draft.set(l.key, e.currentTarget.value)}
							/>
						{/snippet}
					</SettingRow>
				{/each}
			</SettingsGroup>
		</SettingsMore>
		{#snippet bar()}<ChangesBar {draft} onsave={save} />{/snippet}
	</SettingsBody>
	<StepUpHost />
{/if}
