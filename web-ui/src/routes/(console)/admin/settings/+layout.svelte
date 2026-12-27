<!--
  Unified Settings (every page under /admin/settings): one heading, the eight
  sections as the side list every entry with sub-pages has (SideMenu.svelte),
  horizontal sub-section tabs when a section hosts more than one existing
  settings page, #<id> scroll/reveal highlighting and unsaved-changes guard.
-->
<script lang="ts">
	import type { Snippet } from 'svelte';
	import { beforeNavigate, goto } from '$app/navigation';
	import { keepPage } from '#lib/state/keep-page.ts';
	import { page } from '$app/state';
	import { t, tf } from '#lib/i18n/i18n.svelte.ts';
	import { appPath, link } from '#lib/nav.ts';
	import { settingsAlerts } from '#lib/settings/alerts.svelte.ts';
	import { anyDirty, mayLeave } from '#lib/settings/dirty.ts';
	import RevealTarget from '#lib/settings/RevealTarget.svelte';
	import {
		isSettingsPathAllowed,
		matchSettingsPath,
		visibleSettingsSections
	} from '#lib/settings/sections.ts';
	import NoAccess from '#lib/shell/NoAccess.svelte';
	import SideMenu from '#lib/shell/SideMenu.svelte';
	import type { SideItem } from '#lib/shell/side-menu.ts';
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
	const sideItems = $derived(
		sections.map((sec): SideItem => ({
			id: sec.id,
			href: sec.href,
			text: t(sec.labelKey),
			attention:
				sec.id === 'backup' && settingsAlerts.backupFailed ? tf('settings.attention', 'Attention') : undefined
		}))
	);

	$effect(() => {
		if (activeItem) setPageTitle(t(activeItem.labelKey));
		else setPageTitle(t('server.nav.settings'));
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
</script>

<RevealTarget active={allowed} />
{#if !allowed}
	<NoAccess />
{:else}
	<div class="settings-page" data-page="settings">
		<SideMenu
			heading
			room={580}
			title={t('server.nav.settings')}
			items={sideItems}
			current={activeSection?.id ?? ''}
			pickerLabel={tf('settings.section_picker', t('server.nav.settings'))}
		>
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
		</SideMenu>
	</div>
{/if}

<style>
	.settings-page {
		max-width: 1200px;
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
		.settings-subtab:not([aria-current='page']):hover {
			background: var(--nav-hover-bg);
			color: var(--np-ink);
		}
	}

	/* The select above the pane says the section already */
	.settings-page :global(.is-narrow .settings-section-title) {
		display: none;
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
