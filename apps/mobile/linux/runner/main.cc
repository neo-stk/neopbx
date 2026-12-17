#include "fax_window.h"
#include "my_application.h"

int main(int argc, char** argv) {
  // The fax window's process runs beside the app: not handed to it as a second start
  g_autoptr(MyApplication) app = my_application_new(fax_window_wanted(argc, argv));
  return g_application_run(G_APPLICATION(app), argc, argv);
}
