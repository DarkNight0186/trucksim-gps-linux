// The native window of Truck Simulator Telemetry for TruckSim GPS on Linux.
//
// The server starts this program and talks to it over stdin and stdout, one line per message, fields separated by tabs and
// escaped like C strings. The window keeps no state of its own: it shows what the server reports and sends back clicks.
#define G_DISABLE_DEPRECATION_WARNINGS
#include <gio/gunixinputstream.h>
#include <gtk/gtk.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define APP "Truck Simulator Telemetry for TruckSim GPS on Linux"
#define FLATPAK_COMMAND "flatpak override --user --device=shm com.valvesoftware.Steam"

static GMainLoop *loop;
static GtkWidget *window, *content, *version_label, *starting, *qr_box, *qr_off, *qr_picture, *qr_left, *addresses, *game_list, *install_list,
    *flatpak, *game_note, *setup_button, *search_button, *sound_note, *device_list, *keyring, *pending_frame, *pending_list;
static GtkTextBuffer *log_buffer;
static GtkWidget *log_view;
static GPtrArray *block; // the lines of the state that is being received
static char *last_qr;
static gboolean was_searching;

static void send_line(const char *command, const char *argument) {
  if (argument != NULL) {
    char *escaped = g_strescape(argument, NULL);
    printf("%s\t%s\n", command, escaped);
    g_free(escaped);
  } else {
    printf("%s\n", command);
  }
  fflush(stdout);
}

// ---- building blocks ----

static GtkWidget *label_new(const char *text, const char *css) {
  GtkWidget *l = gtk_label_new(text);
  gtk_label_set_xalign(GTK_LABEL(l), 0);
  gtk_label_set_wrap(GTK_LABEL(l), TRUE);
  gtk_label_set_wrap_mode(GTK_LABEL(l), PANGO_WRAP_WORD_CHAR);
  gtk_label_set_natural_wrap_mode(GTK_LABEL(l), GTK_NATURAL_WRAP_NONE);
  if (css != NULL) gtk_widget_add_css_class(l, css);
  return l;
}

static GtkWidget *box_new(GtkOrientation orientation, int spacing) { return gtk_box_new(orientation, spacing); }

static void add(GtkWidget *box, GtkWidget *child) { gtk_box_append(GTK_BOX(box), child); }

static void clicked(GtkButton *button, gpointer unused) {
  send_line(g_object_get_data(G_OBJECT(button), "command"), g_object_get_data(G_OBJECT(button), "argument"));
}

static GtkWidget *button_new(const char *text, const char *command, const char *argument) {
  GtkWidget *b = gtk_button_new_with_label(text);
  gtk_widget_set_valign(b, GTK_ALIGN_CENTER);
  gtk_widget_set_halign(b, GTK_ALIGN_START);
  if (command != NULL) {
    g_object_set_data_full(G_OBJECT(b), "command", g_strdup(command), g_free);
    g_object_set_data_full(G_OBJECT(b), "argument", g_strdup(argument), g_free);
    g_signal_connect(b, "clicked", G_CALLBACK(clicked), NULL);
  }
  return b;
}

static GtkWidget *card_new(const char *title, GtkWidget **frame) {
  GtkWidget *f = gtk_frame_new(NULL), *box = box_new(GTK_ORIENTATION_VERTICAL, 10);
  gtk_widget_add_css_class(f, "section");
  gtk_frame_set_child(GTK_FRAME(f), box);
  GtkWidget *heading = label_new(title, "heading");
  gtk_accessible_update_property(GTK_ACCESSIBLE(f), GTK_ACCESSIBLE_PROPERTY_LABEL, title, -1);
  add(box, heading);
  *frame = f;
  return box;
}

static GtkWidget *row_new(gboolean on, const char *title, const char *detail) {
  GtkWidget *row = box_new(GTK_ORIENTATION_HORIZONTAL, 10), *text = box_new(GTK_ORIENTATION_VERTICAL, 0);
  GtkWidget *dot = gtk_label_new("●");
  gtk_widget_add_css_class(dot, on ? "success" : "dim-label");
  gtk_widget_set_valign(dot, GTK_ALIGN_START);
  gtk_accessible_update_state(GTK_ACCESSIBLE(dot), GTK_ACCESSIBLE_STATE_HIDDEN, TRUE, -1);
  add(row, dot);
  add(text, label_new(title, NULL));
  if (detail != NULL && *detail != 0) add(text, label_new(detail, "detail"));
  gtk_widget_set_hexpand(text, TRUE);
  add(row, text);
  return row;
}

