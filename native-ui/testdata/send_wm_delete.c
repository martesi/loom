#include <X11/Xatom.h>
#include <X11/Xlib.h>

#include <errno.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

int main(int argc, char **argv) {
  if (argc != 2) {
    fputs("expected one synthetic X11 window id\n", stderr);
    return EXIT_FAILURE;
  }

  errno = 0;
  char *end = NULL;
  unsigned long raw_window = strtoul(argv[1], &end, 0);
  if (errno != 0 || end == argv[1] || *end != '\0' || raw_window == 0) {
    fputs("invalid synthetic X11 window id\n", stderr);
    return EXIT_FAILURE;
  }

  Display *display = XOpenDisplay(NULL);
  if (display == NULL) {
    fputs("cannot open the synthetic X11 display\n", stderr);
    return EXIT_FAILURE;
  }

  Window window = (Window)raw_window;
  Atom delete_window = XInternAtom(display, "WM_DELETE_WINDOW", False);
  Atom *protocols = NULL;
  int protocol_count = 0;
  if (XGetWMProtocols(display, window, &protocols, &protocol_count) == 0) {
    fprintf(stderr, "window %lu has no WM_PROTOCOLS property\n", raw_window);
    XCloseDisplay(display);
    return EXIT_FAILURE;
  }

  int supports_delete = 0;
  for (int i = 0; i < protocol_count; i++) {
    if (protocols[i] == delete_window) {
      supports_delete = 1;
      break;
    }
  }
  XFree(protocols);
  if (!supports_delete) {
    fprintf(stderr, "window %lu does not advertise WM_DELETE_WINDOW\n", raw_window);
    XCloseDisplay(display);
    return EXIT_FAILURE;
  }

  XEvent event;
  memset(&event, 0, sizeof(event));
  event.xclient.type = ClientMessage;
  event.xclient.display = display;
  event.xclient.window = window;
  event.xclient.message_type = XInternAtom(display, "WM_PROTOCOLS", False);
  event.xclient.format = 32;
  event.xclient.data.l[0] = (long)delete_window;
  event.xclient.data.l[1] = (long)CurrentTime;

  int sent = XSendEvent(display, window, False, NoEventMask, &event);
  XSync(display, False);
  XCloseDisplay(display);
  if (sent == 0) {
    fprintf(stderr, "failed to send WM_DELETE_WINDOW to window %lu\n", raw_window);
    return EXIT_FAILURE;
  }
  return EXIT_SUCCESS;
}
