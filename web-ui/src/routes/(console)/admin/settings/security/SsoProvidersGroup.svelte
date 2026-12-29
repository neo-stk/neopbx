<!--
  Single sign-on (OpenID Connect) providers inside Settings > Sign-in and security.
  Requires integration.view; Add/Edit/Remove require integration.edit.
  Step-up dialogs are hosted once on the parent section page.
  Under the list, a row for each provider whose last sign-in carried no
  auth_time: confirmations through it cannot work until it sends one.
-->
<script lang="ts">
	import { untrack } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import { deleteOidcProvider, listOidcProviders, type OidcProvider } from '#lib/api/identity.ts';
	import { pluralKey, t } from '#lib/i18n/i18n.svelte.ts';
	import ProviderSheet from '#lib/identity/ProviderSheet.svelte';
	import { authTimeNote, providerCheckHref } from '#lib/identity/identity.ts';
	import Notice from '#lib/ui/Notice.svelte';
	import { failureText, withStepUp } from '#lib/people/step-up.svelte.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import CountLine from '#lib/ui/CountLine.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import ListRow from '#lib/ui/ListRow.svelte';
	import RowList from '#lib/ui/RowList.svelte';
	import States from '#lib/ui/States.svelte';
	import Status from '#lib/ui/Status.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import SettingsGroup from '#lib/ui/settings/SettingsGroup.svelte';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	let { canEdit }: { canEdit: boolean } = $props();

	let rows = $state.raw<OidcProvider[]>([]);
	let loading = $state(true);
	let loadError = $state<string | null>(null);
	let generation = 0;

	async function load() {
		const gen = ++generation;
		loading = true;
		try {
			const page = await listOidcProviders({ limit: 100, offset: 0 });
			if (gen !== generation) return;
			rows = page.items;
			loadError = null;
		} catch (err) {
			if (gen !== generation) return;
			loadError = err instanceof ApiError && err.status === 403 ? err.message : t('identity.list_failed');
		} finally {
			if (gen === generation) loading = false;
		}
	}

	$effect(() => {
		untrack(() => void load());
	});

	let editing = $state<OidcProvider | null | undefined>(undefined);

	function saved(p: OidcProvider) {
		toast.success(t('identity.saved_named', { name: p.name }));
		void load();
	}

	async function remove(p: OidcProvider) {
		const ok = await confirm({
			title: t('identity.remove_title'),
			message: t('identity.remove_confirm', { name: p.name }),
			confirmLabel: t('identity.remove'),
			confirmIcon: ICONS.delete,
			danger: true
		});
		if (!ok) return;
		try {
			await withStepUp(() => deleteOidcProvider(p.id));
			toast.success(t('identity.removed_named', { name: p.name }));
			void load();
		} catch (err) {
			const message = failureText(err, t('identity.remove_failed'));
			if (message) toast.error(message);
		}
	}
</script>

<SettingsGroup id="sso-directory" title={t('settings.tab_sso')} level={3}>
	{#snippet actions()}
		{#if canEdit && session.isOwner}
			<Button class="add-provider" size="sm" icon={ICONS.add} onclick={() => (editing = null)}
				>{t('identity.add_provider')}</Button
			>
		{/if}
	{/snippet}
	<div id="sso-title" class="group-body">
		{#if loadError}
			<States kind="error" message={loadError} onretry={() => void load()} />
		{:else if loading && !rows.length}
			<States kind="loading" message={t('identity.loading')} />
		{:else}
			<RowList label={t('identity.providers_title')}>
				{#each rows as p (p.id)}
					<ListRow title={p.name} onclick={canEdit ? () => (editing = p) : undefined}>
						{#snippet sub()}<span class="mono">{p.issuer_url}</span>,
							<CountLine
								text={t(pluralKey('identity.accounts_one', 'identity.accounts_other', p.linked_accounts))}
								values={{ count: p.linked_accounts }}
							/>{/snippet}
						{#snippet end()}<Status
								tone={p.enabled ? 'good' : 'neutral'}
								label={p.enabled ? t('identity.state_on') : t('identity.state_off')}
							/>{/snippet}
						{#snippet actions()}
							{#if canEdit}
								<MenuButton kebab label={t('identity.actions_for', { name: p.name })}>
									<MenuItem icon={ICONS.edit} onselect={() => (editing = p)}>{t('identity.edit')}</MenuItem>
									<MenuItem class="act-remove" icon={ICONS.delete} danger onselect={() => void remove(p)}
										>{t('identity.remove_menu')}</MenuItem
									>
								</MenuButton>
							{/if}
						{/snippet}
					</ListRow>
				{:else}
					<ListRow empty title={t('identity.providers_empty')} />
				{/each}
			</RowList>
			{#each rows as p (p.id)}
				{@const note = p.auth_time_claim === 'missing' ? authTimeNote(p, p.kind, p.name) : null}
				{#if note}
					<Notice class="auth-time-row" tone="warning">
						{t(note.key, { name: note.name })}
						<a href={providerCheckHref(note.kind)} target="_blank" rel="noopener noreferrer"
							>{t('identity.auth_time_how')}</a
						>
					</Notice>
				{/if}
			{/each}
		{/if}
	</div>
</SettingsGroup>

{#if editing !== undefined}
	<ProviderSheet
		provider={editing}
		onclose={() => (editing = undefined)}
		onsaved={saved}
		oniconchange={(id, icon) => (rows = rows.map((row) => (row.id === id ? { ...row, ...icon } : row)))}
	/>
{/if}

<style>
</style>
