// Paths of the files the generators read and write, relative to apps/mobile
// (the folder `dart run` and `flutter test` start in).

/// The design tokens shared with the web caller.
const tokensJsonPath = '../../design/quiet/tokens.json';

/// The Dart file made from [tokensJsonPath].
const tokensDartPath = 'lib/design/tokens.g.dart';

/// The server's OpenAPI description.
const openApiPath = '../../neopbx-server/openapi/openapi.json';

/// The typed API client made from [openApiPath].
const apiDartPath = 'lib/core/api/generated/neopbx_api.g.dart';

/// The members of the server's answers that a released server does not send, and what the app reads
/// instead. Kept by `dart run tool/older_servers.dart`.
const olderServersPath = 'tool/older_servers.json';

/// The product's language files: the console, the web caller and the apps.
const productLangDir = '../../neopbx-server/console/static/files/lang';

/// The product keys the app uses, with the names they have in the app.
const appKeysPath = 'l10n/keys.json';

/// The app's ARB files, written from [productLangDir].
const arbDir = 'lib/l10n/arb';

/// The server's contract goldens, the fake server's recorded answers.
const goldenCasesDir = '../../neopbx-server/console/contract/testdata/golden/cases';

/// The third-party notices at the top of the repository.
const thirdPartyNoticesPath = '../../THIRD_PARTY_NOTICES.md';

/// The pinned packages of the phone app.
const pubspecLockPath = 'pubspec.lock';

/// The generated open-source licences table from [pubspecLockPath] and
/// [thirdPartyNoticesPath].
const licencesDartPath = 'lib/core/licences.g.dart';

/// The shared DPoP test vectors verified by both Go and Dart.
const dpopVectorsPath = '../../neopbx-server/console/appsession/testdata/dpop_vectors.json';

/// The tz database's folder with zone.tab and tzdata.zi (its version), as a
/// system ships it.
const tzdataDir = '/usr/share/zoneinfo';

/// The table of time zones and their countries made from [tzdataDir].
const timeZoneCountriesPath = 'lib/core/platform/time_zone_countries.dart';
