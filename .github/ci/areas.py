"""The product's areas: which files belong to one, and which call tests,
browser specs and contract cases test it.

.github/ci/plan.py reads this table for a pull request. A changed file picks
the tests of its area, on top of the core sets below. Main, the nightly run and
a run by hand run every test and read none of this.

  server     folders and files under neopbx-server ("x/*": the files of x
             without its folders)
  web        folders and files under web-ui/src
  words      parts of a file name in the packages every call goes through
             (CALL_SHARED), so engine/transfer.go picks the transfer tests
  calls      files of neopbx-server/calls and calls/faxcalls, without _test.go
  browser    specs or folders under web-ui/e2e
  contract   groups of the contract cases (testdata/golden/cases)

table_test.py fails when a call test file, a browser spec, a contract group, a
route package or a folder of the web app is in no area, and says which: a new
one is added to its line here. Until then it is safe: a changed file no area
knows runs every browser spec and every contract case, and a test no area knows
runs whenever its kind of test does.
"""

AREAS = {
    "accounts": {
        "server": ["auth", "console/authn", "console/session", "console/appsession", "console/identity", "console/passkeys",
                   "console/passwordlinks", "console/allowfrom", "console/signinproof", "console/signinsettings",
                   "console/emailconfirm", "console/firstowner", "console/invitations", "console/access",
                   "console/admintoken", "console/pictures", "console/securitymail", "console/routes/signin",
                   "console/routes/identity", "console/routes/appsignin", "console/routes/me", "console/routes/users",
                   "console/routes/tokens", "console/routes/roles", "console/routes/people", "console/routes/departments",
                   "console/lifecycle", "console/siplogins", "phonebook", "console/routes/phonebook", "lookup",
                   "console/routes/lookup", "csvfile"],
        "web": ["lib/account", "lib/app-sign-in", "lib/identity", "lib/people", "lib/public", "lib/lookup",
                "routes/(public)", "routes/(console)/account", "routes/(console)/users", "routes/(console)/roles",
                "routes/(console)/departments", "routes/(console)/admin/people", "routes/(console)/tokens",
                "routes/(console)/audit", "routes/(console)/lookup-providers", "routes/(caller)/phone/contacts",
                "routes/(caller)/phone/team",
                "lib/api/accountSettings.ts", "lib/api/identity.ts", "lib/api/impersonation.ts", "lib/api/me.ts",
                "lib/api/passkeys.ts", "lib/api/password-policy.ts", "lib/api/people.ts", "lib/api/users.ts",
                "lib/api/roles.ts", "lib/api/departments.ts", "lib/api/tokens.ts", "lib/api/signin.ts",
                "lib/api/audit.ts", "lib/api/phonebook.ts", "lib/api/lookup.ts"],
        "words": ["callernames", "person"],
        "calls": ["callernames"],
        "browser": ["people", "identity", "app-sign-in.spec.ts", "passkeys.spec.ts", "password-link.spec.ts",
                    "first-run.spec.ts", "idle.spec.ts", "mail/forgot-password.spec.ts", "lookup"],
        "contract": ["auth", "identity", "passkeys", "users", "users-invitations", "users-second-factor", "people",
                     "roles", "departments", "tokens", "me", "who-can-manage", "phonebook", "lookup"],
    },
    "emergency": {
        "server": ["onsite", "numbering", "serverzone"],
        "web": ["lib/dialcodes"],
        "words": ["emergency", "emergencydevices", "failsafe", "sitecountry", "refuse", "guard"],
        "calls": ["emergency_*", "failsafe*", "store_failsafe", "country", "leading_separator", "clicktocall_emergency",
                  "separator_extension", "broken_utf8", "utf8_entry", "raw_invite"],
        "browser": [],
        "contract": ["calling"],
    },
    "hidden-numbers": {
        "server": ["engine/hiddencases"],
        "web": [],
        "words": ["callerprivacy", "hidden", "linename", "helpline", "helplines"],
        "calls": ["hidden_*", "hide_mode", "unreadable_caller", "helplines", "linename"],
        "browser": [],
        "contract": ["helplines"],
    },
    "recordings": {
        "server": ["recording", "transcripts", "storage", "audio", "console/routes/recordings", "speech",
                   "console/routes/speech"],
        "web": ["lib/recordings", "lib/speech", "routes/(console)/recordings", "routes/(console)/recording-rules",
                "routes/(console)/transcripts", "routes/(caller)/phone/history", "lib/api/recordings.ts",
                "lib/api/speech.ts", "lib/settings/tabs/RecordingsTab.svelte", "lib/settings/tabs/SpeechTab.svelte"],
        "words": ["recording", "speech", "transcripts", "mix"],
        "calls": ["recording_*", "recording", "conference_consent", "placedrecord", "phone_recording", "records"],
        "browser": ["recordings", "speech"],
        "contract": ["recordings", "speech"],
    },
    "transfers": {
        "server": ["routepoints", "clicktocall", "console/routes/callcontrol", "console/routes/clicktocall"],
        "web": ["lib/clicktocall", "routes/(console)/click-to-call", "lib/api/clicktocall.ts", "lib/api/routepoints.ts"],
        "words": ["transfer", "add", "move", "pickup", "pickup_request", "callcontrol", "control", "keepermove", "placed",
                  "talk", "hold", "park", "divert", "companion", "companions", "app", "apps"],
        "calls": ["transfer*", "add", "move", "moved_line_call", "pickup_request", "replaces", "redirect", "routepoints",
                  "take", "parkconf"],
        "browser": ["clicktocall"],
        "contract": ["callcontrol", "clicktocall"],
    },
    "queues": {
        "server": ["queues", "supervisor", "monitor", "live", "console/routes/queues", "console/routes/supervision"],
        "web": ["lib/queues", "lib/supervisor", "routes/(console)/queues", "routes/(console)/my-queues",
                "routes/(console)/queue-monitor", "routes/(console)/supervisor", "routes/(console)/switchboard",
                "routes/(console)/wallboard", "routes/(console)/status", "lib/api/queues.ts", "lib/api/supervisor.ts"],
        "words": ["queue", "queues", "monitor", "live", "callback", "dialagain"],
        "calls": ["queue*", "monitor", "live"],
        "browser": ["queues", "supervisor", "call-pages"],
        "contract": ["queues", "queuebreaks", "supervision"],
    },
    "menus": {
        "server": ["ivr", "callflows", "announcements", "schedules", "ringgroups", "incoming", "music", "prompts",
                   "forwarding", "console/routes/ivrmenus", "console/routes/callflows", "console/routes/officehours",
                   "console/routes/ringgroups", "console/routes/incoming", "console/routes/music",
                   "console/routes/prompts", "console/routes/forwarding", "console/routes/callfeatures",
                   "console/routes/mediasettings", "console/media", "conferences", "parking", "hotdesk",
                   "mediaconf"],
        "web": ["lib/ivr", "lib/callflows", "lib/incoming", "lib/officehours", "lib/ringgroups", "lib/prompts",
                "lib/announcements", "lib/forwarding", "lib/callfeatures", "lib/media", "routes/(console)/call-flows",
                "routes/(console)/receptionists", "routes/(console)/office-hours", "routes/(console)/ring-groups",
                "routes/(console)/paging-groups", "routes/(console)/music-on-hold", "routes/(console)/prompts",
                "routes/(console)/admin/incoming-calls", "routes/(console)/conference-rooms", "routes/(console)/parking",
                "routes/(console)/hot-desking", "routes/(console)/statuses", "lib/api/ivr.ts", "lib/api/callflows.ts",
                "lib/api/incoming.ts", "lib/api/schedules.ts", "lib/api/ringgroups.ts", "lib/api/prompts.ts",
                "lib/api/announcements.ts", "lib/api/media.ts", "lib/api/forwarding.ts", "lib/api/conferences.ts",
                "lib/api/parking.ts", "lib/api/hotdesk.ts", "lib/settings/tabs/CallFlowLimitsTab.svelte",
                "lib/settings/tabs/call-flow-limits.ts", "lib/settings/tabs/MediaTab.svelte"],
        "words": ["ivr", "flow", "groups", "hours", "announcement", "dtmf", "conference", "forward", "features", "ring",
                  "parkconf", "music", "destination", "destinations", "tones"],
        "calls": ["ivr", "ivr_bridge", "callflows*", "announcements", "ringgroups", "music", "prompts", "prompt_sets",
                  "ringtone", "forwarding", "conference_calls", "parkconf", "incoming", "playtrace", "answers_itself"],
        "browser": ["ivr", "callflows", "announcements", "officehours", "ringgroups", "incoming", "music", "forwarding",
                    "callfeatures", "settings/call-flow-limits.spec.ts", "settings/media.spec.ts"],
        "contract": ["ivr", "callflows", "announcements", "officehours", "ringgroups", "incoming", "music", "prompts",
                     "media", "conferences", "parking", "hotdesk", "statuses"],
    },
    "voicemail": {
        "server": ["voicemail", "console/routes/voicemail"],
        "web": ["lib/voicemail", "routes/(console)/voicemail", "routes/(caller)/phone/voicemail", "lib/api/voicemail.ts"],
        "words": ["voicemail"],
        "calls": ["voicemail*"],
        "browser": ["voicemail"],
        "contract": ["voicemail"],
    },
    "fax": {
        "server": ["fax", "faxprinter", "ipp", "faxresults.go", "console/routes/fax", "pdfdoc"],
        "web": ["lib/fax", "routes/(console)/fax", "routes/(caller)/phone/fax", "lib/api/fax.ts",
                "lib/settings/tabs/FaxTab.svelte", "lib/settings/tabs/fax-values.ts", "lib/caller/FaxSendSheet.svelte"],
        "words": ["fax", "faxlisten", "faxpace", "faxprogress"],
        "calls": ["faxcalls/*"],
        "browser": ["fax"],
        "contract": ["fax"],
    },
    "lines": {
        "server": ["lines", "providers", "sipkeep", "realnet", "bridges", "sites", "sbc", "failover", "livetrunks.go",
                   "ports.go", "console/routes/bridges", "console/routes/sites", "carriersim"],
        "web": ["lib/lines", "lib/trunks", "lib/bridges", "lib/sites", "lib/callrules", "routes/(console)/trunks",
                "routes/(console)/admin/lines", "routes/(console)/bridges", "routes/(console)/sites",
                "routes/(console)/numbers", "routes/(console)/call-rules", "lib/api/trunks.ts", "lib/api/bridges.ts",
                "lib/api/sites.ts", "lib/api/callrules.ts"],
        "words": ["register", "bulkreg", "signin", "second", "external", "nat", "natcheck", "trunk", "trunks",
                  "trunknames", "names", "outbound", "outside", "outsidelines", "bridge", "samehosts", "password",
                  "credentials", "limits", "calllimits_total", "numbers", "dids", "order", "transports", "routing"],
        "calls": ["line*", "down_line", "ipv6_line", "own_number_line", "second_server", "shared_address", "silent_line",
                  "slowprovider", "refused_signin", "refusal", "bulk_registration", "block_*", "provider_dns", "nat",
                  "behind_nat", "external_name", "other_domain", "routing", "realnet", "bridge*", "connection"],
        "browser": ["lines", "bridges", "sites", "calling"],
        "contract": ["lines", "bridges", "sites", "calling"],
    },
    "phones": {
        "server": ["provisioning", "certs", "presence", "doors", "console/routes/provisioning", "console/routes/presence",
                   "console/routes/doors", "console/routes/owndevices", "console/routes/certificates", "phonefarm"],
        "web": ["lib/phones", "lib/presence", "lib/extensions", "routes/(console)/phones", "routes/(console)/devices",
                "routes/(console)/extensions", "routes/(console)/admin/devices", "lib/api/phones.ts",
                "lib/api/presence.ts", "lib/api/extensions.ts", "lib/api/owndevices.ts", "lib/api/doors.ts",
                "lib/api/certificates.ts", "lib/settings/tabs/CertificatesTab.svelte",
                "lib/settings/tabs/UploadCertificateDialog.svelte", "lib/settings/tabs/certificates.ts"],
        "words": ["door", "family", "devices", "owndevices", "kept_devices", "replace_device", "holders", "reach",
                  "extensions", "wake", "unseen"],
        "calls": ["stream_register", "door", "blf", "endlogin", "tls_phone", "remote_phone_ipv6", "farm", "push_status",
                  "moved_media"],
        "browser": ["phones", "presence", "extensions", "settings/certificates.spec.ts"],
        "contract": ["phones", "presence", "doors", "extension-pages", "owndevices", "certificates"],
    },
    "web-caller": {
        "server": ["console/sipws", "webpush", "mobilepush", "console/livepush", "console/routes/webcaller",
                   "console/routes/mobilepush"],
        "web": ["lib/webcaller", "lib/caller", "lib/softphone", "lib/desktop", "routes/(caller)/+error.svelte",
                "routes/(caller)/+layout.svelte", "routes/(caller)/phone/+page.svelte", "routes/(caller)/phone/recent",
                "routes/(caller)/phone/settings", "routes/(console)/phone", "lib/api/webcaller.ts",
                "lib/api/history.ts",
                "lib/api/mobile-push.ts", "lib/settings/tabs/MobilePushSettings.svelte", "service-worker"],
        "words": ["opus"],
        "calls": ["web_*", "keeper_reopen", "opus_missing", "socket_loss"],
        "browser": ["webcaller", "shell/caller-shell.spec.ts", "settings/mobile-push.spec.ts"],
        "contract": ["webcaller", "webcallerapp", "mobile-push"],
    },
    "call-records": {
        "server": ["cdr", "reports", "eventlog", "exportfile", "console/routes/callrecords", "console/routes/calling",
                   "console/routes/reports", "console/routes/logs"],
        "web": ["lib/calls", "lib/reports", "lib/logs", "routes/(console)/calls", "routes/(console)/reports",
                "routes/(console)/logs", "lib/api/calls.ts", "lib/api/reports.ts", "lib/api/logs.ts",
                "lib/settings/tabs/CallingTab.svelte"],
        "words": ["journal", "quality", "missed", "trace", "calls"],
        "calls": ["dialled"],
        "browser": ["call-pages", "reports", "calling"],
        "contract": ["calllog", "calling", "callingpages", "reports"],
    },
    "restarts": {
        "server": ["reload", "gate"],
        "web": [],
        "words": ["adopt", "app_snapshot", "snapstore", "conference_takeover", "emergency_takeover", "unheard",
                  "unconfirmed", "background", "pending", "engine", "service"],
        "calls": ["adopt", "deaf_connection", "silent_connect", "late_*", "orphan_scan", "crash_report", "connection", "open_files",
                  "restart_*"],
        "browser": [],
        "contract": [],
    },
    "chat": {
        "server": ["chat", "discord", "discordcalls", "widget", "webhooks", "console/routes/chat",
                   "console/routes/livechat", "console/routes/discord", "console/routes/webhooks",
                   "console/routes/mcp", "events", "console/apievents"],
        "web": ["lib/chat", "lib/livechat", "lib/discord", "lib/integrations", "routes/(console)/chat",
                "routes/(console)/live-chat", "routes/(console)/integrations", "routes/(console)/developer",
                "routes/(console)/admin/messaging", "routes/(caller)/phone/chat", "lib/api/chat.ts",
                "lib/api/livechat.ts", "lib/api/discord.ts", "lib/api/webhooks.ts"],
        "words": ["discord"],
        "calls": ["discord"],
        "browser": ["chat", "livechat", "discord", "integrations"],
        "contract": ["chat", "chat-archive", "live-chat", "discord", "webhooks", "apps"],
    },
    "meetings": {
        "server": ["meetings", "meetingsfence", "console/routes/meetings"],
        "web": ["lib/meetings", "routes/(meeting)", "routes/(console)/meetings", "lib/api/meetings.ts"],
        "words": ["meetings", "guests", "guest"],
        "calls": ["meeting_room"],
        "browser": ["meetings"],
        "contract": ["meetings"],
    },
    "system": {
        "server": ["backup", "updater", "alerts", "security", "sipfirewall", "notifications", "mailtemplates", "timesync",
                   "diskspace", "metrics", "logging", "import3cx", "extkit", "themes", "console/mail", "console/brandmail",
                   "console/branding", "console/housekeeping", "console/serversettings", "console/routes/sysadmin",
                   "console/routes/system", "console/routes/backups", "console/routes/security",
                   "console/routes/settings", "console/routes/mailsettings", "console/routes/overview",
                   "console/routes/pbx", "console/routes/languages", "console/routes/shell", "console/routes/themes"],
        "web": ["lib/backups", "lib/security", "lib/settings", "lib/system", "lib/home", "lib/imports", "lib/pbx",
                "lib/brand", "routes/(console)/admin/+page.svelte", "routes/(console)/admin/settings",
                "routes/(console)/settings", "routes/(console)/system", "routes/(console)/phone-system",
                "routes/(console)/security", "routes/(console)/backups", "routes/(console)/+page.svelte",
                "lib/api/backups.ts", "lib/api/security.ts", "lib/api/settings.ts", "lib/api/system.ts",
                "lib/api/home.ts", "lib/api/imports.ts", "lib/api/mail.ts", "lib/api/pbx.ts", "lib/api/appearance.ts",
                "lib/api/accessibility.ts", "lib/api/console.ts", "lib/api/themes.ts"],
        "words": ["modules", "sipfirewall"],
        "calls": ["attack/*"],
        "browser": ["settings", "system", "security", "home", "mail"],
        "contract": ["system", "sysadmin", "settings", "security", "backups", "mail", "pbx", "console", "i18n", "themes"],
    },
}