static void clear_box(GtkWidget *box) {
  GtkWidget *child;
  while ((child = gtk_widget_get_first_child(box)) != NULL) gtk_box_remove(GTK_BOX(box), child);
}

static void set_note(GtkWidget *label, const char *text) {
  gtk_label_set_text(GTK_LABEL(label), text);
  gtk_widget_set_visible(label, *text != 0);
}

// ---- state from the server ----

static const char *field(char **line, guint n) { return n < g_strv_length(line) ? line[n] : ""; }
static gboolean flag(char **line, guint n) { return strcmp(field(line, n), "1") == 0; }

// changed tells whether the lines of one kind differ from the last time, so that an unchanged list keeps its focus.
static gboolean changed(GtkWidget *list, const char *kinds) {
  GString *all = g_string_new(NULL);
  char **wanted = g_strsplit(kinds, " ", -1);
  for (guint i = 0; i < block->len; i++) {
    char **line = block->pdata[i];
    if (g_strv_contains((const char *const *)wanted, line[0])) {
      char *joined = g_strjoinv("\t", line);
      g_string_append_printf(all, "%s\n", joined);
      g_free(joined);
    }
  }
  g_strfreev(wanted);
  const char *old = g_object_get_data(G_OBJECT(list), "shown");
  gboolean differs = old == NULL || strcmp(old, all->str) != 0;
  if (differs) {
    g_object_set_data_full(G_OBJECT(list), "shown", g_string_free(all, FALSE), g_free);
    clear_box(list);
  } else {
    g_string_free(all, TRUE);
  }
  return differs;
}

#define EACH(kind, line)                         \
  for (guint i_ = 0; i_ < block->len; i_++)      \
    for (char **line = block->pdata[i_]; line != NULL && strcmp(line[0], kind) == 0; line = NULL)

static void show_qr(char **line) {
  gtk_widget_set_visible(qr_box, line != NULL);
  gtk_widget_set_visible(qr_off, line == NULL);
  if (line == NULL) return;
  int seconds = atoi(field(line, 1));
  char *left = seconds >= 60 ? g_strdup_printf("Scan this in the app. Valid for %d:%02d minutes.", seconds / 60, seconds % 60)
                             : g_strdup_printf("Scan this in the app. Valid for %d seconds.", seconds);
  gtk_label_set_text(GTK_LABEL(qr_left), left);
  g_free(left);
  if (g_strcmp0(last_qr, field(line, 2)) == 0) return;
  g_free(last_qr);
  last_qr = g_strdup(field(line, 2));
  gsize size = 0;
  guchar *png = g_base64_decode(last_qr, &size);
  GBytes *bytes = g_bytes_new_take(png, size);
  GdkTexture *texture = gdk_texture_new_from_bytes(bytes, NULL);
  if (texture != NULL) {
    gtk_picture_set_paintable(GTK_PICTURE(qr_picture), GDK_PAINTABLE(texture));
    g_object_unref(texture);
  }
  g_bytes_unref(bytes);
}

