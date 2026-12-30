/**
 * API client for shared theme packages (/api/themes), department theme
 * overrides (/api/departments/{id}/theme), and package trust settings
 * (/api/packages/*).
 */

import * as v from 'valibot';
import { ApiError, Ok, api, wrapped } from './client.ts';

export const ThemePackage = v.object({
	id: v.string(),
	package_id: v.string(),
	name: v.string(),
	version: v.string(),
	description: v.string(),
	author: v.string(),
	license: v.string(),
	signed: v.boolean(),
	verified: v.boolean(),
	signer_key_id: v.string(),
	source_kind: v.string(),
	active: v.boolean(),
	department_configurable: v.boolean(),
	has_custom_css: v.boolean(),
	revision: v.string(),
	light_swatches: v.nullable(v.array(v.string())),
	dark_swatches: v.nullable(v.array(v.string())),
	created_at: v.string(),
	updated_at: v.string()
});
export type ThemePackage = v.InferOutput<typeof ThemePackage>;

export const ActiveTheme = v.object({
	source: v.string(),
	scope: v.string(),
	department_id: v.optional(v.string()),
	package_id: v.optional(v.string()),
	name: v.string(),
	version: v.optional(v.string()),
	revision: v.string(),
	app_name: v.string(),
	theme_mode: v.string(),
	caller: v.optional(
		v.object({
			layout: v.optional(v.string())
		})
	),
	css_url: v.string(),
	safe_css_url: v.string()
});
export type ActiveTheme = v.InferOutput<typeof ActiveTheme>;

export const DepartmentTheme = v.object({
	department_id: v.string(),
	theme_package_id: v.nullable(v.string()),
	theme_mode: v.string(),
	accent_light: v.string(),
	accent_dark: v.string()
});
export type DepartmentTheme = v.InferOutput<typeof DepartmentTheme>;

export const ExtensionPolicy = v.object({
	require_signed_packages: v.boolean()
});
export type ExtensionPolicy = v.InferOutput<typeof ExtensionPolicy>;

export const ExtensionDirectory = v.object({
	id: v.string(),
	name: v.string(),
	url: v.string(),
	key_id: v.string(),
	public_key: v.string(),
	enabled: v.boolean(),
	last_synced_at: v.nullable(v.string()),
	last_index_updated_at: v.string(),
	last_error: v.string(),
	created_at: v.string(),
	updated_at: v.string()
});
export type ExtensionDirectory = v.InferOutput<typeof ExtensionDirectory>;

export const TrustedKey = v.object({
	id: v.string(),
	key_id: v.string(),
	name: v.string(),
	public_key: v.string(),
	created_at: v.string()
});
export type TrustedKey = v.InferOutput<typeof TrustedKey>;

export const PackageSigner = v.object({
	package_id: v.string(),
	signer_key_id: v.string(),
	key_name: v.optional(v.string()),
	key_fingerprint: v.optional(v.string()),
	updated_at: v.string()
});
export type PackageSigner = v.InferOutput<typeof PackageSigner>;

export const DirectoryEntry = v.object({
	id: v.string(),
	kind: v.string(),
	name: v.string(),
	version: v.string(),
	description: v.optional(v.string()),
	author: v.optional(v.string()),
	license: v.optional(v.string()),
	products: v.array(v.string()),
	download_url: v.string(),
	sha256: v.string(),
	size_bytes: v.optional(v.number())
});
export type DirectoryEntry = v.InferOutput<typeof DirectoryEntry>;

export const DirectoryCatalog = v.object({
	index: v.object({
		schema_version: v.number(),
		name: v.string(),
		updated_at: v.string(),
		packages: v.array(DirectoryEntry)
	}),
	signature: v.object({
		signed: v.boolean(),
		verified: v.boolean(),
		official: v.optional(v.boolean()),
		key_id: v.optional(v.string()),
		signer_name: v.optional(v.string()),
		reason: v.optional(v.string())
	})
});
export type DirectoryCatalog = v.InferOutput<typeof DirectoryCatalog>;

export const ThemeSignerSummary = v.object({
	signed: v.boolean(),
	key_id: v.optional(v.string()),
	name: v.optional(v.string()),
	key_fingerprint: v.optional(v.string())
});
export type ThemeSignerSummary = v.InferOutput<typeof ThemeSignerSummary>;

