<!--
  Add or change a lookup provider (integration.edit): the template it
  starts from (only when adding), its name and address, how the server
  signs in with the secret write-only (for OAuth 2 the client, its
  addresses and the redirect address to register there), the departments whose calls use it,
  private networks it may be in, the timeout and cache time, whether calls
  are logged there, and the mapping as JSON under Advanced. Saving may ask
  for the password again (step-up).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import type { Department } from '#lib/api/departments.ts';
	import {
		AUTH_KINDS,
		createLookupProvider,
		lookupRedirect,
		updateLookupProvider,
		type LookupProvider,
		type LookupTemplate
	} from '#lib/api/lookup.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import {
		AUTH_KEY,
		TEMPLATE_KEY,
		checkForm,
		formOf,
		mappingText,
		parseMapping,
		payloadOf,
		type ProviderForm
	} from '#lib/lookup/providers.ts';
	import { withStepUp } from '#lib/people/step-up.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Textarea from '#lib/ui/Textarea.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import { createForm } from '#lib/ui/form.svelte.ts';

	interface Props {
		provider?: LookupProvider | null;
		templates: readonly LookupTemplate[];
		departments: readonly Department[];
		onclose: () => void;
		onsaved: (p: LookupProvider) => void;
	}

	let { provider = null, templates, departments, onclose, onsaved }: Props = $props();

	const PROBLEM_KEY: Record<string, string> = {
		name_required: 'lookup.name_required',
		url_required: 'lookup.url_required',
		timeout_range: 'lookup.timeout_range',
		cache_range: 'lookup.cache_range',
		search_limit_range: 'lookup.search_limit_range',
		revoke_host: 'api_errors.lookup_oauth_revoke_url_invalid',
		mapping_json: 'lookup.mapping_json',
		secret_required: 'lookup.secret_required',
		client_id_required: 'identity.client_id_required',
		client_secret_required: 'lookup.oauth_client_secret_required'
	};

	const form = createForm<ProviderForm>({
		initial: untrack(() => formOf(provider, provider ? undefined : templates[0])),
		validate: (v) => {
			const p = checkForm(v, provider);
			const out: Partial<Record<keyof ProviderForm, string>> = {};
			for (const [k, code] of Object.entries(p)) out[k as keyof ProviderForm] = t(PROBLEM_KEY[code] ?? code);
			return out;
		},
		submit: async (v) => {
			const body = payloadOf(v, provider);
			const saved = provider
				? await withStepUp(() => updateLookupProvider(provider.id, body))
				: await withStepUp(() => createLookupProvider(body));
			onsaved(saved);
		}
	});

	const templateOptions = $derived([
		...templates.map((x) => ({ value: x.id, label: t(TEMPLATE_KEY[x.id] ?? x.id) })),
		{ value: 'custom', label: t('lookup.template_custom') }
	]);
	const authOptions = $derived(AUTH_KINDS.map((k) => ({ value: k, label: t(AUTH_KEY[k]) })));
	const oauth = $derived(form.values.auth_kind === 'oauth2');
	const inBrowser = $derived(oauth && form.values.oauth_grant === 'authorization_code');
	const grantOptions = $derived([
		{ value: 'authorization_code', label: t('lookup.oauth_grant_code') },
		{ value: 'client_credentials', label: t('lookup.oauth_grant_client') }
	]);
	const clientAuthOptions = $derived([
		{ value: 'basic', label: t('lookup.oauth_client_auth_basic') },
		{ value: 'body', label: t('lookup.oauth_client_auth_body') }
	]);

	/** The provider's own redirect address, or one made for a new provider */
	let redirectURL = $state(untrack(() => provider?.oauth?.redirect_url ?? ''));
	const oldRedirect = $derived(inBrowser && !!provider?.oauth?.old_redirect);
	$effect(() => {
		if (!inBrowser || untrack(() => redirectURL)) return;
		const ctrl = new AbortController();
		lookupRedirect(ctrl.signal).then(
			(r) => {
				redirectURL = r.redirect_url;
				form.values.oauth_redirect_key = r.redirect_key;
			},
			() => {}
		);
		return () => ctrl.abort();
	});

	const canSearch = $derived(!!parseMapping(form.values.mapping)?.search);
	const canJournal = $derived(!!parseMapping(form.values.mapping)?.journal);

	function pickTemplate(id: string) {
		const tpl = templates.find((x) => x.id === id);
		form.values.template = id;
		form.values.auth_kind =
			(tpl?.auth_kind as ProviderForm['auth_kind'] | undefined) ?? form.values.auth_kind;
		form.values.auth_header = tpl?.auth_header ?? '';
		form.values.mapping = tpl ? mappingText(tpl.mapping) : form.values.mapping;
	}

	function toggleDept(id: string, on: boolean) {
		const rest = form.values.department_ids.filter((x) => x !== id);
		form.values.department_ids = on ? [...rest, id] : rest;
	}
