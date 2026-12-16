<!--
  Unified Settings (/admin/settings/*): one heading, vertical eight-section
  side list on desktop (collapsing to a native select on narrow screens),
  horizontal sub-section tabs when a section hosts more than one existing
  settings page, #<id> scroll/reveal highlighting and unsaved-changes guard.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { tick, untrack } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { page } from '$app/state';
	import { t, tf } from '#lib/i18n/i18n.svelte.ts';
	import { appPath, link } from '#lib/nav.ts';
	import { settingsAlerts } from '#lib/settings/alerts.svelte.ts';
	import { anyDirty, mayLeave } from '#lib/settings/dirty.ts';
	import {
		clearAllReveals,
		findTarget,
		highlight,
		onControlChange,
		whenPresent
	} from '#lib/settings/reveal.ts';
	import { REVEAL_EVENT } from '#lib/settings/reveal-event.ts';
	import {
		isSettingsPathAllowed,
		matchSettingsPath,
		visibleSettingsSections
	} from '#lib/settings/sections.ts';
	import { decodeHash } from '#lib/settings/tabs.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import { setPageTitle } from '#lib/shell/page.svelte.ts';
	import { canPanel, sectionDenied } from '#lib/state/session.svelte.ts';
	import { confirm } from '#lib/ui/dialogs.svelte.ts';
	import { warnOnLeave } from '#lib/ui/form.svelte.ts';

	let { children }: { children: Snippet } = $props();

	const path = $derived(appPath(page.url.pathname));
	const sections = $derived(visibleSettingsSections(canPanel, sectionDenied));
	const matched = $derived(matchSettingsPath(sections, path));
	const allowed = $derived(isSettingsPathAllowed(sections, path));
	const activeSection = $derived(matched.section ?? sections[0] ?? null);
	const activeItem = $derived(matched.item);

	$effect(() => {
		if (activeItem) setPageTitle(t(activeItem.labelKey));
		else setPageTitle(t('server.nav.settings'));
	});

	/* ── #<id>: scroll to the setting and highlight it ── */
	let following: AbortController | null = null;

	async function followHash(hash: string): Promise<void> {
		following?.abort();
		following = null;
		if (!hash || hash === '#') return;
		const ctrl = new AbortController();
		following = ctrl;
		const target = await whenPresent(decodeHash(hash), ctrl.signal);
		if (!target || ctrl.signal.aborted) return;
		await tick();
		highlight(target);
	}

	$effect(() => {
		const hash = page.url.hash;
		void path;
		if (!allowed) return;
		untrack(() => void followHash(hash));
	});

	$effect(() => () => {
		following?.abort();
		clearAllReveals();
	});

	$effect(() => {
		const again = (e: Event) => {
			const target = (e as CustomEvent<unknown>).detail;
			const el = typeof target === 'string' ? findTarget(target) : null;
			if (el) highlight(el);
		};
		window.addEventListener(REVEAL_EVENT, again);
		return () => window.removeEventListener(REVEAL_EVENT, again);
	});

	$effect(() => {
		const onChange = (e: Event) => onControlChange(e.target);
		document.addEventListener('change', onChange);
		return () => document.removeEventListener('change', onChange);
	});

	/* ── Unsaved changes ── */
	$effect(() => warnOnLeave(anyDirty));

	// Unsaved changes: the page never loads again by itself
	$effect(() => {
		if (anyDirty()) return keepPage();
	});

	let leaving = false;
	let leaveTo: URL | null = null;
	beforeNavigate((nav) => {
		if (leaving || nav.willUnload || !nav.to || !anyDirty()) return;
		const to = nav.to.url;
		if (to.pathname === page.url.pathname && to.search === page.url.search) return;
		nav.cancel();
		if (leaveTo) {
			leaveTo = to;
			return;
		}
		leaveTo = to;
		void mayLeave(() =>
			confirm({
				title: tf('settings.page.discard_title', 'Discard unsaved changes?'),
				message: tf('settings.page.discard_message', 'The changes on this page are not saved yet.'),
				confirmLabel: tf('settings.page.discard_confirm', 'Discard changes'),
				danger: true
			})
		).then((ok) => {
			const target = leaveTo;
			leaveTo = null;
			if (!ok || !target) return;
			leaving = true;
			// eslint-disable-next-line svelte/no-navigation-without-resolve
			void goto(target.pathname + target.search + target.hash).finally(() => (leaving = false));
		});
	});

	function pickSection(e: Event) {
		const href = (e.currentTarget as HTMLSelectElement).value;
		if (!href) return;
		// eslint-disable-next-line svelte/no-navigation-without-resolve -- link() adds the base
		void goto(link(href));
	}
</script>

{#if !allowed}
	<NoAccess />
{:else}
	<div class="page settings-page" data-page="settings">
		<div class="page-head">
			<h1>{t('server.nav.settings')}</h1>
		</div>

		<div class="settings-mobile-picker">
			<select
				class="settings-select"
				aria-label={tf('settings.section_picker', t('server.nav.settings'))}
				value={activeSection?.href ?? ''}
				onchange={pickSection}
			>
				{#each sections as sec (sec.id)}
					<option value={sec.href}>{t(sec.labelKey)}</option>
				{/each}
			</select>
		</div>

		<div class="settings-grid">
			<nav class="settings-nav" aria-label={t('server.nav.settings')}>
				{#each sections as sec (sec.id)}
					<a
						class="settings-nav-item"
						href={link(sec.href)}
						aria-current={sec.id === activeSection?.id ? 'page' : undefined}
					>
						<span>{t(sec.labelKey)}</span>
						{#if sec.id === 'backup' && settingsAlerts.backupFailed}
							<span class="settings-nav-dot" aria-label={tf('settings.attention', 'Attention')}></span>
						{/if}
					</a>
				{/each}
			</nav>

			<div class="settings-pane">
				{#if matched.section && matched.item}
					<h2 class="settings-section-title">{t(matched.section.labelKey)}</h2>
					{#if matched.section.items.length > 1}
						<nav class="settings-subtabs" aria-label={t(matched.section.labelKey)}>
							{#each matched.section.items as item (item.id)}
								<a
									class="settings-subtab"
									href={link(item.href)}
									aria-current={item.id === activeItem?.id ? 'page' : undefined}
								>
									{t(item.labelKey)}
								</a>
							{/each}
						</nav>
					{/if}
				{/if}

				<div class="settings-pane-body">
					{@render children()}
				</div>
			</div>
		</div>
	</div>
{/if}

<style>
	.settings-page {
		max-width: 1200px;
	}
	.settings-mobile-picker {
		display: none;
	}
	/* The field frame and chevron come from the kit's base styles */
	.settings-select {
		width: 100%;
		min-height: 44px;
	}
	.settings-grid {
		display: grid;
		grid-template-columns: 212px minmax(0, 1fr);
		gap: 44px;
		align-items: start;
	}
	.settings-nav {
		position: sticky;
		top: calc(var(--topbar-h) + 16px);
		display: flex;
		flex-direction: column;
		gap: 2px;
		margin-inline-start: -12px;
	}
	.settings-nav-item {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 8px;
		min-height: 36px;
		padding: 0 12px;
		border-radius: var(--nav-radius);
		color: var(--nav-ink);
		font-size: 14px;
		text-decoration: none;
		transition:
			background-color var(--np-motion-fill),
			color var(--np-motion-fill);
	}
	.settings-nav-dot {
		flex: none;
		width: 7px;
		height: 7px;
		border-radius: 50%;
		background: var(--np-red);
	}
	/* The open section like the open entry of the entry list */
	.settings-nav-item[aria-current='page'] {
		background: var(--nav-current-bg);
		color: var(--nav-current-ink);
		font-weight: var(--nav-current-weight);
	}
	@media (forced-colors: active) {
		.settings-nav-item[aria-current='page'] {
			outline: 2px solid Highlight;
			outline-offset: -2px;
		}
	}
	.settings-pane {
		display: flex;
		flex-direction: column;
		gap: 14px;
		min-width: 0;
	}
	.settings-section-title {
		margin: 0;
		color: var(--np-ink);
		font-family: var(--np-font-display);
		font-size: 20px;
		font-weight: 500;
		line-height: 26px;
		letter-spacing: -0.015em;
	}
	.settings-subtabs {
		display: flex;
		align-items: center;
		gap: 6px;
		border-bottom: 1px solid var(--np-line);
		overflow-x: auto;
		scrollbar-width: none;
	}
	.settings-subtabs::-webkit-scrollbar {
		display: none;
	}
	.settings-subtab {
		position: relative;
		flex: none;
		padding: 6px 12px 10px;
		color: var(--np-ink-2);
		font-size: 14px;
		font-weight: 500;
		text-decoration: none;
		white-space: nowrap;
	}
	.settings-subtab:first-child {
		padding-inline-start: 0;
	}
	.settings-subtab[aria-current='page'] {
		color: var(--np-ink);
		font-weight: 600;
	}
	.settings-subtab[aria-current='page']::after {
		position: absolute;
		inset-inline: 12px;
		bottom: 0;
		height: var(--tab-mark-h);
		background: var(--tab-mark);
		content: '';
	}
	.settings-subtab:first-child[aria-current='page']::after {
		inset-inline-start: 0;
	}
	.settings-pane-body {
		min-width: 0;
	}
	/* Standalone settings pages hosted inside a Settings pane keep clean heading hierarchy */
	.settings-pane-body :global(.page) {
		gap: var(--space-5);
		max-width: none;
	}
	.settings-pane-body :global(.settings-pane-title) {
		font-family: var(--np-font-display);
		font-size: 20px;
		font-weight: 500;
		line-height: 26px;
		letter-spacing: -0.015em;
	}

	/* Setting reached from Ctrl+K search or #hash link: highlighted for a moment */
	.settings-page
		:global(
			:is(
				.setting-row,
				.form-group,
				.check-field,
				.choice,
				.facts,
				.settings-group,
				.settings-subgroup,
				.section,
				.danger-zone
			)
		) {
		outline: 2px solid transparent;
		outline-offset: 4px;
		transition: outline-color var(--motion);
	}
	.settings-page :global(.is-found) {
		outline: 2px solid var(--accent);
		outline-offset: 4px;
		border-radius: var(--radius);
	}

	@media (hover: hover) {
		/* Hover darkens the ink only, so it never looks like the open one */
		.settings-nav-item:not([aria-current='page']):hover,
		.settings-subtab:not([aria-current='page']):hover {
			background: var(--nav-hover-bg);
			color: var(--np-ink);
		}
	}

	@media (max-width: 899px) {
		.settings-mobile-picker {
			display: block;
			margin-top: calc(-1 * var(--space-3));
		}
		.settings-grid {
			grid-template-columns: minmax(0, 1fr);
			gap: 16px;
		}
		.settings-nav,
		.settings-section-title {
			display: none;
		}
	}
	@media (max-width: 767px) {
		.settings-subtab {
			display: inline-flex;
			align-items: center;
			min-height: 44px;
			padding: 0 12px;
		}
		.settings-subtab:first-child {
			padding-inline-start: 0;
		}
	}
</style>