export const ThemeInstallConflict = v.object({
	package_id: v.string(),
	package_name: v.string(),
	current_version: v.string(),
	next_version: v.string(),
	next_sha256: v.string(),
	current_signer: ThemeSignerSummary,
	next_signer: ThemeSignerSummary,
	signer_changed: v.boolean(),
	downgrade: v.boolean(),
	unsigned: v.optional(v.boolean(), false),
	requires_owner: v.boolean()
});
export type ThemeInstallConflict = v.InferOutput<typeof ThemeInstallConflict>;

const ThemeInstallConflictBody = v.looseObject({
	success: v.literal(false),
	code: v.string(),
	conflict: ThemeInstallConflict
});

/** Extracts structured conflict details from a 409 or 422 theme install response. */
export function parseInstallConflict(err: unknown): ThemeInstallConflict | null {
	if (!(err instanceof ApiError) || (err.status !== 409 && err.status !== 422)) return null;
	const parsed = v.safeParse(ThemeInstallConflictBody, err.data);
	return parsed.success ? parsed.output.conflict : null;
}

/** Inserts or removes /css/theme-guard.css right after /css/branding.css. */
export function syncThemeGuardStylesheet(active: boolean, revision?: string): void {
	if (typeof document === 'undefined') return;
	const existing = document.querySelector<HTMLLinkElement>('link[href^="/css/theme-guard.css"]');
	if (!active) {
		existing?.remove();
		return;
	}
	const href = `/css/theme-guard.css?v=${encodeURIComponent(revision ?? '')}`;
	if (existing) {
		existing.href = href;
		return;
	}
	const branding = document.querySelector<HTMLLinkElement>('link[href^="/css/branding.css"]');
	if (!branding?.parentNode) return;
	const link = document.createElement('link');
	link.rel = 'stylesheet';
	link.setAttribute('data-theme-guard', '1');
	link.href = href;
	branding.parentNode.insertBefore(link, branding.nextSibling);
}

/** Reloads the live branding stylesheet and keeps the guard stylesheet in sync. */
export function applyStylesheetRevision(cssURL: string, packageActive?: boolean, revision?: string): void {
	if (typeof document === 'undefined') return;
	const existing = document.querySelector<HTMLLinkElement>('link[href^="/css/branding.css"]');
	if (existing) {
		existing.href = cssURL;
	}
	if (packageActive !== undefined) {
		syncThemeGuardStylesheet(packageActive, revision);
	}
}

/** Updates the active Web Caller structural layout attribute on <html>. */
export function applyCallerLayout(layout?: string): void {
	if (typeof document === 'undefined') return;
	if (layout === 'operator') {
		document.documentElement.setAttribute('data-caller-layout', 'operator');
	} else {
		document.documentElement.removeAttribute('data-caller-layout');
	}
}

const ThemeList = v.object({ items: v.array(ThemePackage), total: v.number() });
const DirectoryList = v.object({ items: v.array(ExtensionDirectory), total: v.number() });
const KeyList = v.object({ items: v.array(TrustedKey), total: v.number() });
const SignerList = v.object({ items: v.array(PackageSigner), total: v.number() });

export async function listThemePackages(signal?: AbortSignal): Promise<ThemePackage[]> {
	const res = await api(wrapped(ThemeList), '/api/themes', { signal });
	return res.items;
}

export function uploadThemePackage(
	file: File,
	opts:
		| boolean
		| {
				allowUnsigned?: boolean;
				allowDowngrade?: boolean;
				allowSignerChange?: boolean;
				expectedSha256?: string;
		  }
): Promise<ThemePackage> {
	const flags = typeof opts === 'boolean' ? { allowUnsigned: opts } : opts;
	const form = new FormData();
	form.set('file', file);
	if (flags.allowUnsigned) form.set('allow_unsigned', 'true');
	if (flags.allowDowngrade) form.set('allow_downgrade', 'true');
	if (flags.allowSignerChange) form.set('allow_signer_change', 'true');
	if (flags.expectedSha256) form.set('expected_sha256', flags.expectedSha256);
	return api(wrapped(ThemePackage), '/api/themes/upload', { method: 'POST', body: form });
}

export function installThemeFromURL(
	url: string,
	allowUnsigned: boolean,
	opts?: { allowDowngrade?: boolean; allowSignerChange?: boolean; expectedSha256?: string }
): Promise<ThemePackage> {
	return api(wrapped(ThemePackage), '/api/themes/install-url', {
		method: 'POST',
		body: {
			url,
			allow_unsigned: allowUnsigned,
			allow_downgrade: opts?.allowDowngrade ?? false,
			allow_signer_change: opts?.allowSignerChange ?? false,
			...(opts?.expectedSha256 ? { expected_sha256: opts.expectedSha256 } : {})
		}
	});
}

