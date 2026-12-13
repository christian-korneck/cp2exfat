# Makefile for cp2exfat; works with GNU make and BSD make.
#
#   make              build ./cp2exfat
#   make install      install the binary and the cp2exfat(1) man page
#   make uninstall    remove them again
#   make clean        remove ./cp2exfat
#
# Variables: PREFIX, BINDIR, MANDIR, DESTDIR, GO, GOBUILDFLAGS.
# MANDIR defaults to $(PREFIX)/man on the BSDs, whose man(1) does not search
# $(PREFIX)/share/man, and to $(PREFIX)/share/man everywhere else.

.POSIX:

PREFIX = /usr/local
BINDIR = $(PREFIX)/bin
MANDIR =
GO = go
GOBUILDFLAGS = -trimpath

BIN = cp2exfat
MAN = man/cp2exfat.1

# Shell command printing the man page directory to install into.
MANDIR_SH = if [ -n "$(MANDIR)" ]; then echo "$(MANDIR)"; \
	else case "$$(uname -s)" in \
	(*BSD|DragonFly) echo "$(PREFIX)/man" ;; \
	(*) echo "$(PREFIX)/share/man" ;; \
	esac; fi

all:
	$(GO) build $(GOBUILDFLAGS) -o $(BIN) ./cmd/cp2exfat

# Built only if missing, so that "make && sudo make install" does not run the
# Go toolchain as root.
$(BIN):
	$(GO) build $(GOBUILDFLAGS) -o $(BIN) ./cmd/cp2exfat

install: $(BIN)
	mandir=$$($(MANDIR_SH)) && \
	install -d "$(DESTDIR)$(BINDIR)" "$(DESTDIR)$$mandir/man1" && \
	install -m 0755 $(BIN) "$(DESTDIR)$(BINDIR)/$(BIN)" && \
	install -m 0644 $(MAN) "$(DESTDIR)$$mandir/man1/cp2exfat.1"

uninstall:
	mandir=$$($(MANDIR_SH)) && \
	rm -f "$(DESTDIR)$(BINDIR)/$(BIN)" "$(DESTDIR)$$mandir/man1/cp2exfat.1"

clean:
	rm -f $(BIN)

.PHONY: all install uninstall clean
