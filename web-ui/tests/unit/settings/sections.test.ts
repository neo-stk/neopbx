// @vitest-environment node
import { describe, expect, test } from 'vitest';
import {
	SETTINGS_SECTIONS,
	isSettingsPathAllowed,
	matchSettingsPath,
	visibleSettingsSections
} from '../../../src/lib/settings/sections.ts';

const all = () => true;

describe('SETTINGS_SECTIONS', () => {
	test('has the eight Settings sections in the Rail order', () => {
		expect(SETTINGS_SECTIONS.map((s) => s.id)).toEqual([
			'server',
			'network',
			'security',
			'mail',
			'recording',
			'backup',
			'integrations',
			'logs'
		]);
	});
});

describe('visibleSettingsSections', () => {
	test('an owner sees all eight sections, each one page', () => {
		const vis = visibleSettingsSections(all);
		expect(vis).toHaveLength(8);
		for (const sec of vis) expect(sec.items).toHaveLength(1);
		expect(vis.map((s) => s.href)).toEqual([
			'/admin/settings/server',
			'/admin/settings/network',
			'/admin/settings/security',
			'/admin/settings/mail',
			'/admin/settings/recording',
			'/admin/settings/backup',
			'/admin/settings/integrations',
			'/admin/settings/logs'
		]);
	});

	test('a section shows when any of its parts may show', () => {
		const vis = visibleSettingsSections((p) => p === 'integration.view' || p === 'log.view');
		expect(vis.map((s) => s.id)).toEqual(['security', 'integrations', 'logs']);
		expect(vis.find((s) => s.id === 'logs')?.href).toBe('/admin/settings/logs');
		expect(visibleSettingsSections((p) => p === 'token.create').map((s) => s.id)).toEqual(['integrations']);
		expect(visibleSettingsSections((p) => p === 'backup.view').map((s) => s.id)).toEqual(['backup']);
	});

	test('the panel section of each part decides, not only the permission', () => {
		const vis = visibleSettingsSections((p, panel) => p === 'recording.edit' && panel === 'recordings');
		expect(vis.map((s) => s.id)).toEqual(['recording']);
		const capped = visibleSettingsSections((p, panel) => p === 'recording.edit' && panel !== 'recordings');
		expect(capped).toEqual([]);
	});

	test('respects panel access denials on a section page', () => {
		const vis = visibleSettingsSections(all, (path) => path.startsWith('/admin/settings/backup'));
		expect(vis.map((s) => s.id)).not.toContain('backup');
	});

	test('Recording and speech needs server.config or recording.edit, not read-only recording.view', () => {
		expect(visibleSettingsSections((p) => p === 'recording.view')).toEqual([]);
		expect(visibleSettingsSections((p) => p === 'recording.edit').map((s) => s.id)).toEqual(['recording']);
	});

	test('an account with no settings permissions sees nothing', () => {
		expect(visibleSettingsSections(() => false)).toEqual([]);
	});
});

describe('isSettingsPathAllowed', () => {
	test('allows /admin/settings, visible sections and their old sub-addresses, and refuses hidden sections', () => {
		const logsOnly = visibleSettingsSections((p) => p === 'audit.view');
		expect(isSettingsPathAllowed(logsOnly, '/admin/settings')).toBe(true);
		expect(isSettingsPathAllowed(logsOnly, '/admin/settings/logs')).toBe(true);
		expect(isSettingsPathAllowed(logsOnly, '/admin/settings/logs/events')).toBe(true);
		expect(isSettingsPathAllowed(logsOnly, '/admin/settings/integrations')).toBe(false);
		expect(isSettingsPathAllowed(logsOnly, '/admin/settings/integrations/api')).toBe(false);

		const config = visibleSettingsSections((p) => p === 'server.config');
		expect(isSettingsPathAllowed(config, '/admin/settings/recording')).toBe(true);
		expect(isSettingsPathAllowed(config, '/admin/settings/backup')).toBe(true);
		expect(isSettingsPathAllowed(config, '/admin/settings/logs')).toBe(false);

		expect(isSettingsPathAllowed([], '/admin/settings')).toBe(false);
	});
});

describe('matchSettingsPath', () => {
	const vis = visibleSettingsSections(all);

	test('matches a section page and its old sub-addresses', () => {
		expect(matchSettingsPath(vis, '/admin/settings/server').item?.id).toBe('server');
		expect(matchSettingsPath(vis, '/admin/settings/server/appearance').section?.id).toBe('server');
		expect(matchSettingsPath(vis, '/admin/settings/network/phone-engine').section?.id).toBe('network');
		expect(matchSettingsPath(vis, '/admin/settings/security/protection').section?.id).toBe('security');
		expect(matchSettingsPath(vis, '/admin/settings/backup/system').section?.id).toBe('backup');
		expect(matchSettingsPath(vis, '/admin/settings/integrations/click-to-call').section?.id).toBe(
			'integrations'
		);
		expect(matchSettingsPath(vis, '/admin/settings/logs/events').section?.id).toBe('logs');
	});

	test('returns nulls outside Settings', () => {
		expect(matchSettingsPath(vis, '/admin/people')).toEqual({ section: null, item: null });
	});
});
