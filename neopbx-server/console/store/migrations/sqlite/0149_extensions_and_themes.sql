-- Shared extension trust configuration, installed theme packages, their
-- validated assets, and per-department theme overrides (applied only after
-- sign-in). Assets live in the database so existing full backups carry them.

CREATE TABLE extension_directories (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    name TEXT NOT NULL,
    url TEXT NOT NULL,
    key_id TEXT NOT NULL,
    public_key TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1,
    last_synced_at TEXT,
    last_index_updated_at TEXT NOT NULL DEFAULT '',
    last_error TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX extension_directories_url ON extension_directories (lower(url));

CREATE TABLE extension_trusted_keys (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    key_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    public_key TEXT NOT NULL,
    trusted_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    created_at TEXT NOT NULL
);

CREATE TABLE extension_package_signers (
    package_id TEXT PRIMARY KEY,
    signer_key_id TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE theme_packages (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    package_id TEXT NOT NULL UNIQUE,
    name TEXT NOT NULL,
    version TEXT NOT NULL,
    description TEXT NOT NULL DEFAULT '',
    author TEXT NOT NULL DEFAULT '',
    license TEXT NOT NULL DEFAULT '',
    manifest_json TEXT NOT NULL,
    signature_json TEXT NOT NULL DEFAULT '',
    signed INTEGER NOT NULL DEFAULT 0,
    signer_key_id TEXT NOT NULL DEFAULT '',
    source_kind TEXT NOT NULL,
    source_url TEXT NOT NULL DEFAULT '',
    sha256 TEXT NOT NULL,
    custom_css TEXT NOT NULL DEFAULT '',
    revision TEXT NOT NULL,
    installed_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE TABLE theme_package_assets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    theme_id INTEGER NOT NULL REFERENCES theme_packages(id) ON DELETE CASCADE,
    path TEXT NOT NULL,
    kind TEXT NOT NULL,
    content_type TEXT NOT NULL,
    data BLOB NOT NULL,
    sha256 TEXT NOT NULL,
    size_bytes INTEGER NOT NULL,
    UNIQUE (theme_id, path)
);

CREATE TABLE department_themes (
    department_id INTEGER PRIMARY KEY REFERENCES departments(id) ON DELETE CASCADE,
    theme_package_id INTEGER REFERENCES theme_packages(id) ON DELETE SET NULL,
    theme_mode TEXT NOT NULL DEFAULT '',
    accent_light TEXT NOT NULL DEFAULT '',
    accent_dark TEXT NOT NULL DEFAULT '',
    updated_by INTEGER REFERENCES accounts(id) ON DELETE SET NULL,
    updated_at TEXT NOT NULL
);
