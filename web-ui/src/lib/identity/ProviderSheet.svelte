<!--
  Add or change an OpenID Connect provider (integration.edit): what the
  provider gave (issuer, client ID and secret), the callback address to
  register there, who gets an account and how a person's groups become
  roles, and under Advanced the scopes, PKCE, claims, typed endpoints and
  the private networks the server may reach the provider in.

  The client secret is write-only: the server only says whether one is
  stored. Typing one replaces it; Remove the stored secret sends ''.
  Test discovery reads the issuer's discovery document and keys with the
  values on the sheet, saved or not. Under it the sheet says when
  confirmations through the provider cannot work: the last sign-in's ID
  token carried no auth_time, or the issuer is Microsoft Entra ID, which
  sends it only once the optional claim is added (#1409). Saving asks for the password again
  when the server wants a step-up (withStepUp, StepUpHost on the page).
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		accountsStopping,
		createOidcProvider,
		discoverOidc,
		getOidcRedirectUrl,
		removeOidcProviderIcon,
		setOidcProviderIcon,
		updateOidcProvider,
		type OidcProvider,
		type OidcProviderIcon
	} from '#lib/api/identity.ts';
	import { formatNumber } from '#lib/i18n/format.ts';
	import { t, tn } from '#lib/i18n/i18n.svelte.ts';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Checkbox from '#lib/ui/Checkbox.svelte';
	import Disclosure from '#lib/ui/Disclosure.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FilePicker from '#lib/ui/FilePicker.svelte';
	import FormSection from '#lib/ui/FormSection.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import Select from '#lib/ui/Select.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import Switch from '#lib/ui/Switch.svelte';
	import ValueCopy from '#lib/ui/ValueCopy.svelte';
	import ListEditor from '#lib/ui/settings/ListEditor.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { FormError, createForm } from '#lib/ui/form.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';
	import GroupMapEditor from './GroupMapEditor.svelte';
	import { choices } from './choices.svelte.ts';
	import Notice from '#lib/ui/Notice.svelte';
	import {
		authTimeNote,
		fieldOfCode,
		providerCheckHref,
		networkProblem,
		providerBody,
		providerProblems,
		providerValues,
		type ProviderValues
	} from './identity.ts';

	interface Props {
		/** The provider to change; null adds one */
		provider: OidcProvider | null;
		onclose: () => void;
		onsaved: (p: OidcProvider) => void;
		oniconchange?: (id: string, icon: OidcProviderIcon) => void;
	}

	let { provider, onclose, onsaved, oniconchange }: Props = $props();

	const editing = untrack(() => provider);
	/** Sign-ins go to these addresses, so only an owner changes them */
	const locked = $derived(!session.isOwner);
	/** So does how groups are read while a group gives a system role */
	const groupsLocked = $derived(locked && !!editing?.group_map.some((r) => !r.department_id));
	const loaded = editing ? providerValues(editing, '') : null;
	// A new provider: the address the server answers, on the console
	// address when one is set (#236)
	let callback = $state(editing?.redirect_url ?? '');
	if (!editing) {
		getOidcRedirectUrl()
			.then((u) => (callback = u))
			.catch(() => (callback = `${location.origin}/api/auth/oidc/callback`));
	}

	const form = createForm<ProviderValues>({
		initial: providerValues(editing, ''),
		validate: (v) => {
			const out: Record<string, string> = {};
			for (const [field, key] of Object.entries(providerProblems(v))) if (key) out[field] = t(key);
			return out;
		},
		submit: async (v) => {
			const body = providerBody(v, loaded, choices.systemRoles);
			try {
				const saved = await withStepUp(() =>
					editing ? updateOidcProvider(editing.id, body) : createOidcProvider(body)
				);
				onsaved(saved);
				onclose();
			} catch (err) {
				const message = failureText(err, t('identity.save_failed'));
				if (message === null) return;
				const field = err instanceof ApiError ? fieldOfCode(err.code ?? undefined) : null;
				throw new FormError(message, field ?? undefined);
			}
		}
	});

	/** How many accounts the days on the sheet stop as soon as they are saved (#1109) */
	let stopping = $state(0);
	let stoppingError = $state('');
	$effect(() => {
		const days = Number(form.values.fresh_sign_in_days);
		stopping = 0;
		stoppingError = '';
		if (!editing || !Number.isInteger(days) || days < 1 || days > 3650 || days === editing.fresh_sign_in_days)
			return;
		const id = editing.id;
		const gone = new AbortController();
		const wait = setTimeout(() => {
			accountsStopping(id, days, gone.signal).then(
				(n) => {
					if (!gone.signal.aborted) stopping = n;
				},
				(err: unknown) => {
					if (!gone.signal.aborted)
						stoppingError = failureText(err, t('identity.accounts_stopping_failed')) ?? '';
				}
			);
		}, 300);
		return () => {
			clearTimeout(wait);
			gone.abort();
		};
	});

	let iconURL = $state(editing?.icon_url ?? '');
	let iconBusy = $state(false);
	let imageStatus = $state<{ text: string; tone: 'ok' | 'error' }>({ text: '', tone: 'ok' });

	async function changeIcon(file?: File) {
		if (!editing || iconBusy) return;
		const id = editing.id;
		iconBusy = true;
		imageStatus = { text: '', tone: 'ok' };
		try {
			const icon = await withStepUp(async () => {
				if (file) return setOidcProviderIcon(id, file);
				await removeOidcProviderIcon(id);
				return { icon_set: false, icon_url: '' };
			});
			iconURL = icon.icon_url;
			oniconchange?.(id, icon);
			imageStatus = { text: t(file ? 'identity.icon_saved' : 'identity.icon_removed'), tone: 'ok' };
		} catch (err) {
			imageStatus = { text: failureText(err, t('identity.icon_failed')) ?? '', tone: 'error' };
		} finally {
			iconBusy = false;
		}
	}

	function pickIcon(input: HTMLInputElement) {
		const file = input.files?.[0];
		input.value = '';
		if (file) void changeIcon(file);
	}

	async function removeIcon() {
		if (
			await confirm({
				title: t('identity.icon_remove_confirm'),
				confirmLabel: t('identity.remove'),
				confirmIcon: ICONS.delete,
				danger: true
			})
		)
			await changeIcon();
	}

	let ready = $state(choices.loaded);
	let loadError = $state('');
	$effect(() => {
		if (choices.loaded) return;
		untrack(() =>
			choices.load().then(
				() => {
					if (!editing && !form.values.default_department_id)
						form.values.default_department_id = choices.defaultDepartment;
					ready = true;
				},
				(err: unknown) => (loadError = failureText(err, t('identity.load_failed')) ?? '')
			)
		);
	});
	$effect(() => {
		if (ready && !editing && !form.values.default_department_id)
			untrack(() => (form.values.default_department_id = choices.defaultDepartment));
	});

	let test = $state<{ message: string; tone: 'neutral' | 'ok' | 'error' }>({ message: '', tone: 'neutral' });
	let testing = $state(false);
	/** The kind Test discovery found for the issuer on the sheet; null before a test */
	let testedKind = $state<string | null>(null);
	/** The issuer the test asked: what it found counts while the field still has it */
	let testedIssuer = $state('');
	const testCounts = $derived(testedIssuer === form.values.issuer_url.trim());
	const kind = $derived(
		(testCounts ? testedKind : null) ??
			(editing?.issuer_url === form.values.issuer_url.trim() ? editing.kind : '')
	);
	/** What the sheet says of auth_time, if anything (authTimeNote in identity.ts) */
	const authTime = $derived(
		authTimeNote(editing, kind, form.values.name.trim() || editing?.name || 'Microsoft Entra ID')
	);

	async function runTest() {
		if (testing) return;
		const v = form.values;
		testedIssuer = v.issuer_url.trim();
		if (!testedIssuer) {
			test = { message: t('identity.url_required'), tone: 'error' };
			document.getElementById('provider-issuer')?.focus();
			return;
		}
		testing = true;
		testedKind = null;
		test = { message: t('identity.testing'), tone: 'neutral' };
		try {
			const r = await discoverOidc({
				issuer_url: testedIssuer,
				allowed_networks: v.allowed_networks.map((n) => n.trim()).filter(Boolean),
				authorization_url: v.authorization_url.trim(),
				token_url: v.token_url.trim(),
				userinfo_url: v.userinfo_url.trim(),
				jwks_url: v.jwks_url.trim(),
				end_session_url: v.end_session_url.trim()
			});
			test = {
				message: t('identity.discovery_ok', { keys: formatNumber(r.signing_keys), issuer: r.issuer }),
				tone: 'ok'
			};
			testedKind = r.asks_auth_time ? '' : r.kind;
		} catch (err) {
			test = { message: failureText(err, t('identity.discovery_failed')) ?? '', tone: 'error' };
		} finally {
			testing = false;
		}
	}