static void show_state(void) {
  gboolean searching = FALSE, searched = FALSE, missing = FALSE, any_flatpak = FALSE, any = FALSE;
  char **qr = NULL;
  EACH("info", line) {
    char *text = g_strdup_printf("Sends live data from ETS2 and ATS to the TruckSim GPS app. Unofficial, version %s", field(line, 1));
    gtk_label_set_text(GTK_LABEL(version_label), text);
    g_free(text);
    gboolean waiting = flag(line, 3);
    gtk_widget_set_visible(starting, waiting);
    gtk_widget_set_sensitive(content, !waiting);
    gtk_label_set_text(GTK_LABEL(keyring), flag(line, 2) ? "Device keys are encrypted with your keyring."
                                                         : "No keyring available: device keys are stored in a file that only your user can read.");
  }
  EACH("search", line) {
    searching = flag(line, 1);
    searched = flag(line, 2);
    if (was_searching && searched) {
      char *text = strcmp(field(line, 3), "0") == 0 ? g_strdup("Search finished. Nothing found.")
                                                    : g_strdup_printf("Search finished. Found: %s", field(line, 3));
      set_note(game_note, text);
      g_free(text);
    }
  }
  was_searching = searching;
  gtk_widget_set_sensitive(search_button, !searching);
  gtk_button_set_label(GTK_BUTTON(search_button), searching ? "Searching…" : "Search for games");

  EACH("qr", line) qr = line;
  show_qr(qr);

  if (changed(addresses, "addr")) {
    EACH("addr", line) {
      GtkWidget *l = label_new(field(line, 1), "address");
      gtk_label_set_selectable(GTK_LABEL(l), TRUE);
      gtk_widget_set_focusable(l, FALSE);
      add(addresses, l);
      any = TRUE;
    }
    if (!any) add(addresses, label_new("No network connection found.", NULL));
  }
  if (changed(game_list, "game")) {
    any = FALSE;
    EACH("game", line) {
      any = TRUE;
      add(game_list, row_new(flag(line, 2), field(line, 1),
                             flag(line, 2) ? "Running and sending data"
                                           : "Running, but no data yet. Accept the SDK notice in the game. If none appears, install the plugin "
                                             "and restart the game."));
    }
    if (!any) add(game_list, row_new(FALSE, "No game running", "Start ETS2 or ATS"));
  }
  gboolean refill = changed(install_list, "install search");
  any = FALSE;
  EACH("install", line) {
    any = TRUE;
    missing |= !flag(line, 2);
    any_flatpak |= flag(line, 4);
    if (refill) {
      char *detail = g_strdup_printf("%s\n%s", flag(line, 2) ? "Plugin installed" : "Plugin missing or outdated", field(line, 3));
      add(install_list, row_new(flag(line, 2), field(line, 1), detail));
      g_free(detail);
    }
  }
  if (refill && !any)
    add(install_list, row_new(FALSE, searching ? "Searching for games…" : "No installation found",
                              searching  ? "This can take a minute or two."
                              : searched ? "Is the game installed and its drive connected?"
                                         : "Search for it, or choose the folder."));
  gtk_widget_set_visible(setup_button, missing);
  gtk_widget_set_visible(flatpak, any_flatpak);

  if (changed(pending_list, "pending")) {
    any = FALSE;
    EACH("pending", line) {
      const char *name = *field(line, 2) != 0 ? field(line, 2) : "Unnamed device";
      GtkWidget *row = row_new(FALSE, name, field(line, 3)), *yes = button_new("Approve", "approve", field(line, 1));
      gtk_widget_add_css_class(yes, "suggested-action");
      add(row, yes);
      add(row, button_new("Refuse", "refuse", field(line, 1)));
      add(pending_list, row);
      any = TRUE;
    }
    gtk_widget_set_visible(pending_frame, any);
  }
  if (changed(device_list, "device")) {
    any = FALSE;
    EACH("device", line) {
      GtkWidget *row = row_new(flag(line, 3), *field(line, 2) != 0 ? field(line, 2) : "Unnamed device", field(line, 4));
      add(row, button_new("Remove", "remove", field(line, 1)));
      add(device_list, row);
      any = TRUE;
    }
    if (!any) add(device_list, label_new("No device has connected yet.", "dim-label"));
  }
}

static void append_log(const char *text) {
  GtkTextIter end;
  gtk_text_buffer_get_end_iter(log_buffer, &end);
  gtk_text_buffer_insert(log_buffer, &end, text, -1);
  gtk_text_buffer_insert(log_buffer, &end, "\n", 1);
  int extra = gtk_text_buffer_get_line_count(log_buffer) - 1000;
  if (extra > 0) {
    GtkTextIter from, to;
    gtk_text_buffer_get_start_iter(log_buffer, &from);
    gtk_text_buffer_get_iter_at_line(log_buffer, &to, extra);
    gtk_text_buffer_delete(log_buffer, &from, &to);
  }
  gtk_text_buffer_get_end_iter(log_buffer, &end);
  gtk_text_buffer_place_cursor(log_buffer, &end);
  gtk_text_view_scroll_mark_onscreen(GTK_TEXT_VIEW(log_view), gtk_text_buffer_get_insert(log_buffer));
}

