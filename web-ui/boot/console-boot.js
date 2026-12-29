// The head of /console-boot.js. The server answers GET /console-boot.js
// with this file followed by the boot object as JSON and ");" (with every
// "<" in the JSON written as <), so the script runs as
// (function (boot) { ... })({...});
// It runs synchronously in <head> before the first paint: it sets the
// language, the direction and the theme on <html>, applies the
// accessibility settings and the sidebar width this browser keeps (the
// same keys and rules as the kit's util/storage.ts, shell/a11y.svelte.ts
// and shell/nav-model.ts, web-ui/kit/src/lib), and starts the strings and bootstrap
// requests. It must stay small, free of dependencies, and must not throw
// when storage is blocked. API-NEEDS.md lists the boot object's members.
(function (boot) {
    var root = document.documentElement;
    function get(k) { try { return localStorage.getItem(k); } catch (e) { return null; } }
    root.lang = boot.lang;
    root.dir = boot.dir;
    // The theme the server resolved: the account's own, else the console's default
    var mode = boot.theme_mode;
    root.setAttribute('data-theme-mode', mode);
    var theme = mode === 'dark' ? 'dark' : 'light';
    if (mode === 'system' && window.matchMedia && window.matchMedia('(prefers-color-scheme: dark)').matches) theme = 'dark';
    root.setAttribute('data-theme', theme);
    root.style.colorScheme = theme;
    // Accessibility settings (web-ui/kit/src/lib/shell/a11y.svelte.ts)
    var a = null;
    try { a = JSON.parse(get('neopbx_accessibility') || 'null'); } catch (e) { a = null; }
    if (!a || typeof a !== 'object') a = {};
    function applies(choice, query) {
        if (choice === 'on' || choice === 'off') return choice === 'on';
        try { return !!(window.matchMedia && window.matchMedia(query).matches); } catch (e) { return false; }
    }
    root.dataset.a11yReduceMotion = String(applies(a.reduceMotion, '(prefers-reduced-motion: reduce)'));
    root.dataset.a11yMoreContrast = String(applies(a.moreContrast, '(prefers-contrast: more)'));
    root.dataset.a11yUnderlineLinks = String(a.underlineLinks === true);
    root.dataset.a11yReadableFont = String(a.readableFont === true);
    window.__NEOPBX_BOOT__ = boot;
    // Safe theme recovery: ?safe_theme=1 switches the branding stylesheet to the built-in default
    var safeTheme = false;
    try { safeTheme = new URLSearchParams(location.search).get('safe_theme') === '1'; } catch (e) { safeTheme = false; }
    window.__NEOPBX_SAFE_THEME__ = safeTheme;
    if (safeTheme) {
        var cssLink = document.querySelector('link[href^="/css/branding.css"]');
        if (cssLink) cssLink.setAttribute('href', '/css/branding.css?safe=1');
    }
    // Start both requests now, before the app's modules load
    var opts = { credentials: 'same-origin', headers: { Accept: 'application/json' } };
    boot.strings = fetch(boot.strings_url, opts);
    // Pages outside the console (sign-in, setup, errors) have no session to ask for
    var path = location.pathname || '/';
    var isPublic = false;
    for (var i = 0; i < boot.public_paths.length; i++) { if (path === boot.public_paths[i] || path.indexOf(boot.public_paths[i] + '/') === 0) isPublic = true; }
    if (!isPublic) boot.session = fetch('/api/console/bootstrap', opts);
})