</script>

<Sheet
	class="provider-sheet"
	wide
	title={editing ? t('identity.edit_provider') : t('identity.add_provider')}
	subtitle={editing?.name}
	status={form.status.message}
	statusTone={form.status.state === 'error' ? 'error' : 'neutral'}
	beforeclose={() => !form.busy && !iconBusy}
	{onclose}
>
	<form id={form.id} onsubmit={form.onsubmit} novalidate>
		<FormSection title={t('identity.section_provider')}>
			<p class="note">{t('identity.provider_note')}</p>
			{#if locked}<Notice message={t('api_errors.owner_only_setting')} />{/if}
			<Field label={t('identity.name')} hint={t('identity.name_hint')} error={form.errors.name} required>
				{#snippet children(f)}<Input
						{...f}
						data-autofocus
						maxlength={80}
						bind:value={form.values.name}
					/>{/snippet}
			</Field>
			{#if editing}
				<Field label={t('identity.icon')} hint={t('identity.icon_hint')}>
					{#snippet children(f)}
						<div class="icon-actions">
							{#if iconURL}
								<img class="icon-preview" src={iconURL} alt={t('identity.icon_preview')} />
							{/if}
							<FilePicker
								id={f.id}
								describedby={f.describedby}
								accept="image/svg+xml,image/png,image/webp,.svg,.png,.webp"
								disabled={iconBusy || form.busy}
								bind:files={() => null, () => undefined}
								onchange={(e) => pickIcon(e.currentTarget)}
							/>
							{#if iconURL}
								<Button
									variant="danger-quiet"
									icon={ICONS.delete}
									disabled={iconBusy || form.busy}
									onclick={() => void removeIcon()}>{t('identity.icon_remove')}</Button
								>
							{/if}
						</div>
						<FormStatus message={imageStatus.text} tone={imageStatus.tone} />
					{/snippet}
				</Field>
			{/if}
			<Field
				id="provider-issuer"
				label={t('identity.issuer_url')}
				hint={t('identity.issuer_hint')}
				error={form.errors.issuer_url}
				required
			>
				{#snippet children(f)}<Input
						{...f}
						type="url"
						inputmode="url"
						class="mono"
						spellcheck={false}
						autocomplete="off"
						disabled={locked}
						bind:value={form.values.issuer_url}
					/>{/snippet}
			</Field>
			<div class="test-line">
				<Button size="sm" icon={ICONS.refresh} busy={testing} onclick={() => void runTest()}
					>{t('identity.test_discovery')}</Button
				>
				<FormStatus message={testCounts ? test.message : ''} tone={test.tone} />
			</div>
			{#if authTime}
				<Notice class="auth-time-note" tone={authTime.missing ? 'warning' : 'info'}>
					{t(authTime.key, { name: authTime.name })}
					<a href={providerCheckHref(authTime.kind)} target="_blank" rel="noopener noreferrer"
						>{t('identity.auth_time_how')}</a
					>
				</Notice>
			{/if}
			<Field label={t('identity.client_id')} error={form.errors.client_id} required>
				{#snippet children(f)}<Input
						{...f}
						class="mono"
						spellcheck={false}
						autocomplete="off"
						bind:value={form.values.client_id}
					/>{/snippet}
			</Field>
			<Field
				label={t('identity.client_secret')}
				hint={editing?.client_secret_set ? t('identity.secret_set_hint') : t('identity.secret_hint')}
			>
				{#snippet children(f)}<Input
						{...f}
						type="password"
						autocomplete="new-password"
						disabled={form.values.remove_secret}
						bind:value={form.values.client_secret}
					/>{/snippet}
			</Field>
			{#if editing?.client_secret_set}
				<Checkbox label={t('identity.remove_secret')} bind:checked={form.values.remove_secret} />
			{/if}
			<div class="callback">
				<span class="callback-label">{t('identity.redirect_url')}</span>
				{#if callback}<ValueCopy value={callback} label={t('identity.redirect_url')} />{/if}
				<p class="note">{t('identity.redirect_hint')}</p>
			</div>
			{#if editing}
				<div class="callback">
					<span class="callback-label">{t('identity.backchannel_logout_url')}</span>
					<ValueCopy value={editing.backchannel_logout_url} label={t('identity.backchannel_logout_url')} />
					<p class="note">{t('identity.backchannel_logout_hint')}</p>
				</div>
			{/if}
		</FormSection>

		<FormSection title={t('identity.section_accounts')}>
			<Switch
				label={t('identity.enabled')}
				hint={t('identity.enabled_hint')}
				bind:checked={form.values.enabled}
			/>
			<Switch
				label={t('identity.auto_provision')}
				hint={t('identity.auto_provision_hint')}
				bind:checked={form.values.auto_provision}
			/>
			<Switch
				label={t('identity.link_by_email')}
				hint={t('identity.link_by_email_hint')}
				bind:checked={form.values.link_by_email}
			/>
			<Switch
				label={t('identity.sign_out_at_provider')}
				hint={t('identity.sign_out_at_provider_hint')}
				bind:checked={form.values.sign_out_at_provider}
			/>
			<Field
				label={t('identity.fresh_sign_in_days')}
				hint={t('identity.fresh_sign_in_days_hint')}
				error={form.errors.fresh_sign_in_days}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={0}
						max={3650}
						bind:value={form.values.fresh_sign_in_days}
					/>{/snippet}
			</Field>
			<FormStatus
				message={stoppingError ||
					(stopping > 0
						? tn('identity.accounts_stopping_one', 'identity.accounts_stopping_other', stopping)
						: '')}
				tone={stoppingError ? 'error' : 'neutral'}
			/>
			<Field
				label={t('identity.refresh_check_hours')}
				hint={t('identity.refresh_check_hours_hint')}
				error={form.errors.refresh_check_hours}
				width="short"
			>
				{#snippet children(f)}<Input
						{...f}
						type="number"
						min={0}
						max={168}
						bind:value={form.values.refresh_check_hours}
					/>{/snippet}
			</Field>
			{#if editing?.refresh_token_sent === 'missing'}
				<Notice tone="warning" message={t('identity.refresh_token_missing', { name: editing.name })} />
			{/if}
		</FormSection>

		<FormSection title={t('identity.section_roles')}>
			<p class="note">{t('identity.roles_note')}</p>
			{#if loadError}
				<p class="error" role="alert">{loadError}</p>
			{:else if ready}
				<Field
					label={t('identity.default_department')}
					error={form.errors.default_department_id}
					width="medium"
				>
					{#snippet children(f)}<Select
							{...f}
							options={choices.departmentOptions}
							bind:value={form.values.default_department_id}
						/>{/snippet}
				</Field>
				<Field
					label={t('identity.default_role')}
					hint={t('identity.default_role_hint')}
					error={form.errors.default_role}
					width="medium"
				>
					{#snippet children(f)}<Select
							{...f}
							options={choices.defaultRoles}
							bind:value={form.values.default_role}
						/>{/snippet}
				</Field>
				<Field
					label={t('identity.claim_groups')}
					hint={groupsLocked ? t('api_errors.owner_only_setting') : t('identity.claim_groups_hint')}
					error={form.errors.claim_groups}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							disabled={groupsLocked}
							bind:value={form.values.claim_groups}
						/>{/snippet}
				</Field>
				<div class="map">
					<span class="map-label" id="provider-map-label">{t('identity.group_map')}</span>
					<p class="note" id="provider-map-hint">{t('identity.group_map_hint')}</p>
					<GroupMapEditor
						id="provider-map"
						rows={form.values.group_map}
						roles={choices.roles}
						departments={choices.departmentOptions}
						systemRoles={choices.systemRoles}
						describedby="provider-map-label provider-map-hint"
						onchange={(rows) => (form.values.group_map = rows)}
					/>
					{#if form.errors.group_map}<p class="error" role="alert">{form.errors.group_map}</p>{/if}
				</div>
			{/if}
		</FormSection>

		<Disclosure title={t('identity.advanced')} level={3}>
			<div class="advanced">
				<Field label={t('identity.scopes')} hint={t('identity.scopes_hint')} error={form.errors.scopes}>
					{#snippet children(f)}<Input
							{...f}
							class="mono"
							spellcheck={false}
							bind:value={form.values.scopes}
						/>{/snippet}
				</Field>
				<Switch
					label={t('identity.use_pkce')}
					hint={t('identity.use_pkce_hint')}
					bind:checked={form.values.use_pkce}
				/>
				{#each [['claim_username', 'identity.claim_username'], ['claim_email', 'identity.claim_email'], ['claim_name', 'identity.claim_name']] as const as [field, label] (field)}
					<Field label={t(label)} error={form.errors[field]} width="medium">
						{#snippet children(f)}<Input
								{...f}
								class="mono"
								spellcheck={false}
								bind:value={form.values[field]}
							/>{/snippet}
					</Field>
				{/each}
				<p class="note">{t('identity.endpoints_note')}</p>
				{#each [['authorization_url', 'identity.authorization_url'], ['token_url', 'identity.token_url'], ['userinfo_url', 'identity.userinfo_url'], ['jwks_url', 'identity.jwks_url'], ['end_session_url', 'identity.end_session_url']] as const as [field, label] (field)}
					<Field label={t(label)} error={form.errors[field]}>
						{#snippet children(f)}<Input
								{...f}
								type="url"
								inputmode="url"
								class="mono"
								spellcheck={false}
								autocomplete="off"
								disabled={locked}
								bind:value={form.values[field]}
							/>{/snippet}
					</Field>
				{/each}
				<div class="map">
					<span class="map-label" id="provider-networks-label">{t('identity.allowed_networks')}</span>
					<p class="note" id="provider-networks-hint">{t('identity.allowed_networks_hint')}</p>
					<ListEditor
						id="provider-networks"
						describedby="provider-networks-label provider-networks-hint"
						items={form.values.allowed_networks}
						onchange={(items) => (form.values.allowed_networks = items)}
						itemLabel={(n) => t('identity.network_n', { n: formatNumber(n) })}
						check={(s) => (networkProblem(s) ? t(networkProblem(s)) : '')}
						addLabel={t('identity.network_add')}
					/>
					{#if form.errors.allowed_networks}<p class="error" role="alert">
							{form.errors.allowed_networks}
						</p>{/if}
				</div>
			</div>
		</Disclosure>
	</form>
	{#snippet footer()}
		<Button class="sheet-footer-start" disabled={iconBusy} onclick={onclose}>{t('common.cancel')}</Button>
		<Button variant="primary" type="submit" form={form.id} disabled={iconBusy} busy={form.busy}
			>{editing ? t('identity.save') : t('identity.add')}</Button
		>
	{/snippet}
</Sheet>

<style>
	.icon-actions {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
	}
	.icon-preview {
		inline-size: var(--space-5);
		block-size: var(--space-5);
		object-fit: contain;
	}
	.note {
		margin: 0 0 var(--space-3);
		max-width: var(--measure);
		color: var(--text-muted);
		font-size: var(--text-sm);
	}
	.error {
		margin: var(--space-1) 0 0;
		color: var(--danger);
		font-size: var(--text-sm);
	}
	.test-line {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: var(--space-2);
		margin-block-end: var(--space-4);
	}
	.test-line :global(.form-status:empty) {
		display: none;
	}
	.callback {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin-block-start: var(--space-3);
		overflow-wrap: anywhere;
	}
	.callback-label,
	.map-label {
		font-weight: var(--strong);
	}
	.callback .note {
		margin: 0;
	}
	.map {
		display: flex;
		flex-direction: column;
		gap: var(--space-1);
		margin-block-start: var(--space-3);
	}
	.map .note {
		margin: 0 0 var(--space-2);
	}
	.advanced {
		display: flex;
		flex-direction: column;
		gap: var(--space-3);
		padding-block: var(--space-3);
	}
	@media (pointer: coarse) {
		.test-line :global(.btn) {
			min-height: 44px;
		}
	}
</style>
