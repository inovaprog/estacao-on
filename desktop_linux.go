//go:build linux && cgo

package main

/*
#cgo pkg-config: gtk+-3.0 webkit2gtk-4.1
#include <gtk/gtk.h>
#include <webkit2/webkit2.h>
#include <stdlib.h>

static gboolean rr_close(GtkWidget *window, GdkEvent *event, gpointer unused) {
	GtkWidget *dialog=gtk_message_dialog_new(GTK_WINDOW(window),
		GTK_DIALOG_MODAL|GTK_DIALOG_DESTROY_WITH_PARENT,GTK_MESSAGE_QUESTION,GTK_BUTTONS_YES_NO,
		"Encerrar a Rádio Liderança?");
	gtk_message_dialog_format_secondary_text(GTK_MESSAGE_DIALOG(dialog),
		"Se houver uma sessão em andamento, ela será interrompida.");
	gint response=gtk_dialog_run(GTK_DIALOG(dialog));
	gtk_widget_destroy(dialog);
	return response!=GTK_RESPONSE_YES;
}
static gboolean rr_quit_idle(gpointer unused) {
	gtk_main_quit(); return G_SOURCE_REMOVE;
}
static void rr_destroyed(GtkWidget *window, gpointer unused) { if (gtk_main_level()>0) gtk_main_quit(); }
static void rr_quit(void) { g_idle_add(rr_quit_idle,NULL); }
static int rr_desktop(const char *url) {
	if (!gtk_init_check(NULL,NULL)) return 0;
	GtkWidget *window=gtk_window_new(GTK_WINDOW_TOPLEVEL);
 g_object_ref(window);
	gtk_window_set_title(GTK_WINDOW(window),"Rádio Liderança — Transmissor de áudio");
	gtk_window_set_default_size(GTK_WINDOW(window),1120,630);
	gtk_window_set_position(GTK_WINDOW(window),GTK_WIN_POS_CENTER);
	GtkWidget *view=webkit_web_view_new();
	webkit_settings_set_enable_developer_extras(webkit_web_view_get_settings(WEBKIT_WEB_VIEW(view)),FALSE);
	gtk_container_add(GTK_CONTAINER(window),view);
	g_signal_connect(window,"delete-event",G_CALLBACK(rr_close),NULL);
	g_signal_connect(window,"destroy",G_CALLBACK(rr_destroyed),NULL);
	webkit_web_view_load_uri(WEBKIT_WEB_VIEW(view),url);
	gtk_widget_show_all(window);
	gtk_main();
	gtk_widget_destroy(window);
 g_object_unref(window);
	return 1;
}
*/
import "C"

import (
	"context"
	"unsafe"
)

func runEmbeddedDesktop(u string, ctx context.Context, cancel context.CancelFunc, c *Controller) bool {
	if ctx.Err() != nil {
		return true
	}
	url := C.CString(u)
	defer C.free(unsafe.Pointer(url))
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			C.rr_quit()
		case <-done:
		}
	}()
	result := C.rr_desktop(url)
	close(done)
	return result == 1
}
