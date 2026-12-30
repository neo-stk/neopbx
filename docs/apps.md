# The desktop app and the browser extension

Two apps that bring the phone system to the desktop:

- **The desktop app** (`apps/desktop`) shows the server's web caller (`/phone`, [web-caller.md](web-caller.md))
  in its own window, on Windows, macOS and Linux, and adds what a browser tab cannot: a tray icon,
  phone links, a shortcut, starting at sign-in and an incoming call window on top.
- **The browser extension** (`apps/browser-extension`) turns phone numbers on web pages into links
  and calls them through the API from the person's own extension, in Chromium browsers (Chrome,
  Edge, Brave, Opera) and Firefox.

Both take their texts from the server's language files (keys `desktop.*`, `extension.*` and
`apps.*`, all 26 languages) at build time and show the system's language. Neither loads code
from anywhere at run time.

## The desktop app

The native desktop app is being built in `apps/mobile` with Flutter (docs/mobile.md, "The
desktop app"). This Electron app stays the shipped desktop app until the native one does
everything it does. Both ship **NeoPBX Fax**. In the native app use **Settings → Fax → Fax printer**;
printing opens a separate preview, even from the tray. Enter a number and press **Send fax**,
or choose **More options** for the full native sender. Closing the preview keeps the pages in **Fax**.
The Electron bridge described here is not part of the native app. See [Print to fax](desktop-fax.md).

Electron 45, because WebRTC must behave the same on every system. The app hosts one or more
NeoPBX servers' web callers (`/phone`, [web-caller.md](web-caller.md)) in coordinated desktop
windows while calls, media, contacts and history stay in the web caller.

The app's own windows (setup, settings, incoming call, link confirmation, unreachable page, HID
chooser and screen picker) use the Quiet design tokens and self-hosted IBM Plex Sans, follow the
system's light or dark appearance, and load texts for all 26 languages from the server's language
files merged with `apps/desktop/locales/*.json` at build time.

### What it does