export function installThemeFromDirectory(
	directoryId: string,
	packageId: string,
	opts?: { allowDowngrade?: boolean; allowSignerChange?: boolean; expectedSha256?: string }
): Promise<ThemePackage> {
	return api(wrapped(ThemePackage), '/api/themes/install-directory', {
		method: 'POST',
		body: {
			directory_id: directoryId,
			package_id: packageId,
			allow_downgrade: opts?.allowDowngrade ?? false,
			allow_signer_change: opts?.allowSignerChange ?? false,
			...(opts?.expectedSha256 ? { expected_sha256: opts.expectedSha256 } : {})
		}
	});
}

export function activateThemePackage(id: string): Promise<ActiveTheme> {
	return api(wrapped(ActiveTheme), `/api/themes/${encodeURIComponent(id)}/activate`, { method: 'POST' });
}

export function resetThemePackage(): Promise<ActiveTheme> {
	return api(wrapped(ActiveTheme), '/api/themes/reset', { method: 'POST' });
}

export function deleteThemePackage(id: string): Promise<unknown> {
	return api(Ok, `/api/themes/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function getDepartmentTheme(deptId: string, signal?: AbortSignal): Promise<DepartmentTheme> {
	return api(wrapped(DepartmentTheme), `/api/departments/${encodeURIComponent(deptId)}/theme`, { signal });
}

export function saveDepartmentTheme(
	deptId: string,
	body: {
		theme_package_id: string | null;
		theme_mode: string;
		accent_light: string;
		accent_dark: string;
	}
): Promise<DepartmentTheme> {
	return api(wrapped(DepartmentTheme), `/api/departments/${encodeURIComponent(deptId)}/theme`, {
		method: 'PUT',
		body
	});
}

export function clearDepartmentTheme(deptId: string): Promise<unknown> {
	return api(Ok, `/api/departments/${encodeURIComponent(deptId)}/theme`, { method: 'DELETE' });
}

export function getExtensionPolicy(signal?: AbortSignal): Promise<ExtensionPolicy> {
	return api(wrapped(ExtensionPolicy), '/api/packages/policy', { signal });
}

export function saveExtensionPolicy(requireSignedPackages: boolean): Promise<ExtensionPolicy> {
	return api(wrapped(ExtensionPolicy), '/api/packages/policy', {
		method: 'PATCH',
		body: { require_signed_packages: requireSignedPackages }
	});
}

export async function listDirectories(signal?: AbortSignal): Promise<ExtensionDirectory[]> {
	const res = await api(wrapped(DirectoryList), '/api/packages/directories', { signal });
	return res.items;
}

export function addDirectory(body: {
	name: string;
	url: string;
	key_id: string;
	public_key: string;
}): Promise<ExtensionDirectory> {
	return api(wrapped(ExtensionDirectory), '/api/packages/directories', { method: 'POST', body });
}

export function deleteDirectory(id: string): Promise<unknown> {
	return api(Ok, `/api/packages/directories/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export function getDirectoryCatalog(id: string): Promise<DirectoryCatalog> {
	return api(wrapped(DirectoryCatalog), `/api/packages/directories/${encodeURIComponent(id)}/catalog`);
}

export async function listTrustedKeys(signal?: AbortSignal): Promise<TrustedKey[]> {
	const res = await api(wrapped(KeyList), '/api/packages/keys', { signal });
	return res.items;
}

export function addTrustedKey(body: {
	key_id: string;
	name: string;
	public_key: string;
}): Promise<TrustedKey> {
	return api(wrapped(TrustedKey), '/api/packages/keys', { method: 'POST', body });
}

export function deleteTrustedKey(id: string): Promise<unknown> {
	return api(Ok, `/api/packages/keys/${encodeURIComponent(id)}`, { method: 'DELETE' });
}

export async function listPackageSigners(signal?: AbortSignal): Promise<PackageSigner[]> {
	const res = await api(wrapped(SignerList), '/api/packages/signers', { signal });
	return res.items;
}

export function liftPackageSigner(packageId: string): Promise<unknown> {
	return api(Ok, `/api/packages/signers/${encodeURIComponent(packageId)}`, { method: 'DELETE' });
}
