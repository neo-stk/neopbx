<!--
  New API token (token.create, in a browser session only, after a step-up
  the page's StepUpHost asks for). A name, what it
  may do (all of one's own permissions at every use, or the ones chosen
  here, grouped by area), read only, and when it ends. The answer carries
  the token once: the sheet then shows it with Copy and says that it will
  not be shown again; the server keeps only its hash.
-->
<script lang="ts">
	import { createToken, type TokenCreated } from '#lib/api/tokens.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { NO_SECTION_KEY, PERMISSION_KEY, PERMISSION_SECTION, SECTION_KEY } from '#lib/people/labels.ts';
	import { TOKEN_EXPIRY_DAYS, tokenExpiry } from '#lib/people/people.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import { can } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import ChoiceList from '#lib/ui/ChoiceList.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import ShowWhen from '#lib/ui/ShowWhen.svelte';
	import ValueField from '#lib/ui/ValueField.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	let { onclose, oncreated }: { onclose: () => void; oncreated: () => void } = $props();

	/** The permissions one holds, by area, in the order of the sections */
	const groups = $derived.by(() => {
		const order = [...Object.keys(SECTION_KEY), ''];
		const held = Object.keys(PERMISSION_KEY).filter((p) => can(p));
		return order
			.map((section) => ({
				section,
				permissions: held.filter((p) => (PERMISSION_SECTION[p] ?? '') === section)
			}))
			.filter((g) => g.permissions.length);
	});

	let created = $state.raw<TokenCreated | null>(null);

	const form = createForm({
		initial: {
			name: '',
			access: 'full' as 'full' | 'scoped',
			permissions: [] as string[],
			read_only: false,
			days: 90
		},
		validate: (v) => ({
			name: v.name.trim() ? undefined : t('tokens.name_required'),
			permissions:
				v.access === 'scoped' && !v.permissions.length ? t('tokens.permissions_required') : undefined
		}),
		submit: async (v) => {
			created = await withStepUp(() =>
				createToken({
					name: v.name.trim(),
					full: v.access === 'full',
					...(v.access === 'scoped' ? { permissions: v.permissions } : {}),
					read_only: v.read_only,
					expires_at: tokenExpiry(v.days, Date.now())
				})
			);
			oncreated();
		}
	});

	const accessChoices = $derived([
		{ value: 'full' as const, title: t('tokens.access_full'), description: t('tokens.access_full_hint') },
		{
			value: 'scoped' as const,
			title: t('tokens.access_scoped'),
			description: t('tokens.access_scoped_hint'),
			controls: 'token-permissions'
		}
	]);
	const expiryOptions = $derived(
		TOKEN_EXPIRY_DAYS.map((d) => ({
			value: d,
			label: d ? tn('tokens.days_one', 'tokens.days_other', d) : t('tokens.no_end')
		}))
	);

	function toggle(p: string, on: boolean) {
		const rest = form.values.permissions.filter((x) => x !== p);
		form.values.permissions = on ? [...rest, p] : rest;
	}
</script>

<Sheet
	class="token-sheet"
	title={created ? t('tokens.created_title') : t('tokens.create_title')}
	subtitle={created ? created.item.name : undefined}
	status={created ? undefined : form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	{#if created}
		<div class="secret">
			<Notice tone="warning" role="status" message={t('tokens.secret_once')} />
			<ValueField value={created.token} label={t('tokens.secret_label')} />
			<p class="note">{t('tokens.secret_use')}</p>
		</div>
	{:else}
		<form id={form.id} onsubmit={form.onsubmit} novalidate>
			<Field label={t('tokens.name')} hint={t('tokens.name_hint')} error={form.errors.name} required>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						maxlength={100}
						bind:value={form.values.name}
					/>{/snippet}
			</Field>
			<FormSection title={t('tokens.access')}>
				<ChoiceList
					type="radio"
					label={t('tokens.access')}
					name="token-access"
					choices={accessChoices}
					bind:value={form.values.access}
				/>
				<ShowWhen id="token-permissions" when={form.values.access === 'scoped'}>
					<p class="note">
						{t('tokens.chosen', { count: formatNumber(form.values.permissions.length) })}
					</p>
					{#if form.errors.permissions}<p class="error" role="alert">{form.errors.permissions}</p>{/if}
					{#each groups as g (g.section)}
						<fieldset class="area">
							<legend>{g.section ? t(SECTION_KEY[g.section] ?? g.section) : t(NO_SECTION_KEY)}</legend>
							{#each g.permissions as p (p)}
								<Checkbox
									label={t(PERMISSION_KEY[p] ?? p)}
									checked={form.values.permissions.includes(p)}
									onchange={(e) => toggle(p, e.currentTarget.checked)}
								/>
							{/each}
						</fieldset>
					{/each}
				</ShowWhen>
				<Checkbox
					label={t('tokens.read_only')}
					hint={t('tokens.read_only_hint')}
					bind:checked={form.values.read_only}
				/>
			</FormSection>
			<FormSection title={t('tokens.expiry')}>
				<Field label={t('tokens.expires')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={expiryOptions}
							bind:value={form.values.days}
						/>{/snippet}
				</Field>
			</FormSection>
		</form>
	{/if}
	{#snippet footer()}
		{#if created}
			<Button variant="primary" onclick={onclose}>{t('tokens.done')}</Button>
		{:else}
			<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
			<Button variant="primary" type="submit" form={form.id} busy={form.busy}>{t('tokens.create')}</Button>
		{/if}
	{/snippet}
</Sheet>

<style>
	.secret {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		max-width: var(--measure);
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.secret .note {
		margin: 0;
	}
	.error {
		margin: 0 0 var(--space-3);
		color: var(--danger);
	}
	.area {
		min-width: 0;
		margin: 0 0 var(--space-4);
		padding: 0;
		border: 0;
	}
	.area legend {
		margin-bottom: var(--space-1);
		padding: 0;
		font-weight: var(--strong);
	}
</style>
