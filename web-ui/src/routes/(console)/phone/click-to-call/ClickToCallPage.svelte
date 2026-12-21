<!--
  Click to call (/click-to-call, every signed-in person): pairs the NeoPBX
  browser extension and lists the browsers that are paired. The extension
  shows a code and opens this page; the person types the code, sees which
  browser asks and from where, and approves or denies. The extension then
  gets a token that only places calls from the person's own extension
  (docs/apps.md). A paired browser's access ends with End access…
-->
<script lang="ts">
	import { onMount, tick } from 'svelte';
	import { ApiError } from '#lib/api/client.ts';
	import {
		checkPairing,
		decidePairing,
		getClickToCallProfile,
		type ClickToCallPairing,
		type ClickToCallProfile
	} from '#lib/api/clicktocall.ts';
	import { listTokens, revokeToken, type Token } from '#lib/api/tokens.ts';
	import { browserName, isWholeCode, pairedBrowsers, typedCode } from '#lib/clicktocall/pairing.ts';
	import { t } from '#lib/i18n/i18n.svelte.ts';
	import { poll } from '#lib/state/live.ts';
	import { session } from '#lib/state/session.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Facts from '#lib/ui/Facts.svelte';
	import Field from '#lib/ui/Field.svelte';
	import FormStatus from '#lib/ui/FormStatus.svelte';
	import Input from '#lib/ui/Input.svelte';
	import MenuButton from '#lib/ui/MenuButton.svelte';
	import MenuItem from '#lib/ui/MenuItem.svelte';
	import Notice from '#lib/ui/Notice.svelte';
	import Table from '#lib/ui/Table.svelte';
	import Time from '#lib/ui/Time.svelte';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import type { Column } from '#lib/ui/table.ts';
	import { toast } from '#lib/ui/toasts.svelte.ts';
	import { ICONS } from '#lib/util/display.ts';

	let { inSettings = false }: { inSettings?: boolean } = $props();

	const message = (err: unknown, fallback: string) =>
		err instanceof ApiError && err.message ? err.message : t(fallback);

	let profile = $state.raw<ClickToCallProfile | null>(null);

	let code = $state('');
	let codeError = $state('');
	let checking = $state(false);
	let found = $state.raw<ClickToCallPairing | null>(null);
	let deciding = $state<'approve' | 'deny' | null>(null);
	let result = $state<{ tone: 'ok' | 'error' | 'neutral'; text: string } | null>(null);
	let codeInput = $state<HTMLInputElement | null>(null);
	// Each step replaces the one that held the focus: the focus moves on to it
	let questionEl = $state<HTMLElement | null>(null);
	let anotherEl = $state<HTMLElement | null>(null);

	let browsers = $state.raw<Token[]>([]);
	let listLoading = $state(true);
	let listError = $state<string | null>(null);

	async function loadBrowsers() {
		// Viewing as someone: their tokens are not the admin's to list (#1045)
		if (session.impersonation) {
			listLoading = false;
			return;
		}
		try {
			const page = await listTokens({ limit: 200, offset: 0 });
			browsers = pairedBrowsers(page.items, Date.now());
			listError = null;
		} catch (err) {
			listError = message(err, 'clicktocall.list_failed');
		} finally {
			listLoading = false;
		}
	}

	/* The extension fetches its token a few seconds after an approval: the
	   list follows it for a minute, and otherwise loads once */
	const FOLLOW_MS = 60_000;
	let stopFollowing: (() => void) | null = null;
	function followPairing() {
		stopFollowing?.();
		const stop = poll(loadBrowsers, { every: 5000, essential: true });
		const timer = setTimeout(() => stopFollowing?.(), FOLLOW_MS);
		stopFollowing = () => {
			stop();
			clearTimeout(timer);
			stopFollowing = null;
		};
	}

	onMount(() => {
		void getClickToCallProfile()
			.then((p) => (profile = p))
			.catch(() => (profile = null));
		void loadBrowsers();
		return () => stopFollowing?.();
	});

	function onCodeInput(e: Event) {
		const el = e.currentTarget as HTMLInputElement;
		code = typedCode(el.value);
		el.value = code;
		codeError = '';
	}

	async function check(e: SubmitEvent) {
		e.preventDefault();
		result = null;
		if (!isWholeCode(code)) {
			codeError = t('api_errors.pairing_code_invalid');
			return;
		}
		checking = true;
		try {
			found = await checkPairing(code);
			await tick();
			questionEl?.focus();
		} catch (err) {
			codeError = message(err, 'clicktocall.check_failed');
		} finally {
			checking = false;
		}
	}

	async function decide(approve: boolean) {
		deciding = approve ? 'approve' : 'deny';
		try {
			await decidePairing(code, approve);
			result = approve
				? { tone: 'ok', text: t('clicktocall.approved') }
				: { tone: 'neutral', text: t('clicktocall.denied') };
			found = null;
			code = '';
			if (approve) followPairing();
			await tick();
			anotherEl?.focus();
		} catch (err) {
			result = { tone: 'error', text: message(err, 'clicktocall.decide_failed') };
		} finally {
			deciding = null;
		}
	}

	function another() {
		found = null;
		result = null;
		code = '';
		queueMicrotask(() => codeInput?.focus());
	}

	async function endAccess(tok: Token) {
		const name = browserName(tok);
		const yes = await confirm({
			title: t('clicktocall.end_title', { name }),
			message: t('clicktocall.end_message'),
			confirmLabel: t('clicktocall.end_confirm'),
			danger: true
		});
		if (!yes) return;
		try {
			await revokeToken(tok.id);
			toast.success(t('clicktocall.ended', { name }));
			void loadBrowsers();
		} catch (err) {
			toast.error(message(err, 'clicktocall.end_failed'));
		}
	}

	const noExtension = $derived(profile !== null && profile.extension === null);
	const canPair = $derived(!session.impersonation);

	const columns = $derived<Column<Token>[]>([
		{ id: 'browser', label: t('clicktocall.col_browser'), cell: browserCell, primary: true },
		{ id: 'used', label: t('clicktocall.col_used'), cell: usedCell },
		{ id: 'ends', label: t('clicktocall.col_ends'), cell: endsCell },
		{
			id: 'actions',
			label: t('clicktocall.col_actions'),
			labelHidden: true,
			cell: actionsCell,
			align: 'actions' as const
		}
	]);