| | |
|---|---|
| First start and multiple phone systems | A page asks for a server's address and an optional display name: an address without a scheme gets `https://`, plain `http` is allowed only for this computer (`localhost`, `127.x`), and `GET /api/health` must answer `product` `neopbx`. Settings let you add any number of NeoPBX servers, rename them, reorder them and remove them. Each server lives in its own Electron session partition so cookies, sign-in sessions and storage stay isolated, and removing a server clears its partition's storage, cache and auth cache. |
| Instant switching | Every configured phone system stays loaded and registered with `backgroundThrottling` off so every one of them rings. One window is in front at a time; switching from the app menu, the tray menu, the settings page or the web caller's bridge moves the target system to the front immediately without reloading or dropping calls on any system. Window bounds (position, size and maximised state) are remembered per monitor layout and clamped to visible displays on launch. |
| Calls across systems | The front window's title, the tray and notifications name which phone system a call is on when more than one system is configured. Answering a call on a background system brings that system to the front. If a call is already live on another system, the incoming call rings without interrupting audio until the person answers, at which point the app asks the other system to hold its active call and answers the new one. |
| Tray and badges | The tray shows the aggregated state across systems (Ready to call, Connecting, Not connected, In a call, A call is ringing, Unread) with a status indicator drawn on the icon, a system switcher, the active system's user status (Available, Away, Do not disturb, Custom 1, Custom 2), the last three dialled or answered numbers for one-click redial, Show NeoPBX, Settings and Quit. Missed calls, unread voicemails and unread chats drive OS badges (Windows taskbar overlay icon, macOS dock badge, Linux launcher count). |
| Native notifications and incoming window | Every ringing call posts a native OS notification with Answer and Decline actions next to the always-on-top incoming call window. System Do Not Disturb or Focus mode silences notification sounds only; incoming calls are always shown. |
| Mini window | The web caller's mini window (Mini window on the call screen) is a 320 by 120 window that stays on top of other windows: the name, the time, Mute, Hold and Hang up, or Answer and Decline while a call rings. It opens at the bottom corner of the main screen, or where it was last moved to while that place is still on a screen, and closes when the last call is over. The app lets only a configured system window's blank window named `neopbx-mini` through (`src/mini.ts`); the page draws into it ([caller-design.md](caller-design.md)). |
| Phone links (`tel:`, `callto:`, `sip:`) | The app registers for `tel:`, `callto:` and `sip:` links during installation and on first run (toggleable in settings). Incoming numbers are normalised before use. A confirmation window shows the formatted number, lets you choose which phone system to use when several exist (with an optional default), and offers Call, Put in dial pad or Cancel. Emergency numbers always require explicit confirmation and focus Cancel first, even if link confirmation is switched off: those the phone systems list (`GET /api/emergency/numbers`, read when a system's page loads and again when a link arrives, waiting at most 1.5 s before the kept list decides, and kept in `emergency-numbers.json` in the app's data folder for when the server cannot be reached; a list of more than 64 numbers, 5,000 forms or a form over 40 characters counts as none), or, while one of the systems has given no list yet, those of every country a server can be in and the common ones (110, 112, 911, 999). A number a system's server reads as an emergency call for the person (`POST /api/emergency/check`, asked within the same 1.5 s: an outside line's `9112`, a site's own number) asks the same way. |
| Global shortcuts | Three configurable global shortcuts: call the selected number (`CommandOrControl+Shift+D` by default; reads the X11/Wayland primary selection on Linux and the clipboard on Windows and macOS), answer a ringing call, and hang up the active call. Settings validate each shortcut and report duplicate shortcuts or bindings already claimed by another application. |
| Page for incoming calls | A setting: a web address containing `{number}` (such as a CRM lookup) opens in the default browser once per call, either when the call starts ringing or once it is answered (#528). |
| Devices and power | Microphone, camera, notifications, speaker selection, sanitised clipboard write, screen capture (`desktopCapturer` with a Quiet screen and window picker) and WebHID (with a Quiet headset chooser) are allowed only for each system's own origin. While any call is live or ringing, `powerSaveBlocker` keeps the computer from going to sleep. Sleep/wake, lock/unlock, network changes and Do Not Disturb changes are forwarded to the web caller over the bridge. |
| Unreachable server and certificates | When a server cannot be reached, that system's window shows an unreachable page with exponential backoff (2 s up to 30 s) and a manual Try again button while other configured systems stay live. TLS certificate errors are never clicked through: the app rejects the certificate and shows an error page until the certificate is fixed. |
| Start at sign-in | A setting: Windows and macOS through the login item, Linux through `~/.config/autostart/neopbx.desktop`. The app starts hidden in the tray. |
| Print to fax | A printer named NeoPBX Fax on Windows, macOS and Linux, with no driver to install: a print from any program opens a window with the pages, the number and the box to send from, and the fax goes out through the phone system's send route ([desktop-fax.md](desktop-fax.md)). |
| Diagnostics | Settings include Save diagnostics, which writes a plain-text report (app version, Electron/Chromium/Node versions, OS, system states, recent events) with phone numbers, bearer tokens, passwords, cookies and secret URL parameters redacted. |

Settings migrate automatically from v1 (`server`, `hotkey` and `mini`) to v2 (`systems[]`, `hotkeys`,
`confirmLinks`, `callPageTrigger`, `windowBounds`, `mini`). A migrated system keeps the
`persist:neopbx` partition so existing sign-in sessions stay signed in; newly added systems receive
fresh `persist:neopbx-sys_<id>` partitions.

Command line, for deployment and tests:

| Argument | Effect |
|---|---|
| `--server=https://pbx.example.com` | On the first start, checks and uses this server without asking (an installer, Intune or a group policy can set it). |
| `--hidden` | Starts in the tray, as the autostart entry does. |
| `--profile=DIR` | Keeps the app's data and single-instance lock in `DIR` instead of the system's app data folder. |
| `--lang=LOCALE` | Overrides the UI language for testing (for example `--lang=en-US`). |
| `--manage-printer` | With `--profile`, lets the fax printer program put the printer into the system all the same (the tests); a profile run leaves the system's printers alone otherwise. |
| a `tel:`, `callto:` or `sip:` link | Passes the link to the running instance (or opens confirmation after startup). |

### Policy for administrators

An administrator rolls out one JSON file that the app reads at start and never writes, in a folder
only administrators may change:

| System | File |
|---|---|
| Windows | `%ProgramData%\NeoPBX\policy.json` |
| macOS | `/Library/Application Support/NeoPBX/policy.json` |
| Linux | `/etc/neopbx/desktop-policy.json` |

| Member | Effect |
|---|---|
| `fax_printer` | `false` fixes the printer off. `true` fixes it on in the native app; in Electron it leaves the choice to the person. An absent key leaves the choice to the person in both. The native app uses `/etc/neopbx/policy.json` on Linux; the Windows and macOS paths are the same. |

Unknown members are ignored, so a newer file works with an older app. The native app reads more
members (the server, starting at sign-in, phone links, shortcuts, the page for incoming calls and
the updates), and the Windows MSI presets the server with `SERVER=`; both are in
[mobile.md](mobile.md).

### Security and threat model

The app follows [Electron's security checklist](https://www.electronjs.org/docs/latest/tutorial/security)
and treats a configured NeoPBX server as a network peer that could be compromised. A hostile page
served from a configured phone system cannot reach local files, the shell, the app's settings pages
or any other phone system's session:

| Threat | Control |
|---|---|
| Renderer escapes sandbox or loads Node APIs | `app.enableSandbox()`, `sandbox: true`, `contextIsolation: true`, `nodeIntegration: false`, `webSecurity: true`, `allowRunningInsecureContent: false`, `webviewTag: false`, `navigateOnDragDrop: false`. Packaged builds also enable Electron fuses (`runAsNode: false`, `enableNodeOptionsEnvironmentVariable: false`, `enableNodeCliInspectArguments: false`, `enableEmbeddedAsarIntegrityValidation: true`, `onlyLoadAppFromAsar: true`, `enableCookieEncryption: true`, `grantFileProtocolExtraPrivileges: false`). |
| Compromised server navigates to `neopbx-app://` settings or opens local `file://` URLs | Server windows allow navigation only to their own configured origin (plus HTTPS pages for 10 minutes after `/api/auth/oidc/` starts an identity provider sign-in). Renderer navigation to `neopbx-app://` is always denied (`decideNavigation` with role `'server'`), and system session partitions register `neopbx-app:` only for `offline.html` and its stylesheet/script/fonts. External links open in the default browser only for `https:`, `http:` and `mailto:`; `file:`, `javascript:` and `data:` are refused. |
| Compromised server reads another phone system's cookies, storage or devices | Each phone system uses its own Electron session partition (`persist:neopbx-sys_<id>`, or `persist:neopbx` for a migrated v1 server). Removing a system destroys its window and clears storage, HTTP cache, auth cache and code cache for that partition. Permission checks bind every request to that partition's own configured origin. |
| Cross-origin iframe or IdP page invokes the desktop bridge or requests hardware permissions | The preload exposes `window.neopbxDesktop` only when `window === window.top` and `location.origin === server`. The main process validates `e.sender.id`, `e.senderFrame === mainFrame` and `parseOrigin(senderFrame.url) === host.system.origin` on every bridge IPC message (`canUseBridgeFrame`). Permission and HID/display-capture handlers also require the requesting URL and frame origin to match the system's origin. |
| Compromised background server hijacks window focus or spoofs another system | `switchSystem(id)` is accepted only from the currently active (front) phone system (`canSwitchSystemFromRenderer`). The bridge snapshot exposes system IDs, names and call states only; server origins and partition names are never sent to renderers. |
| Compromised server silently grabs HID/USB/serial hardware or captures the screen | USB and serial device permissions are always denied (`allowDevicePermission`). WebHID requires explicit user selection in the Quiet HID chooser per session (`select-hid-device`); granted devices are tracked per system and removed on `hid-device-revoked`. Screen sharing requires explicit selection in the Quiet screen picker (`setDisplayMediaRequestHandler`). |
| Compromised server injects forged payloads over the bridge | Every field crossing IPC is validated by allowlists and length bounds in both `preload.ts` and `main.ts` (`bridge.ts`): call IDs, numbers, display names (no control characters), statuses, badge counts, recent numbers and lifecycle events. Invalid reports are discarded without changing state. |
| Man-in-the-middle certificate attack | `app.on('certificate-error')` always prevents default and calls `callback(false)`. There is no override button or flag. |
| Unintended call from a malicious web page link | `tel:`, `callto:` and `sip:` links normalise and show a confirmation dialog before dialling; emergency numbers always require explicit confirmation with Cancel focused first. |
| Leaking secrets in logs or config | Server URLs are sealed with OS key stores via `safeStorage` (DPAPI on Windows, Keychain on macOS, Secret Service or KWallet on Linux) when available. The app stores no passwords or API tokens. Logs and diagnostics reports redact bearer tokens, cookies, passwords, secret query parameters and phone numbers (`diagnostics.ts`). |

`apps/desktop/src/policy.ts` and `apps/desktop/src/bridge.ts` keep all security and validation
rules as pure functions with one or more unit tests per rule (`tests/unit/policy.test.ts`,
`tests/unit/bridge.test.ts`).

### The bridge

The preload exposes `window.neopbxDesktop` on the top-level frame of each configured phone system's
origin. Existing web caller code (`web-ui/src/lib/desktop/bridge.ts`) checks `version === 1` and
uses `onDial`, `onCallAction` and `reportState`; the additional members are additive so older and
newer web caller builds both work.

| Member | Direction | What it does | Checked |
|---|---|---|---|
| `version` | read-only | `1` | |
| `deviceName` | read-only | First label of the computer's host name, sent by each system's web caller to name this install's device on that server ([own-devices.md](own-devices.md)) | Letters, digits, `-` and `_`, up to 40 chars (`deviceNameHint`) |
| `onDial(listener)` | app to page | Delivers `{ number, call }`. `call: true` dials at once (dial shortcut, tray redial, link Call button); `call: false` prefills the dial pad. Returns an unsubscribe function. Up to three requests queue before the first listener attaches. | `number` matches `^\+?[0-9*#]{1,32}$`; `call` is boolean |
| `onCallAction(listener)` | app to page | Delivers `{ action, call_id }`. `answer` and `decline` come from the incoming call window, native notification actions or the Answer shortcut; `hangup` comes from the Hang up shortcut; `hold` is sent when answering a call on another phone system while this system has a live call; the page refuses it for an emergency call and answers with a `reportState` whose `emergency_call` is set. Returns an unsubscribe function. | `action` is `answer`, `decline`, `hangup` or `hold`; `call_id` is 1 to 128 chars of `A-Za-z0-9._:-` (or empty string for `hangup`/`hold` fallback) |
| `reportState(state)` | page to app | Sends `{ registration, in_call, ringing, active_calls?, emergency_call?, user_status?, status_names?, missed_calls?, unread_voicemails?, unread_chats?, recent_numbers? }`. Drives tray state, badges, incoming alerts, notifications, power save blocker and the call page trigger. | `registration` in allowed enum; up to 10 items in `ringing` and `active_calls`; `emergency_call` is `ringing` or `talking` while an emergency call is up that the person did not put on hold; numbers up to 64 chars and names up to 80 chars without control chars; `user_status` in `available`, `away`, `dnd`, `custom_1`, `custom_2`; `status_names` strings up to 40 chars; badge counts integers 0 to 9999; up to 3 `recent_numbers` |
| `mayTakeCall(callId)` | page to app | Before the page dials (`''`), answers or resumes a call: returns a promise of `go`, `stay` (the person stays in an emergency call on another phone system) or `unasked` (they could not be asked). With the last two the page changes nothing and the call rings on; with `unasked` it says why. The app asks on the page that has the emergency call (`onBesideQuestion`), one question at a time, about the call the person turned to last. After a no the same page asks again only 3 seconds later. After a yes the same call comes back from hold without a question while that emergency call lasts. When the emergency call ends before the answer, a ringing call goes on, anything else only within a minute. | `callId` is `''` or 1 to 128 chars of `A-Za-z0-9._:-` |
| `emergencyDialled()` | page to app | The person dials an emergency number. The page waits for nobody; an open question goes. | sender must be a configured system's main frame |
| `onBesideQuestion(listener)` and `getBesideQuestion()` | app to page | The question to show beside this page's emergency call, `{ id }`, or `null` for none: whether the person takes a call on another phone system. `getBesideQuestion` is for a page that loaded meanwhile. The first returns an unsubscribe function. | validated object |
| `besideQuestionShown(id, inSight)` | page to app | The page has the question on its screen; only then it comes to the front. `inSight` says whether the person can see the page, and is said again whenever that changes. Without this within a second, or after 20 seconds out of sight (minimised, or behind the lock screen), the question closes and counts as not asked. | only from the page that was asked, and only for the open question |
| `answerBesideQuestion(id, take)` | page to app | The person's answer to that question. | as `besideQuestionShown` |
| `getSystems()` | page to app | Returns `Promise<{ activeId, systems: [{ id, name, active, status, in_call, ringing_count, unread_count }] }>` so the web caller's phone system switcher can list systems without seeing origins or partitions. | validated against `SystemsSnapshot` schema; sender must be a configured system's main frame |
| `onSystemsChange(listener)` | app to page | Fires with the same `SystemsSnapshot` whenever systems are added, renamed, reordered, removed, switched or change status. Returns an unsubscribe function. | validated snapshot |
| `switchSystem(id)` | page to app | Switches the front window to configured system `id` without reloading. Returns `Promise<boolean>`. | `id` matches `^[a-z0-9_-]{1,32}$`; allowed only when called from the currently active system |
| `openSystemsManager()` | page to app | Opens the desktop app's settings window to add, rename, reorder or remove phone systems. | sender must be a configured system's main frame |
| `onStatusChange(listener)` | app to page | Fires with a `UserStatus` (`available`, `away`, `dnd`, `custom_1`, `custom_2`) when the person changes their status from the tray menu (the desktop app also updates `/api/extensions/{id}/status` directly when possible). Returns an unsubscribe function. | allowed status enum |
| `onSystemEvent(listener)` | app to page | Fires on desktop lifecycle events: `{ type: 'suspend' | 'resume' | 'lock-screen' | 'unlock-screen' }`, `{ type: 'network', online: boolean }`, `{ type: 'dnd', quiet: boolean }`. Returns an unsubscribe function. | validated event union |
| `getSystemQuiet()` | page to app | Returns `Promise<boolean>` indicating whether OS Do Not Disturb or Focus is currently active (for muting ringtone sounds only). | sender must be a configured system's main frame |
| `onFaxPrintouts(listener)` | app to page | Printouts of the fax printer for the Fax tab's sender: `{ open, waiting, since }`. `open` is a printout to open the sender with now, `{ id, name, pages, file }` with `file` one TIFF of fax pages (`image/tiff`) as bytes, or `null`; the app brings the window up first, from the tray too, without reloading it. `waiting` and `since` are the printouts that wait besides it and when the oldest was printed (RFC 3339, `''` for none); the page offers them and opens them only when asked. Subscribing tells the app the page listens: it answers with what waits and with the printout the page's sender held before a reload, never with one it has not opened. Returns an unsubscribe function; when the page's last listener goes (its web caller unmounted without a navigation), the app stops counting on the page. | id, page and waiting counts, the time, and the file's size checked |
| `takeFaxPrintout()` | page to app | **Open** or **Add its pages to this fax**: the oldest waiting printout as above, or `null` | one call per click of the person (a trusted click with the page's transient user activation), checked in the preload; the main process checks the sender is the listening page of the system on screen, its window shown and not minimized |
| `discardFaxPrintouts()` | page to app | **Discard** on the waiting printouts: they are deleted, the sender's stay. Returns how many went | as `takeFaxPrintout` |
| `faxPrintoutDone(ids, result)` | page to app | The sender sent the printouts (`{ sent: true, faxId }`): the app lets them go, follows the fax for its notification, and opens the sender with a printout made meanwhile. Closed (`{ sent: false }`): they wait again, offered | 1 to 50 printout ids the sender holds |

### Platform limitations

| Platform | Known limitations |
|---|---|
| Windows | Global shortcuts work across desktop apps unless another program owns the binding. Taskbar unread counts render as a 16x16 overlay icon capped at `9+`. System Do Not Disturb detection reads the Windows Focus Assist registry value (`WNF` / `CloudStore` or `QuietHours`), which falls back to `false` if unavailable. Screen sharing supports system audio loopback (`audio: 'loopback'`). Unsigned NSIS installers trigger SmartScreen warnings (#525). |
| macOS | Screen sharing requires the user to grant Screen Recording permission in System Settings; Electron's `desktopCapturer` loopback audio is not enabled on macOS. Native notification Answer and Decline buttons appear when alerts are allowed (`NSUserNotificationAlertStyle: alert`). Do Not Disturb / Focus detection reads macOS Focus assertions and Notification Center defaults, failing open to `false` if restricted. Unsigned `arm64` and `x64` `.dmg` images trigger Gatekeeper warnings until signed and notarised (#525). |
| Linux | Global shortcuts (`globalShortcut`) and reading the primary selection work on X11; several Wayland compositors block global shortcuts or cross-app selection reads without portal approval. Launcher badge counts (`app.setBadgeCount`) depend on desktop environment support (Unity/GNOME Dash-to-Dock/KDE); the tray icon indicator always updates as fallback. Native notification action buttons depend on the desktop's notification daemon (GNOME Shell and KDE Plasma support them). System audio loopback in `desktopCapturer` is unavailable on Linux. Do Not Disturb checks GNOME `show-banners` and KDE `kreadconfig`, failing open to `false` on other desktops. |

### Building and testing

```sh
cd apps/desktop
npx -y npm@11.6.2 ci
npx tsc --noEmit
npx vitest run                     # unit tests for policy, bridge, config, systems, links, hotkeys, diagnostics, texts
node build.ts                      # dist/: main process, preloads, Quiet pages, fonts, 26 languages
npx electron .                     # runs the app
npx playwright test e2e/multi-system.spec.ts
NEOPBX_URL=... E2E_SECRETS_DIR=... xvfb-run -a npx playwright test e2e/desktop.spec.ts
node build-fax-printer.ts          # the fax printer program into build/fax-printer/<os>-<arch> (needs Go)
NEOPBX_URL=... E2E_SECRETS_DIR=... FAX_E2E=cups xvfb-run -a npx playwright test e2e/fax-printer.spec.ts
FAX_INSTALLED_APP=<installed app> npx playwright test e2e/fax-installed.spec.ts
DESKTOP_CALL_URL=... DESKTOP_CALL_SECRETS_DIR=... xvfb-run -a npx playwright test e2e/asterisk-call.spec.ts
npx electron-builder --publish never -c.extraMetadata.version="$(cat ../../VERSION)"
```

Three Electron Playwright suites test the packaged main process and preloads:

- `e2e/multi-system.spec.ts` runs anywhere against two local fake NeoPBX servers: adding systems
  with isolated partitions, instant switching without reloading, background focus-hijack refusal,
  background ringing during an active call, `#528` answered call-page trigger, native notification
  Decline action, `tel:`/`sip:`/emergency confirmation, mic and camera permissions, blocking server
  navigation to `neopbx-app://`, unreachable page with backoff and recovery, certificate error
  refusal without click-through, redacted diagnostics export, and rename/reorder/remove wiping the
  removed system's partition.
- `e2e/desktop.spec.ts` runs against the `main` instance of the test stack ([test-stack.md](test-stack.md))
  and tests v1-to-v2 profile migration, first-start validation, real login into `/phone`, `tel:`
  confirmation onto the dial pad, the mini window, external navigation, permissions and the
  incoming call window.
- `e2e/asterisk-call.spec.ts` (#527) runs in CI job `desktop-calls` against a seeded NeoPBX server
  paired with a real Asterisk container: two Electron desktop instances (`e2e_owner` on 200 and
  `e2e_receptionist` on 202) register over `/ws/sip`, place a real call, answer from the hidden
  callee's incoming call window through the bridge, verify two-way audio by frequency (Goertzel
  blocks at 1700 Hz and 2700 Hz), test mute silence and hang up.

CI job `apps` builds unsigned installers on Linux (AppImage, deb, rpm), Windows (NSIS) and macOS
(dmg for `arm64` and `x64`) as the artifacts `desktop-Linux`, `desktop-Windows` and
`desktop-macOS`. The Linux package maintainer stays `NeoPBX <support@neode.sk>` per decision P50
and #569, matching the contact address on the website's legal pages.

### Signing, notarising and updates

The installers are unsigned: Windows SmartScreen and macOS Gatekeeper warn about them. Signing
needs the owner's keys, which plug into electron-builder through its environment variables:

| System | Variables |
|---|---|
| Windows | `WIN_CSC_LINK` (the code signing certificate as a base64 `.pfx` or a path) and `WIN_CSC_KEY_PASSWORD` |
| macOS | `CSC_LINK` and `CSC_KEY_PASSWORD` (the Developer ID Application certificate), then for notarising `APPLE_ID`, `APPLE_APP_SPECIFIC_PASSWORD` and `APPLE_TEAM_ID` with `mac.notarize: true` in `electron-builder.yml` |
| Linux | none for the AppImage, deb and rpm; their checksums can be signed with the release key once it exists |

Once the keys are GitHub secrets, the CI job drops `CSC_IDENTITY_AUTO_DISCOVERY: 'false'` for the
release build. Updates need signed releases too: `src/updater.ts` is the seam (an `Updater` with
`check` and `install`), and the app ships with `NoUpdater`, so it never downloads code.

## The browser extension

A Manifest V3 WebExtension from one source: `node build.ts` writes `dist/chromium` (a service
worker) and `dist/firefox` (an event page, Firefox 128 or newer).

### Permissions

| Permission | Why |
|---|---|
| `activeTab` | "Find numbers on this page once" and the context menu work on the page the person is on, without a host permission |
| `contextMenus` | "Call the selected number" |
| `scripting` | Registers the content script for the sites the person switched on, and shows the result line on a page |
| `storage` | The server, the token and the settings, in this browser profile only |
| Optional host permissions | Asked for one site at a time: the server at the pairing, and each site the person switches on in the popup. "Every site" only when the person chooses it in the settings, with the browser's own question |

The extension never asks for every site by default and has no remote code.

### Pairing

The device flow of RFC 8628, with a code the person types:

1. Settings: the person types the server's address. The browser asks for access to that server.
   `GET /api/health` must answer `product` `neopbx`.
2. The extension makes a random poll secret (32 bytes, base64url) and starts a pairing with it
   (`POST /api/clicktocall/pairings`, the secret as `Authorization: Bearer`). It shows the code
   (`WDJB-MJHT`) and opens the server's page Click to call (`/phone/click-to-call`).
3. The person signs in there, types the code, sees which browser asks and from which address,
   and approves or denies. Only someone who sees the extension's screen knows the code, so a
   link alone cannot pair anyone.
4. The extension polls (`POST /api/clicktocall/pairings/{id}/token`, every three seconds) and
   gets the token once. A pairing lasts ten minutes: after that it gives no token, approved or
   not.

The token is an API token with the purpose `click_to_call`: it holds no permission and reaches only
`GET /api/clicktocall/me`, `GET /api/clicktocall/calls`, `POST /api/clicktocall/call`,
`GET /api/emergency/numbers`, `GET /api/tokens/current` and revoking itself; every other route
answers 403 `token_purpose`. It works 365 days. Click to call places phone numbers only: a number
that begins with `*` or `#` (after the code that hides or shows the caller's number) is a dial code
and is refused with `click_to_call_dial_code`; tones after a comma may hold `*` and `#`, and
whatever the server's number plan reads as an emergency number is placed before this check. A call
placed with a token is never the person's own call for what changes their settings (P147a): only
a person signed in to the console or an app for themselves places one, never an administrator
signed in as them. The page Click to call lists the paired browsers
with End access…; they also show under API tokens. Unpair in the extension's settings revokes the
token and drops the server's host permission.

Only the extension's own pages and background can read the pairing token. Chromium limits local
extension storage to those contexts. Firefox keeps the token in the extension's own origin and
moves an existing pairing there on upgrade. The script that marks phone numbers on a site asks
the background for the server's origin so it can leave the console alone.

### Numbers on pages

`src/detect.ts`, with the server's number plans (`neopbx-server/numbering/countries`) built in. The
national form is the one of the paired server's country, else of the browser's region (`de-AT` is
Austria), else Germany. Conservative,
because a link on a price is worse than a number left as text:

- international with a plus, 8 to 15 digits: `+49 30 23125000`, `+49 (0)30 23125-000`;
- international with the plan's prefix and a separator: `0049 30 23125000`;
- national with the national prefix, a separator other than a dot, and the plan's length:
  `030 23125000`, `(030) 2312-5000`, `030/23125000`;
- national in a country whose plan has no national prefix (Italy, Luxembourg and others), a
  separator other than a dot, and the plan's length: a number that starts with a 0 the plan counts
  to the number (at least 8 digits) or with one of the plan's mobile ranges (at least 9 digits),
  unless it reads as an amount (`621 123 456`) or a date (`06 12 2026`); any other number only right
  after a phone word (`Tél. 4796 1234`). The plan's emergency numbers and help lines stay text in
  this form.

Refused: an emergency number or help line beside another number (`112 / 118`, `030 23125 / 112`),
dates, versions and addresses with dots, a currency or unit next to it, a decimal number,
a range (` - `), a run glued to a word, digits without any separator, and a run after a word that
names an id (order, invoice, IBAN, customer, ticket, ...) unless a phone word (Tel, phone, Fon,
mobile, ...) stands there too. Links, form fields, code, editable text and hidden text keep their
numbers; a page gets at most 500 links. The links are `tel:` links with a dotted line in the page's
own colour; a click calls through the extension, and so does a click on a `tel:` link the page has
itself. Only a click the person makes calls: a click a page's script makes calls nothing, and
neither does a link of the page that copies the extension's marking. The server's own pages never
get links.

A page decides where its own links go and what they say, and it can restyle or move the
extension's links. So the first call to a number from a site opens the extension's own window
(not part of the page, which cannot cover or click it): it shows the number the extension parsed,
never the link's text, and the site, with Cancel focused and Call. After Call, the same number on
the same site calls at once until the browser closes; the extension remembers up to 200 such pairs
in its session storage. Emergency numbers always ask, also from "Call the selected number", and
are never remembered: those of the paired server (`GET /api/emergency/numbers`, read at the
browser's start, after a pairing and again before a link or a selection is decided, waiting at
most 1.5 s before the kept list decides, and kept in the extension's storage for when the server
cannot be reached), or, before the extension has the list, those of every country a server can be
in and the common ones (`apps/desktop/src/numbers.ts`). A request in the
window works once and runs out after five minutes.

Where links appear:

- **Only on sites I switch on** (the default): the popup's switch "Find numbers on <site>" asks the
  browser for that one site. The settings list the sites with Remove.
- **On every site except blocked ones**: the browser asks once for every site; the settings keep a
  block list.
- **Find numbers on this page once** in the popup works on any page through `activeTab`.

### Calling

A click on a link (after the window above where it asks), "Call the selected number" in the context
menu, the popup's number field and Call back in its list all place the call with
`POST /api/clicktocall/call`: the person's phones ring (or
the one chosen under Ring in the settings), and once one answers the number is dialled from there
with every rule of a dialled call. A line on the page says "Your phone rings. Answer it to call
…", or the server's reason why not. A token the server refused (401) marks the pairing as ended.

### Building and testing

```sh
cd apps/browser-extension
npx -y npm@11.6.2 ci
npx tsc --noEmit
npx vitest run
node build.ts --zip                # dist/chromium, dist/firefox and a zip per browser
node build.ts --test               # the test build: it may reach 127.0.0.1 without asking
E2E_LIVE_URL=... E2E_LIVE_SECRETS_DIR=... npx playwright test
```

The browser tests (`e2e/extension.spec.ts`) load the unpacked test build into Chromium against the
`live` instance of the test stack (with the simulated Asterisk): pairing with the code approved on
the console page, links on a test page (and none on a price, a date or an order number), a call
from a link through the confirmation window and a second one without it, the page's own `tel:` link
showing the number it calls with Cancel and then Call, the popup's account, number field and last
calls, and unpairing, after which the server refuses the token. CI keeps the zips as the artifact
`browser-extension`. Publishing in the Chrome Web Store, Microsoft Edge Add-ons and Firefox Add-ons
needs the owner's developer accounts.

## The server's side

| Route | Who | |
|---|---|---|
| `POST /api/clicktocall/pairings` | the extension, with its poll secret | Starts a pairing. As many per address in 15 minutes as `NEOPBX_RATE_LIMIT_LOGIN` allows sign-in attempts. |
| `POST /api/clicktocall/pairings/{id}/token` | the extension, with its poll secret | The pairing's state, and the token once. |
| `POST /api/clicktocall/pairings/check` | a browser session | The pairing that waits for a code. |
| `POST /api/clicktocall/pairings/approve` | a browser session with an extension | Approves it. |
| `POST /api/clicktocall/pairings/deny` | a browser session | Denies it. |
| `GET /api/clicktocall/me` | the click-to-call token, a browser session, the app or a full token (a scoped token gets 403 `token_not_for_self`) | The account, its extension and the extension's devices with their registration. |
| `GET /api/clicktocall/calls` | the click-to-call token, a browser session, the app or a full token (a scoped token gets 403 `token_not_for_self`) | The last calls of one's own extension. |
| `POST /api/clicktocall/call` | the click-to-call token, a browser session, the app or a full token (a scoped token gets 403 `token_not_for_self`) | Calls a number from one's own extension. |

The code is checked like a sign-in: a person may send twice `NEOPBX_RATE_LIMIT_LOGIN` codes in 15
minutes. The store keeps only the SHA-256 of the poll secret and of the code
(`click_to_call_pairings`, deleted a day after they ran out). Audit entries:
`clicktocall.pairing_approved`, `clicktocall.pairing_denied`, `clicktocall.token_issued` and
`call.started` (with `via` `click_to_call`). The code is in `neopbx-server/clicktocall` and
`console/routes/clicktocall`; the page is `web-ui/src/routes/(console)/click-to-call`.
`GET /api/health` answers `product` `neopbx` for both apps.

The web caller takes `/phone?dial=<number>` too: the number goes into the dial field, ready to
call.

## Not built yet

- Signed and notarised installers, and updates (the seam is there): #525.
- Publishing the extension in the stores: #526.
- Setting up the phone apps by QR code from the desktop app, which waits for the web caller's QR
  sign-in (#397): #530.
- Themes of its own: the app follows the system's light or dark mode and the web caller's theme.