</script>

<Sheet
	class="lookup-sheet"
	title={provider ? t('lookup.edit_title') : t('lookup.add_title')}
	subtitle={provider?.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		{#if !provider}
			<Field label={t('lookup.template')} hint={t('lookup.template_hint')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={templateOptions}
						value={form.values.template}
						onchange={(e) => pickTemplate(e.currentTarget.value)}
					/>{/snippet}
			</Field>
		{/if}
		<Field label={t('lookup.name')} hint={t('lookup.name_hint')} error={form.errors.name} required>
			{#snippet children(f)}<Input
					{...f}
					data-autofocus
					maxlength={80}
					bind:value={form.values.name}
				/>{/snippet}
		</Field>
		<Field
			label={t('lookup.base_url')}
			hint={t('lookup.base_url_hint')}
			error={form.errors.base_url}
			required
		>
			{#snippet children(f)}<Input
					{...f}
					type="url"
					inputmode="url"
					spellcheck="false"
					bind:value={form.values.base_url}
				/>{/snippet}
		</Field>

		<FormSection title={t('lookup.signin')}>
			<Field label={t('lookup.auth_kind')} width="medium">
				{#snippet children(f)}<Select
						{...f}
						options={authOptions}
						bind:value={form.values.auth_kind}
					/>{/snippet}
			</Field>
			{#if form.values.auth_kind === 'api_key'}
				<Field label={t('lookup.auth_header')} hint={t('lookup.auth_header_hint')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							spellcheck="false"
							bind:value={form.values.auth_header}
						/>{/snippet}
				</Field>
				{#if !form.values.auth_header.trim()}
					<Field label={t('lookup.auth_query')} width="medium">
						{#snippet children(f)}<Input
								{...f}
								spellcheck="false"
								bind:value={form.values.auth_query}
							/>{/snippet}
					</Field>
				{/if}
			{/if}
			{#if form.values.auth_kind === 'basic'}
				<Field label={t('lookup.auth_username')} width="medium">
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							bind:value={form.values.auth_username}
						/>{/snippet}
				</Field>
			{/if}
			{#if oauth}
				<Field label={t('lookup.oauth_grant')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={grantOptions}
							bind:value={form.values.oauth_grant}
						/>{/snippet}
				</Field>
				{#if inBrowser}
					<div class="redirect">
						<span class="redirect-label">{t('identity.redirect_url')}</span>
						{#if redirectURL}<ValueCopy value={redirectURL} label={t('identity.redirect_url')} />{/if}
						<p class="note">
							{t(oldRedirect ? 'lookup.old_redirect_hint' : 'identity.redirect_hint')}
						</p>
						{#if oldRedirect}
							<Checkbox
								label={t('lookup.old_redirect_done')}
								checked={!form.values.oauth_old_redirect}
								onchange={(e) => (form.values.oauth_old_redirect = !e.currentTarget.checked)}
							/>
						{/if}
					</div>
				{/if}
				<Field label={t('identity.client_id')} error={form.errors.oauth_client_id} required>
					{#snippet children(f)}<Input
							{...f}
							autocomplete="off"
							spellcheck="false"
							bind:value={form.values.oauth_client_id}
						/>{/snippet}
				</Field>
			{/if}
			{#if form.values.auth_kind !== 'none'}
				<Field
					label={oauth ? t('identity.client_secret') : t('lookup.secret')}
					hint={provider?.secret_set
						? t('lookup.secret_keep_hint')
						: oauth
							? t('identity.secret_hint')
							: t('lookup.secret_hint')}
					error={form.errors.secret}
				>
					{#snippet children(f)}<Input
							{...f}
							type="password"
							autocomplete="new-password"
							disabled={form.values.clear_secret}
							bind:value={form.values.secret}
						/>{/snippet}
				</Field>
				{#if provider?.secret_set}
					<Checkbox label={t('lookup.secret_clear')} bind:checked={form.values.clear_secret} />
				{/if}
			{/if}
			{#if oauth}
				{#if inBrowser}
					<Field label={t('identity.authorization_url')} error={form.errors.oauth_authorize_url} required>
						{#snippet children(f)}<Input
								{...f}
								type="url"
								inputmode="url"
								spellcheck="false"
								bind:value={form.values.oauth_authorize_url}
							/>{/snippet}
					</Field>
				{/if}
				<Field label={t('identity.token_url')} error={form.errors.oauth_token_url} required>
					{#snippet children(f)}<Input
							{...f}
							type="url"
							inputmode="url"
							spellcheck="false"
							bind:value={form.values.oauth_token_url}
						/>{/snippet}
				</Field>
				<Field label={t('identity.scopes')} hint={t('lookup.oauth_scopes_hint')}>
					{#snippet children(f)}<Input
							{...f}
							spellcheck="false"
							bind:value={form.values.oauth_scopes}
						/>{/snippet}
				</Field>
			{/if}
		</FormSection>

		<FormSection title={t('lookup.departments')}>
			<p class="note">{t('lookup.departments_hint')}</p>
			{#each departments as d (d.id)}
				<Checkbox
					label={d.name}
					checked={form.values.department_ids.includes(d.id)}
					onchange={(e) => toggleDept(d.id, e.currentTarget.checked)}
				/>
			{/each}
		</FormSection>

		<FormSection title={t('lookup.behaviour')}>
			<Field
				label={t('lookup.timeout_ms')}
				hint={t('lookup.timeout_hint')}
				error={form.errors.timeout_ms}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						inputmode="numeric"
						bind:value={form.values.timeout_ms}
					/>{/snippet}
			</Field>
			<Field
				label={t('lookup.cache_seconds')}
				hint={t('lookup.cache_hint')}
				error={form.errors.cache_seconds}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						inputmode="numeric"
						bind:value={form.values.cache_seconds}
					/>{/snippet}
			</Field>
			{#if canSearch}
				<Field
					label={t('lookup.search_limit')}
					hint={t('lookup.search_limit_hint')}
					error={form.errors.search_limit}
					width="short"
				>
					{#snippet children(f)}<Input
							{...f}
							type="number"
							inputmode="numeric"
							bind:value={form.values.search_limit}
						/>{/snippet}
				</Field>
			{/if}
			{#if canJournal}
				<Checkbox
					label={t('lookup.log_calls')}
					hint={t('lookup.log_calls_hint')}
					bind:checked={form.values.log_calls}
				/>
			{/if}
			<Checkbox
				label={t('lookup.enabled')}
				hint={t('lookup.enabled_hint')}
				bind:checked={form.values.enabled}
			/>
		</FormSection>

		<Disclosure title={t('lookup.advanced')} level={3}>
			{#if oauth}
				<Field label={t('lookup.oauth_client_auth')} width="medium">
					{#snippet children(f)}<Select
							{...f}
							options={clientAuthOptions}
							bind:value={form.values.oauth_client_auth}
						/>{/snippet}
				</Field>
				<Field
					label={t('identity.issuer_url')}
					hint={t('lookup.oauth_issuer_hint')}
					error={form.errors.oauth_issuer}
				>
					{#snippet children(f)}<Input
							{...f}
							type="url"
							inputmode="url"
							spellcheck="false"
							bind:value={form.values.oauth_issuer}
						/>{/snippet}
				</Field>
				<Field
					label={t('lookup.oauth_revoke_url')}
					hint={t('lookup.oauth_revoke_hint')}
					error={form.errors.oauth_revoke_url}
				>
					{#snippet children(f)}<Input
							{...f}
							type="url"
							inputmode="url"
							spellcheck="false"
							bind:value={form.values.oauth_revoke_url}
						/>{/snippet}
				</Field>
			{/if}
			<Field label={t('lookup.networks')} hint={t('lookup.networks_hint')}>
				{#snippet children(f)}<Textarea
						{...f}
						rows={3}
						spellcheck="false"
						bind:value={form.values.networks}
					/>{/snippet}
			</Field>
			<Field label={t('lookup.mapping')} hint={t('lookup.mapping_hint')} error={form.errors.mapping}>
				{#snippet children(f)}<Textarea
						{...f}
						class="mono"
						rows={14}
						spellcheck="false"
						bind:value={form.values.mapping}
					/>{/snippet}
			</Field>
		</Disclosure>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} busy={form.busy}
			>{provider ? t('lookup.save') : t('lookup.create')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.redirect {
		display: grid;
		/* A long address is cut, so its copy button stays in the column */
		grid-template-columns: minmax(0, 1fr);
		gap: var(--space-1);
		min-width: 0;
	}
	.redirect-label {
		font-weight: var(--strong);
	}
	.redirect .note {
		margin: 0;
	}
	.note {
		margin: 0 0 var(--space-3);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
</style>
