// What a request to close the window does when the app has no tray: the app
// first writes what its log still holds ("beforeQuit",
// lib/core/platform/desktop_window.dart), then the window closes. Shared by
// the Windows and Linux runners; native/close_flow_test.cpp checks it.
#ifndef NEOPBX_NATIVE_CLOSE_FLOW_H_
#define NEOPBX_NATIVE_CLOSE_FLOW_H_

enum class CloseStep {
  // Ask the app to write its log, and close when it answers or its time is up.
  kAskApp,
  // The app is writing: this request waits for the same answer.
  kWait,
  // Close the window now.
  kClose,
};

class CloseFlow {
 public:
  // A request to close the window: the first asks the app, every one while
  // it writes waits, and once it has written (or quit by itself) the window
  // closes.
  CloseStep OnRequest() {
    switch (state_) {
      case State::kOpen:
        state_ = State::kWriting;
        return CloseStep::kAskApp;
      case State::kWriting:
        return CloseStep::kWait;
      case State::kClosing:
        return CloseStep::kClose;
    }
    return CloseStep::kClose;
  }

  // The app answered, or its time ran out: true the first time, when the
  // window is to be closed.
  bool OnWritten() {
    if (state_ == State::kClosing) return false;
    state_ = State::kClosing;
    return true;
  }

  // The app quits by itself, its log written.
  void OnQuit() { state_ = State::kClosing; }

 private:
  enum class State { kOpen, kWriting, kClosing };
  State state_ = State::kOpen;
};

#endif  // NEOPBX_NATIVE_CLOSE_FLOW_H_
