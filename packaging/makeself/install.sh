#!/bin/sh
# Startup script of the cp2exfat makeself installer: installs the binary and
# the cp2exfat(1) man page.
#
# Usage: sh cp2exfat_VERSION_OS_ARCH.run [-- PREFIX]
#
# PREFIX defaults to $PREFIX or /usr/local. The man page goes to
# PREFIX/man/man1 on the BSDs and to PREFIX/share/man/man1 elsewhere.
set -eu

prefix=${1:-${PREFIX:-/usr/local}}
case $(uname -s) in
*BSD | DragonFly) mandir=$prefix/man ;;
*) mandir=$prefix/share/man ;;
esac

# Locate the payload wherever the archive put it.
bin=$(find . -type f -name cp2exfat | head -n 1)
man=$(find . -type f -name cp2exfat.1 | head -n 1)
if [ -z "$bin" ] || [ -z "$man" ]; then
	echo "cp2exfat installer: payload incomplete" >&2
	exit 1
fi

install -d "$prefix/bin" "$mandir/man1"
install -m 0755 "$bin" "$prefix/bin/cp2exfat"
install -m 0644 "$man" "$mandir/man1/cp2exfat.1"
echo "Installed $prefix/bin/cp2exfat and $mandir/man1/cp2exfat.1"