# The packages every call goes through. A change there runs the core set, the
# call tests every such change runs (SHARED_CALL_AREAS) and those of the areas its file names say.
CALL_SHARED = ["engine", "calling", "pbx", "asterisk", "calls", "phonefarm", "carriersim", "gate", "sipkeep",
               "console/sipws", "pbxlink.go", "callfeatures.go", "serve_callflows.go", "live"]
SHARED_CALL_AREAS = ["emergency", "restarts"]

# Call test files that belong to no area: the harness's own tests
CALL_HARNESS = ["calls", "harness", "sandbox"]

# What calls import and that is no part of placing one: a change there runs
# no call test in a pull request
NOT_CALLS = ["console", "internal", "lookup", "pbxcli", "updater", "webhooks", "events", "eventlog", "chat", "discord",
             "auth", "faxprinter", "csvfile", "extkit", "themes"]

# About thirty tests of the calls package that every change to a call runs
CORE_CALLS = [
    # in, out, held, over the web, on two devices
    "TestCallBetweenTwoPhones", "TestFirstDeviceToAnswerWins", "TestDTMFCrossesTheCall",
    "TestHoldPlaysMusicToTheOtherSide", "TestWebRTCPhoneAndDeskPhoneCallEachOther",
    "TestDIDCallFromTheSimulatorRingsTheExtension", "TestOutboundCallReachesTheSimulatorWithTheCallerID",
    "TestOutboundFailsOverOn503AndNotOn486", "TestBlockedNumberNeverReachesATrunk",
    "TestTrunkCallLimitSendsTheNextCallToTheNextTrunk",
    # hidden numbers
    "TestAnonymousCallHidesTheNumberAtTheSimulator", "TestACallerWhoHidesTheirNumberIsSeenByNobody",
    "TestNoMessageToAPhoneNamesAHiddenCaller",
    # transfer, queue, group, menu, flow, forward, park, conference, voicemail
    "TestBlindTransferByAPhone", "TestAttendedTransferByAPhone", "TestQueueCallerHearsMusicUntilTheNextAgentAnswers",
    "TestRingAllGroupTheFirstMemberToAnswerTakesTheCall", "TestIVRMenuTakesAKeyAsRFC4733FromTheOutside",
    "TestCallFlowAsksTheShopAndTransfersTheCaller", "TestNoAnswerForwardsToAnotherExtensionWithAudio",
    "TestAPhoneParksACallAndAnotherDialsTheSlot", "TestThreePhonesMeetInAConferenceRoom",
    "TestACallerLeavesAToneAndTheOwnerHearsItInTheMenu",
    # recording and its consent
    "TestRecordingHoldsEachPartyInItsOwnChannel", "TestPausedSpanOfARecordingHoldsNeitherParty",
    "TestACallerWhoAgreesAfterTheQuestionIsRecorded", "TestWhoeverKeepsMissingTheNoticeIsInNoFile",
    # emergency calls, with and without the server
    "TestEveryFormOfAnEmergencyNumberReachesTheEmergencySink", "TestEmergencyCallFromABarredDeviceThroughTheEngine",
    "TestFailsafeEmergencyCallReachesTheEmergencyTrunk", "TestFailsafeRingsTheFallbackForInboundCalls",
    "TestAnEmergencyCallEveryLineRefusesEndsInTheFailsafe",
    # a restart, and the server away
    "TestANewEngineAdoptsATalkingCall", "TestAnEmergencyCallThatRingsAtARestartGoesOnToTheNextLineWhenItsLineFails",
    "TestCallGoesOnWhileTheEngineIsAway",
    # nothing leaves the sandbox
    "TestNothingLeavesTheSandbox",
]
CORE_FAX = ["TestAFaxFromOutsideArrivesIntactOverT38", "TestAFaxToOutsideArrivesIntactAsAudio"]

