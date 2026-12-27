#include "fax_window.h"

#include <cstring>

static FlMethodChannel* fax_channel = nullptr;

static void fax_method_cb(FlMethodChannel* channel, FlMethodCall* call, gpointer user_data) {
  GtkWindow* window = GTK_WINDOW(user_data);
  const gchar* name = fl_method_call_get_name(call);
  g_autoptr(FlMethodResponse) response = nullptr;
  if (strcmp(name, "show") == 0) {
    // Raised once for each printout: nothing else raises it
    gtk_window_set_keep_above(window, TRUE);
    gtk_widget_show(GTK_WIDGET(window));
    gtk_window_present(window);
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else if (strcmp(name, "hide") == 0) {
    gtk_widget_hide(GTK_WIDGET(window));
    response = FL_METHOD_RESPONSE(fl_method_success_response_new(nullptr));
  } else {
    response = FL_METHOD_RESPONSE(fl_method_not_implemented_response_new());
  }
  fl_method_call_respond(call, response, nullptr);
}

// Closing it keeps the printout in Fax: the app hears of it and hides it
static gboolean fax_delete_cb(GtkWidget* widget, GdkEvent* event, gpointer user_data) {
  gtk_widget_hide(widget);
  if (fax_channel != nullptr) {
    fl_method_channel_invoke_method(fax_channel, "closed", nullptr, nullptr, nullptr, nullptr);
  }
  return TRUE;
}

void fax_window_register(GtkWindow* window, FlBinaryMessenger* messenger) {
  g_autoptr(FlStandardMethodCodec) codec = fl_standard_method_codec_new();
  fax_channel = fl_method_channel_new(messenger, "org.neopbx.app/fax_process", FL_METHOD_CODEC(codec));
  fl_method_channel_set_method_call_handler(fax_channel, fax_method_cb, window, nullptr);
}

void fax_window_prepare(GtkWindow* window) {
  g_signal_connect(window, "delete-event", G_CALLBACK(fax_delete_cb), nullptr);
}

gboolean fax_window_wanted(int argc, char** argv) {
  for (int i = 1; i < argc; i++) {
    if (g_strcmp0(argv[i], "--fax-window") == 0) return TRUE;
  }
  return FALSE;
}
