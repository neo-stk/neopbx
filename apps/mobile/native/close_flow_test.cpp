// Checks native/close_flow.h; the Linux smoke test (tool/ci_desktop_smoke.sh)
// compiles and runs it. Exits 0 when every check holds.
#include <cstdio>

#include "close_flow.h"

namespace {
int failures = 0;
void Check(bool ok, const char* what) {
  std::printf("%s: %s\n", ok ? "ok" : "FAIL", what);
  if (!ok) failures++;
}
}  // namespace

int main() {
  CloseFlow flow;
  Check(flow.OnRequest() == CloseStep::kAskApp, "the first close asks the app to write its log");
  Check(flow.OnRequest() == CloseStep::kWait, "a second close while it writes waits for the same answer");
  Check(flow.OnRequest() == CloseStep::kWait, "and a third");
  Check(flow.OnWritten(), "the answer closes the window");
  Check(!flow.OnWritten(), "the time limit after the answer closes nothing twice");
  Check(flow.OnRequest() == CloseStep::kClose, "the close the answer sent goes through");

  CloseFlow quit;
  quit.OnQuit();
  Check(quit.OnRequest() == CloseStep::kClose, "the app's own quit closes without asking again");

  CloseFlow timeout;
  Check(timeout.OnRequest() == CloseStep::kAskApp, "asked");
  Check(timeout.OnWritten(), "the time limit closes when no answer came");
  Check(!timeout.OnWritten(), "a late answer closes nothing twice");

  std::printf("%d failed\n", failures);
  return failures == 0 ? 0 : 1;
}