# The browser specs every change to the server or the console runs, beside
# one call (CORE_BROWSER_CALL)
CORE_BROWSER = ["signin.spec.ts", "signin-fixture.spec.ts", "shell/shell.spec.ts"]
CORE_BROWSER_CALL = "the browser calls a phone and both hear each other|an emergency call goes out without the microphone"
# The specs of what every page is made of: they run with every other spec when
# the shared parts of the web app change
SHARED_BROWSER = ["kit.spec.ts", "fixtures.spec.ts", "flat", "shell"]

# The parts of the web app every page is made of: they run every spec
WEB_SHARED = ["app.d.ts", "app.html", "hooks.client.ts", "hooks.ts", "lib/index.ts", "lib/kit-host.ts", "lib/shell", "lib/state",
              "lib/util", "lib/i18n", "lib/api/client.ts", "lib/api/pages.ts", "routes/+error.svelte",
              "routes/+layout.svelte", "routes/+layout.ts", "routes/(console)/+layout.svelte", "routes/(console)/dev",
              "routes/(console)/kit"]

# Server packages below every route: they run every contract case and the core
# browser specs, but no area's
SERVER_SHARED = ["*", "console/*", "console/store", "console/middleware", "console/httpx", "console/config", "console/i18n",
                 "console/ws", "console/jobs", "console/kit", "console/limits", "console/csrf", "console/linktext",
                 "console/ssrfguard", "console/auditlog", "console/embedfs", "console/static", "console/webui",
                 "console/routes/routeutil", "console/contract", "console/testdata", "internal", "openapi", "pbxcli",
                 "humanize", "money", "examplenumbers", "pinhash", "engine", "calling", "pbx", "asterisk",
                 "cmd/devseed", "third_party", "calls"]