static void handle(char *text) {
  char **line = g_strsplit(text, "\t", -1);
  for (char **f = line; *f != NULL; f++) {
    char *plain = g_strcompress(*f);
    if (!g_utf8_validate(plain, -1, NULL)) {
      char *valid = g_utf8_make_valid(plain, -1);
      g_free(plain);
      plain = valid;
    }
    g_free(*f);
    *f = plain;
  }
  if (line[0] == NULL) {
    g_strfreev(line);
  } else if (strcmp(line[0], "end") == 0) {
    show_state();
    g_ptr_array_set_size(block, 0);
    g_strfreev(line);
  } else if (strcmp(line[0], "note") == 0) {
    set_note(strcmp(field(line, 1), "sound") == 0 ? sound_note : game_note, field(line, 2));
    g_strfreev(line);
  } else if (strcmp(line[0], "log") == 0) {
    append_log(field(line, 1));
    g_strfreev(line);
  } else if (strcmp(line[0], "show") == 0) {
    if (*field(line, 1) != 0) gtk_window_set_startup_id(GTK_WINDOW(window), field(line, 1));
    gtk_window_unminimize(GTK_WINDOW(window));
    gtk_window_present(GTK_WINDOW(window));
    g_strfreev(line);
  } else {
    g_ptr_array_add(block, line);
  }
}

static void read_done(GObject *source, GAsyncResult *result, gpointer unused) {
  char *text = g_data_input_stream_read_line_finish(G_DATA_INPUT_STREAM(source), result, NULL, NULL);
  if (text == NULL) { // the server is gone
    g_main_loop_quit(loop);
    return;
  }
  handle(text);
  g_free(text);
  g_data_input_stream_read_line_async(G_DATA_INPUT_STREAM(source), G_PRIORITY_DEFAULT, NULL, read_done, NULL);
}

// ---- actions that need more than one line ----

static void folder_chosen(GtkNativeDialog *dialog, int response, gpointer unused) {
  if (response == GTK_RESPONSE_ACCEPT) {
    GFile *file = gtk_file_chooser_get_file(GTK_FILE_CHOOSER(dialog));
    char *path = file != NULL ? g_file_get_path(file) : NULL;
    if (path != NULL) send_line("addgame", path);
    g_free(path);
    g_clear_object(&file);
  }
  g_object_unref(dialog);
}

static void choose_folder(GtkButton *button, gpointer unused) {
  GtkFileChooserNative *dialog =
      gtk_file_chooser_native_new("Choose the game folder", GTK_WINDOW(window), GTK_FILE_CHOOSER_ACTION_SELECT_FOLDER, "Choose", "Cancel");
  gtk_native_dialog_set_modal(GTK_NATIVE_DIALOG(dialog), TRUE);
  g_signal_connect(dialog, "response", G_CALLBACK(folder_chosen), NULL);
  gtk_native_dialog_show(GTK_NATIVE_DIALOG(dialog));
}

static void copy_text(GtkButton *button, gpointer text) {
  char *copied = NULL;
  if (text == NULL) {
    GtkTextIter from, to;
    gtk_text_buffer_get_bounds(log_buffer, &from, &to);
    text = copied = gtk_text_buffer_get_text(log_buffer, &from, &to, FALSE);
  }
  gdk_clipboard_set_text(gtk_widget_get_clipboard(GTK_WIDGET(button)), text);
  g_free(copied);
}

static gboolean closed(GtkWindow *w, gpointer unused) {
  g_main_loop_quit(loop);
  return FALSE;
}

// ---- light and dark ----

static const char *const themes[] = {"system", "light", "dark", NULL};
static guint theme;          // index into themes
static guint desktop_scheme; // from the desktop: 0 no preference, 1 dark, 2 light

// Plain GTK does not follow the desktop's setting by itself. A choice of the user's own also replaces the GTK theme, as
// some themes exist in one brightness only.
static void apply_theme(void) {
  GtkSettings *settings = gtk_settings_get_default();
  gtk_settings_reset_property(settings, "gtk-theme-name");
  gtk_settings_reset_property(settings, "gtk-application-prefer-dark-theme");
  if (theme != 0)
    g_object_set(settings, "gtk-theme-name", "Default", "gtk-application-prefer-dark-theme", theme == 2, NULL);
  else if (desktop_scheme != 0)
    g_object_set(settings, "gtk-application-prefer-dark-theme", desktop_scheme == 1, NULL);
}

