<!--
  A Settings section built from several parts (Admin > Settings > Server:
  the general settings, the appearance and the calling defaults). The parts
  follow one another on one page; their Save bars and step-up dialogs give
  way to the section's one bar and one dialog (section.svelte.ts). `applies`
  says once when saved changes take effect; a group that says the same
  leaves it out.

    <SettingsSection applies={t('settings.applies_now')}>
        <GeneralTab />
        <AppearanceTab />
    </SettingsSection>
-->
<script lang="ts">
	import { untrack, type Snippet } from 'svelte';
	import StepUpHost from '#lib/people/StepUpHost.svelte';
	import ChangesBar from '#lib/ui/settings/ChangesBar.svelte';
	import { SectionSave, provideSection } from '#lib/settings/section.svelte.ts';
	import './settings-pane.css';

	interface Props {
		applies: string;
		/** The sentence for these unsaved changes when `applies` does not hold for them, else '' */
		appliesFor?: (fields: readonly string[]) => string;
		/** The groups' own sentences that say the same as `applies` */
		covers?: readonly string[];
		/** What comes before the parts (a read-only note, a notice for the section) */
		top?: Snippet;
		children: Snippet;
	}

	let { applies, appliesFor, covers = [], top, children }: Props = $props();

	const section: SectionSave = provideSection(new SectionSave(...untrack(() => [applies, covers] as const)));
	const said = $derived(appliesFor?.(section.changes.map((c) => c.field)) || applies);
</script>

<div class="settings-unified settings-section">
	{@render top?.()}
	{@render children()}
	<ChangesBar draft={section} onsave={() => section.save()} applies={said} />
	<StepUpHost own />
</div>