</script>

{#snippet browserCell(tok: Token)}{browserName(tok)}<span class="cell-sub"
		>{t('clicktocall.paired_on')} <Time value={tok.created_at} relative={false} kind="date" /></span
	>{/snippet}
{#snippet usedCell(tok: Token)}<Time value={tok.last_used_at} empty={t('clicktocall.never_used')} />{/snippet}
{#snippet endsCell(tok: Token)}<Time value={tok.expires_at} relative={false} kind="date" />{/snippet}
{#snippet actionsCell(tok: Token)}
	<MenuButton kebab label={t('clicktocall.actions_for', { name: browserName(tok) })}>
		<MenuItem class="act-end" icon={ICONS.revoke} danger onselect={() => void endAccess(tok)}
			>{t('clicktocall.end_menu')}</MenuItem
		>
	</MenuButton>
{/snippet}
{#snippet clientValue()}{found?.client_name}{/snippet}
{#snippet startedValue()}<Time value={found?.created_at ?? null} />{/snippet}

<svelte:element
	this={inSettings ? 'section' : 'div'}
	class={[inSettings ? 'settings-part' : 'page', 'click-to-call-page']}
	id={inSettings ? 'click-to-call' : undefined}
	aria-labelledby={inSettings ? 'click-to-call-title' : undefined}
>
	<div class="page-head">
		{#if inSettings}
			<h3 class="part-title" id="click-to-call-title">{t('server.nav.click_to_call')}</h3>
		{:else}
			<h1>{t('server.nav.click_to_call')}</h1>
		{/if}
	</div>

	<section class="section" aria-labelledby="pair-title">
		<svelte:element this={inSettings ? 'h4' : 'h2'} id="pair-title"
			>{t('clicktocall.pair_title')}</svelte:element
		>
		{#if noExtension}
			<Notice tone="info" message={t('clicktocall.no_extension')} />
		{:else if !canPair}
			<Notice tone="info" message={t('api_errors.not_while_impersonating')} />
		{:else if result}
			<FormStatus tone={result.tone} message={result.text} class="pair-result" />
			<div class="actions">
				<Button bind:element={anotherEl} onclick={another}>{t('clicktocall.another')}</Button>
			</div>
		{:else if found}
			<h3 class="question" tabindex="-1" bind:this={questionEl}>{t('clicktocall.question')}</h3>
			<Facts
				label={t('clicktocall.pair_title')}
				items={[
					{ label: t('clicktocall.client'), value: clientValue },
					{ label: t('clicktocall.address'), value: found.client_ip },
					{ label: t('clicktocall.started'), value: startedValue }
				]}
			/>
			<p class="grants">
				{t('clicktocall.grants', { number: profile?.extension?.number ?? '' })}
			</p>
			<div class="actions">
				<Button
					class="approve"
					variant="primary"
					busy={deciding === 'approve'}
					disabled={deciding !== null}
					onclick={() => void decide(true)}>{t('clicktocall.approve')}</Button
				>
				<Button
					class="deny"
					variant="danger-quiet"
					busy={deciding === 'deny'}
					disabled={deciding !== null}
					onclick={() => void decide(false)}>{t('clicktocall.deny')}</Button
				>
			</div>
		{:else}
			<p class="intro">{t('clicktocall.intro')}</p>
			<form class="code-form" onsubmit={(e) => void check(e)} novalidate>
				<Field
					label={t('clicktocall.code')}
					hint={t('clicktocall.code_hint')}
					error={codeError}
					width="medium"
				>
					{#snippet children(f)}<Input
							{...f}
							class="code-input"
							bind:element={codeInput}
							bind:value={code}
							autocomplete="off"
							autocapitalize="characters"
							spellcheck={false}
							maxlength={9}
							oninput={onCodeInput}
						/>{/snippet}
				</Field>
				<div class="actions">
					<Button type="submit" class="check" variant={inSettings ? undefined : 'primary'} busy={checking}
						>{t('clicktocall.continue')}</Button
					>
				</div>
			</form>
		{/if}
	</section>

	<section class="section" aria-labelledby="browsers-title">
		<svelte:element this={inSettings ? 'h4' : 'h2'} id="browsers-title"
			>{t('clicktocall.browsers_title')}</svelte:element
		>
		{#if session.impersonation}
			<Notice tone="info" message={t('api_errors.not_while_impersonating')} />
		{:else}
			<Table
				rows={browsers}
				{columns}
				key={(tok) => tok.id}
				label={t('clicktocall.browsers_title')}
				loading={listLoading && !browsers.length}
				loadingText={t('clicktocall.loading')}
				error={listError}
				onretry={() => void loadBrowsers()}
				emptyText={t('clicktocall.empty')}
			/>
		{/if}
	</section>
</svelte:element>

<style>
	.click-to-call-page .intro,
	.click-to-call-page .grants {
		max-width: var(--measure);
		margin: 0 0 var(--space-4);
	}
	.question {
		inline-size: fit-content;
		margin: 0 0 var(--space-3);
		font-size: var(--text-md);
	}
	.code-form :global(.code-input) {
		font-family: var(--mono);
	}
	.actions {
		display: flex;
		flex-wrap: wrap;
		gap: var(--space-3);
		margin-block-start: var(--space-4);
	}
	.click-to-call-page :global(.cell-sub) {
		display: block;
	}
</style>