static void theme_chosen(GObject *list, GParamSpec *unused, gpointer unused_too) {
  guint selected = gtk_drop_down_get_selected(GTK_DROP_DOWN(list));
  if (selected >= 3 || selected == theme) return;
  theme = selected;
  apply_theme();
  send_line("theme", themes[theme]);
}

static void apply_scheme(GVariant *value) {
  while (g_variant_is_of_type(value, G_VARIANT_TYPE_VARIANT)) {
    GVariant *inner = g_variant_get_variant(value);
    g_variant_unref(value);
    value = inner;
  }
  if (g_variant_is_of_type(value, G_VARIANT_TYPE_UINT32)) {
    desktop_scheme = g_variant_get_uint32(value);
    apply_theme();
  }
  g_variant_unref(value);
}

static void scheme_read(GObject *source, GAsyncResult *result, gpointer unused) {
  GVariant *reply = g_dbus_connection_call_finish(G_DBUS_CONNECTION(source), result, NULL);
  if (reply == NULL) return;
  apply_scheme(g_variant_get_child_value(reply, 0));
  g_variant_unref(reply);
}

static void scheme_changed(GDBusConnection *bus, const char *sender, const char *path, const char *iface, const char *signal, GVariant *args,
                           gpointer unused) {
  const char *group, *key;
  GVariant *value;
  if (!g_variant_is_of_type(args, G_VARIANT_TYPE("(ssv)"))) return;
  g_variant_get(args, "(&s&sv)", &group, &key, &value);
  if (strcmp(group, "org.freedesktop.appearance") == 0 && strcmp(key, "color-scheme") == 0)
    apply_scheme(value);
  else
    g_variant_unref(value);
}

static void bus_ready(GObject *source, GAsyncResult *result, gpointer unused) {
  GDBusConnection *bus = g_bus_get_finish(result, NULL);
  if (bus == NULL) return;
  g_dbus_connection_set_exit_on_close(bus, FALSE);
  const char *name = "org.freedesktop.portal.Desktop", *path = "/org/freedesktop/portal/desktop", *iface = "org.freedesktop.portal.Settings";
  g_dbus_connection_signal_subscribe(bus, name, iface, "SettingChanged", path, NULL, G_DBUS_SIGNAL_FLAGS_NONE, scheme_changed, NULL, NULL);
  g_dbus_connection_call(bus, name, path, iface, "Read", g_variant_new("(ss)", "org.freedesktop.appearance", "color-scheme"),
                         G_VARIANT_TYPE("(v)"), G_DBUS_CALL_FLAGS_NONE, 3000, NULL, scheme_read, NULL);
}

// ---- the window ----

static const char *css =
    ".section{border-radius:10px;padding:16px}"
    ".heading{font-weight:bold;font-size:1.1em}"
    ".title-big{font-weight:bold;font-size:1.45em}"
    ".detail{opacity:.7;font-size:.92em}"
    ".address{font-family:monospace;font-weight:bold;font-size:1.15em}"
    ".success{color:#2a9d5c}"
    ".attention{border:2px solid #d98a1f}"
    ".qr{background:#fff;border-radius:8px;padding:4px}"
    ".log{font-family:monospace;font-size:.9em;padding:8px}";

