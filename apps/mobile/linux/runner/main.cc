#include <unistd.h>

#include "fax_window.h"
#include "my_application.h"

namespace {

// How long a start waits for an app that closes, and how often it asks.
constexpr gint64 kWait = 30 * G_USEC_PER_SEC;
constexpr gulong kAgain = 200000;
constexpr char kUntil[] = "NEOPBX_START_WAITS_UNTIL";

// The install of a deb or rpm waits until no app runs, and the app is
// started again after it (lib/features/desktop/updates/linux_install.dart):
// a start in between would only keep the update away.
bool update_starts_app() {
  const gchar* ask[] = {"systemctl", "is-active", "--quiet", "neopbx-desktop-update", nullptr};
  gint status = -1;
  return g_spawn_sync(nullptr, const_cast<gchar**>(ask), nullptr,
                      static_cast<GSpawnFlags>(G_SPAWN_SEARCH_PATH | G_SPAWN_STDOUT_TO_DEV_NULL |
                                               G_SPAWN_STDERR_TO_DEV_NULL),
                      nullptr, nullptr, nullptr, nullptr, &status, nullptr) &&
         status == 0;
}

}  // namespace

int main(int argc, char** argv) {
  const gchar* since = g_getenv(kUntil);
  const gint64 until = since != nullptr ? g_ascii_strtoll(since, nullptr, 10) : g_get_monotonic_time() + kWait;
  // Not for the programs the app starts
  g_unsetenv(kUntil);
  // The fax window's process runs beside the app: not handed to it as a second start
  g_autoptr(MyApplication) app = my_application_new(fax_window_wanted(argc, argv));
  const int status = g_application_run(G_APPLICATION(app), argc, argv);
  // An error without a window: the app that runs closes, or ended before it took this start
  if (status == 0 || my_application_opened(app) || g_get_monotonic_time() > until) return status;
  if (update_starts_app()) return 0;
  g_usleep(kAgain);
  // Anew as a whole, with its links: GLib cannot ask twice in one process
  g_autofree gchar* text = g_strdup_printf("%" G_GINT64_FORMAT, until);
  g_setenv(kUntil, text, TRUE);
  execvp(argv[0], argv);
  return status;
}