static GtkWidget *build(void) {
  GtkWidget *page = box_new(GTK_ORIENTATION_VERTICAL, 14), *box, *frame, *row;
  gtk_widget_set_margin_top(page, 18);
  gtk_widget_set_margin_bottom(page, 18);
  gtk_widget_set_margin_start(page, 18);
  gtk_widget_set_margin_end(page, 18);

  row = box_new(GTK_ORIENTATION_HORIZONTAL, 14);
  GtkWidget *logo = gtk_image_new_from_icon_name("trucksimgps-linux");
  gtk_image_set_pixel_size(GTK_IMAGE(logo), 64);
  gtk_widget_set_visible(logo, gtk_icon_theme_has_icon(gtk_icon_theme_get_for_display(gdk_display_get_default()), "trucksimgps-linux"));
  add(row, logo);
  box = box_new(GTK_ORIENTATION_VERTICAL, 2);
  gtk_widget_set_valign(box, GTK_ALIGN_CENTER);
  gtk_widget_set_hexpand(box, TRUE);
  add(box, label_new(APP, "title-big"));
  add(box, version_label = label_new("", "detail"));
  add(row, box);
  const char *const names[] = {"System", "Light", "Dark", NULL};
  GtkWidget *appearance = gtk_drop_down_new_from_strings(names);
  gtk_drop_down_set_selected(GTK_DROP_DOWN(appearance), theme);
  gtk_widget_set_valign(appearance, GTK_ALIGN_CENTER);
  gtk_widget_set_tooltip_text(appearance, "Appearance");
  gtk_accessible_update_property(GTK_ACCESSIBLE(appearance), GTK_ACCESSIBLE_PROPERTY_LABEL, "Appearance", -1);
  g_signal_connect(appearance, "notify::selected", G_CALLBACK(theme_chosen), NULL);
  add(row, appearance);
  add(page, row);

  starting = label_new("Starting… If your desktop asks for your keyring password, enter it to continue.", "heading");
  add(page, starting);

  content = box_new(GTK_ORIENTATION_VERTICAL, 14);
  add(page, content);

  box = card_new("New device", &pending_frame);
  gtk_widget_add_css_class(pending_frame, "attention");
  gtk_widget_set_visible(pending_frame, FALSE);
  add(box, label_new("Approve it only if this is your own phone or tablet, connecting right now.", NULL));
  add(box, pending_list = box_new(GTK_ORIENTATION_VERTICAL, 10));
  add(content, pending_frame);

  GtkWidget *columns = box_new(GTK_ORIENTATION_HORIZONTAL, 14);
  gtk_box_set_homogeneous(GTK_BOX(columns), TRUE);
  add(content, columns);

  box = card_new("Connect your phone or tablet", &frame);
  add(columns, frame);
  qr_off = box_new(GTK_ORIENTATION_VERTICAL, 10);
  add(qr_off, label_new("Show a code, then scan it in the app. Phone and PC must be on the same network.", NULL));
  GtkWidget *pair = button_new("Show pairing code", "pair", NULL);
  gtk_widget_add_css_class(pair, "suggested-action");
  add(qr_off, pair);
  add(box, qr_off);
  qr_box = box_new(GTK_ORIENTATION_VERTICAL, 10);
  qr_picture = gtk_picture_new();
  gtk_picture_set_can_shrink(GTK_PICTURE(qr_picture), TRUE);
  gtk_picture_set_alternative_text(GTK_PICTURE(qr_picture), "Pairing code for the TruckSim GPS app");
  gtk_widget_set_size_request(qr_picture, 250, 250);
  gtk_widget_set_halign(qr_picture, GTK_ALIGN_START);
  gtk_widget_set_hexpand(qr_picture, FALSE);
  gtk_widget_add_css_class(qr_picture, "qr");
  add(qr_box, qr_picture);
  add(qr_box, qr_left = label_new("", NULL));
  add(qr_box, button_new("Hide code", "cancel", NULL));
  gtk_widget_set_visible(qr_box, FALSE);
  add(box, qr_box);
  add(box, label_new("Or enter the address in the app and approve the device here:", "detail"));
  add(box, addresses = box_new(GTK_ORIENTATION_VERTICAL, 2));

  box = card_new("Game", &frame);
  add(columns, frame);
  add(box, game_list = box_new(GTK_ORIENTATION_VERTICAL, 10));
  add(box, install_list = box_new(GTK_ORIENTATION_VERTICAL, 10));
  flatpak = box_new(GTK_ORIENTATION_VERTICAL, 6);
  add(flatpak, label_new("Steam runs as a Flatpak here. If the game runs but sends no data, run this in a terminal and restart Steam:", "detail"));
  add(flatpak, label_new(FLATPAK_COMMAND, "log"));
  GtkWidget *copy = button_new("Copy command", NULL, NULL);
  g_signal_connect(copy, "clicked", G_CALLBACK(copy_text), (gpointer)FLATPAK_COMMAND);
  add(flatpak, copy);
  gtk_widget_set_visible(flatpak, FALSE);
  add(box, flatpak);
  add(box, game_note = label_new("", NULL));
  gtk_widget_set_visible(game_note, FALSE);
  setup_button = button_new("Install the plugin", "setup", NULL);
  gtk_widget_add_css_class(setup_button, "suggested-action");
  gtk_widget_set_visible(setup_button, FALSE);
  add(box, setup_button);
  row = box_new(GTK_ORIENTATION_HORIZONTAL, 8);
  add(row, search_button = button_new("Search for games", "search", NULL));
  GtkWidget *choose = button_new("Choose folder…", NULL, NULL);
  g_signal_connect(choose, "clicked", G_CALLBACK(choose_folder), NULL);
  add(row, choose);
  add(box, row);

  box = card_new("Voice on this PC", &frame);
  add(content, frame);
  add(box, label_new("The app can speak through this PC's speakers or headset. Link your phone first, then turn on PC playback in the app's voice "
                     "settings.", NULL));
  add(box, button_new("Play a test sound", "sound", NULL));
  add(box, sound_note = label_new("", "detail"));
  gtk_widget_set_visible(sound_note, FALSE);

  box = card_new("Devices", &frame);
  add(content, frame);
  add(box, device_list = box_new(GTK_ORIENTATION_VERTICAL, 10));
  add(box, keyring = label_new("", "detail"));

  GtkWidget *expander = gtk_expander_new("Log"), *log_box = box_new(GTK_ORIENTATION_VERTICAL, 8), *scroll = gtk_scrolled_window_new();
  log_view = gtk_text_view_new();
  log_buffer = gtk_text_view_get_buffer(GTK_TEXT_VIEW(log_view));
  gtk_text_view_set_editable(GTK_TEXT_VIEW(log_view), FALSE);
  gtk_text_view_set_cursor_visible(GTK_TEXT_VIEW(log_view), FALSE);
  gtk_text_view_set_wrap_mode(GTK_TEXT_VIEW(log_view), GTK_WRAP_WORD_CHAR);
  gtk_text_view_set_accepts_tab(GTK_TEXT_VIEW(log_view), FALSE);
  gtk_widget_add_css_class(log_view, "log");
  gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), log_view);
  gtk_scrolled_window_set_min_content_height(GTK_SCROLLED_WINDOW(scroll), 180);
  gtk_scrolled_window_set_has_frame(GTK_SCROLLED_WINDOW(scroll), TRUE);
  gtk_widget_set_margin_top(log_box, 8);
  add(log_box, scroll);
  copy = button_new("Copy log", NULL, NULL);
  g_signal_connect(copy, "clicked", G_CALLBACK(copy_text), NULL);
  add(log_box, copy);
  gtk_expander_set_child(GTK_EXPANDER(expander), log_box);
  add(page, expander);
  return page;
}

int main(int argc, char **argv) {
  // The desktop finds the menu entry's icon through this name.
  g_set_prgname("trucksimgps-linux");
  g_set_application_name(APP);
  if (!gtk_init_check()) return 3;
  for (guint i = 0; argc > 1 && themes[i] != NULL; i++)
    if (strcmp(argv[1], themes[i]) == 0) theme = i;
  apply_theme();
  loop = g_main_loop_new(NULL, FALSE);
  block = g_ptr_array_new_with_free_func((GDestroyNotify)g_strfreev);

  GtkCssProvider *style = gtk_css_provider_new();
  gtk_css_provider_load_from_data(style, css, -1);
  gtk_style_context_add_provider_for_display(gdk_display_get_default(), GTK_STYLE_PROVIDER(style), GTK_STYLE_PROVIDER_PRIORITY_APPLICATION);
  gtk_window_set_default_icon_name("trucksimgps-linux");

  window = gtk_window_new();
  gtk_window_set_title(GTK_WINDOW(window), APP);
  gtk_window_set_default_size(GTK_WINDOW(window), 880, 760);
  GtkWidget *scroll = gtk_scrolled_window_new();
  gtk_scrolled_window_set_policy(GTK_SCROLLED_WINDOW(scroll), GTK_POLICY_NEVER, GTK_POLICY_AUTOMATIC);
  gtk_scrolled_window_set_child(GTK_SCROLLED_WINDOW(scroll), build());
  gtk_window_set_child(GTK_WINDOW(window), scroll);
  g_signal_connect(window, "close-request", G_CALLBACK(closed), NULL);
  g_bus_get(G_BUS_TYPE_SESSION, NULL, bus_ready, NULL);
  gtk_window_present(GTK_WINDOW(window));
  send_line("ready", NULL);

  GInputStream *in = g_unix_input_stream_new(STDIN_FILENO, FALSE);
  g_data_input_stream_read_line_async(g_data_input_stream_new(in), G_PRIORITY_DEFAULT, NULL, read_done, NULL);
  g_main_loop_run(loop);
  return 0;
}
