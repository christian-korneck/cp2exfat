# cp2exfat

`cp` for exFAT volumes. It copies files and directory trees from any path,
like `cp` and `cp -R`, and makes sure the result can be stored on exFAT and
opened on Windows, macOS and Linux. Anything exFAT can't represent is
adapted automatically and reported as a warning on stderr.

It is written in pure Go with the standard library only, and builds for Linux, Windows and macOS.

```
cp2exfat [-R] [-p] [--fail] SOURCE DEST
cp2exfat [-R] [-p] [--fail] SOURCE... DIRECTORY
```

| Option | Meaning |
|---|---|
| `-R`, `-r` | Copy directories recursively. |
| `-p` | Preserve modification times of files, directories and symlink placeholders, like `cp -p`. exFAT can't store owners or permission bits, so `-p` covers times only. |
| `--fail` | Stop with an error at the first item that would need adapting, instead of adapting it. Files already copied stay. |

Operands work like GNU `cp`:
- A destination directory that exists receives `DEST/basename(SOURCE)`. A directory that doesn't exist is created.
- `src/.` copies the contents of `src`.
- Several sources need an existing directory as the destination.
- Copying a directory into itself and copying a file onto itself are rejected.
- Errors are reported, the copy continues, and the exit status is 1.
- Options may come before or after operands; `--` ends options.

## What gets adapted

Each adaptation is logged as `cp2exfat: warning: 'source' -> 'destination': reason`.

| Problem | Why | Handling |
|---|---|---|
| Characters `" * / : < > ? \ \|` | Forbidden by exFAT and Windows | Replaced with `_` |
| Control characters U+0000–U+001F | Forbidden by exFAT | Replaced with `_` |
| Invalid UTF-8 in names (e.g. Latin-1 names on Linux) | exFAT stores names as UTF-16 | Each invalid byte becomes `_` |
| Trailing `.` or space | Linux silently strips trailing dots on exFAT, so `foo.` would overwrite `foo`. Windows can't open such files. | Each trailing dot or space becomes `_` |
| Windows device names: `CON`, `PRN`, `AUX`, `NUL`, `COM0-9`, `LPT0-9`, `COM¹²³`, `LPT¹²³`, `CONIN$`, `CONOUT$` (also with an extension, e.g. `nul.txt`) | Can't be opened on Windows | `_` appended to the stem: `con.txt` becomes `con_.txt` |
| Names longer than 255 UTF-16 code units | exFAT limit | Shortened, keeping a short extension |
| Names that differ only in case, or that become equal after the replacements above (`README`/`readme`, `a:b`/`a_b`) | exFAT compares names case-insensitively, so one file would overwrite the other | Names that are valid as they are keep their name. The others become `name (1).ext`, `name (2).ext`, … |
| Symbolic links (and Windows junctions) | exFAT has no links | Stored as a regular file whose content is the link target, as git does on file systems without symlinks. Links are never followed with `-R`, like `cp -R`. Without `-R`, links are followed silently, like `cp`. |
| With `-p`: modification times before 1980-01-01 or after 2107-12-31 (e.g. mtime 0 from Nix or reproducible builds) | Outside the range exFAT can store; Linux would clamp them silently | Clamped to the nearest storable time |
| FIFOs, sockets, devices | exFAT has no special files | Skipped with `-R`. Without `-R`, their content is read like `cp` does, e.g. `cp2exfat /dev/null empty`. |

Renaming is deterministic: entries are processed in sorted order. Running
the same copy again produces the same names, so it overwrites rather than
duplicates.

### Not adapted, because there is nothing to do

- **Metadata:** owners, permission bits, xattrs, ACLs and alternate data streams are not preserved. Plain `cp` doesn't preserve them either, and exFAT can't store most of them. cp2exfat never calls chmod or chown, which fail on exFAT.
- **Timestamps:**
  - Without `-p`, copies get the current time, like `cp`.
  - With `-p`, the modification time is preserved, rounded to exFAT's 10 ms precision without a warning, because that rounding happens to every file.
  - Access time is not preserved (Go has no portable way to read it), the same as `rsync -t`.
- **Hard links:** become independent copies, as with `cp -R`.
- **Sparse files:** written out in full.
- **NFC and NFD forms of a name:** exFAT keeps them as distinct names.
- **File size:** exFAT has no 4 GiB limit.
- **Existing destination file whose name differs only in case:** it is overwritten, which is what `cp` does on any case-insensitive file system.

## Performance

- **Workers:** a single walker reads directories, creates directories and decides names. Four workers copy file data from a queue, so per-file latency overlaps.
- **Large files:** files of 16 MiB or more go through a separate lane, one at a time. Parallel large writes interleave exFAT cluster allocation, which fragments files and is slow on flash media.
- **Buffers:** data is copied with recycled 1 MiB buffers. Between file systems, Go's default `io.Copy` falls back to 32 KiB chunks.
- **Partial files:** a copy that fails or is interrupted (Ctrl-C, exit status 130) is removed, so a truncated file never looks complete.

Measured copying 20,000 small files (1.2 GB) to a different file system on a 10-core machine:
- GNU `cp -R`: 0.31 s.
- cp2exfat: 0.16 s.

Large files run at the same speed as `cp`.

## Install

From a checkout, with the man page:

```
make
sudo make install
```

`make install` installs the binary to `$(PREFIX)/bin` and the man page `cp2exfat(1)` to `$(PREFIX)/share/man/man1`. On the BSDs, where man(1) doesn't search `share/man`, the man page goes to `$(PREFIX)/man/man1` instead.

- `PREFIX` defaults to `/usr/local`.
- `BINDIR`, `MANDIR` and `DESTDIR` can be overridden.
- `make uninstall` removes both files, and `make clean` removes the built binary.

With Go only (no man page):

```
go install github.com/christian-korneck/cp2exfat/cmd/cp2exfat@latest
```

### Release packages

Every `v*` tag builds a GitHub release with GoReleaser (`.github/workflows/release.yml`, `.goreleaser.yaml`). All executables are static (`CGO_ENABLED=0`). Packages are unsigned.

| Artifact | Platforms | Install |
|---|---|---|
| `.tar.gz` archives, `.zip` on Windows (binary, man page, README, LICENSE) | Every Go OS except mobile and wasm. See the note below the table. | Unpack |
| `.deb` | Linux 386, amd64, armhf (ARMv7), arm64 | `sudo apt install ./cp2exfat*.deb` |
| `.rpm` | Same as `.deb` | `sudo dnf install ./cp2exfat*.rpm` |
| `.apk` (Alpine) | Same as `.deb` | `sudo apk add --allow-untrusted ./cp2exfat*.apk` |
| `.pkg.tar.zst` (Arch Linux) | Same as `.deb` | `sudo pacman -U ./cp2exfat*.pkg.tar.zst` |
| `.ipk` (OpenWrt) | Same as `.deb` | `opkg install ./cp2exfat*.ipk` |
| Termux `.deb` | Android arm64 | `apt install ./cp2exfat*aarch64.deb` |
| `.snap` | Linux amd64, armhf, arm64 | `sudo snap install --dangerous ./cp2exfat*.snap`, then `sudo snap connect cp2exfat:removable-media` |
| `.flatpak` | Linux x86_64, aarch64 | `flatpak install --user ./cp2exfat*.flatpak`. Run with `flatpak run io.github.christian_korneck.cp2exfat`. |
| makeself `.run` | Linux 386, amd64, ARMv7, arm64; macOS amd64, arm64 | `sh ./cp2exfat*.run`, or `sh ./cp2exfat*.run -- PREFIX` |
| `.src.rpm` | Source | `rpmbuild --rebuild cp2exfat*.src.rpm` |
| `.msix` (experimental) | Windows x86, x64, arm64 | `Add-AppxPackage -AllowUnsigned .\cp2exfat*.msix` (Windows 11) |
| `.nupkg` (Chocolatey) | Windows 386, amd64 | `choco install cp2exfat --source .` |
| `checksums.txt` | Everything above | `sha256sum -c --ignore-missing checksums.txt` |

The archives cover:
- **Linux:** 386, amd64, ARMv5/v6/v7, arm64, loong64, mips/mipsle/mips64/mips64le (each as hardfloat and softfloat), ppc64/ppc64le, riscv64 and s390x.
- **BSDs:** FreeBSD, NetBSD and OpenBSD, each for 386, amd64, ARMv6/v7 and arm64; OpenBSD also for ppc64 and riscv64. DragonFly for amd64.
- **Other Unix:** illumos and Solaris (amd64), AIX (ppc64), Plan 9 (386, amd64, ARMv6/v7).
- **macOS:** amd64, arm64 and a universal binary.
- **Windows:** 386, amd64 and arm64.

**Man page:**
- Installed by the deb, rpm, apk, Arch, ipk and Termux packages, by the makeself installers and by the source RPM.
- The snap contains it, but snapd does not expose it to `man`.
- The flatpak doesn't contain it, because GoReleaser's flatpak support can't add extra files.
- The Windows packages contain it as a plain file.

**Not built:**
- MSI, NSIS, DMG and macOS `.pkg` installers, which need GoReleaser Pro.
- Packages for AUR, Homebrew, Scoop, winget, Nix, the Chocolatey community repository, the Snap Store and Flathub. These are publishing steps to external repositories and are not configured.

**Tooling:** the release workflow installs snapcraft, flatpak-builder, makeself and Chocolatey (through its Docker image). If one of them can't be installed, the release still goes out without that package type, and the workflow logs a warning.

## Build and test

```
go build ./cmd/cp2exfat
go test -race ./...
go test -fuzz=FuzzSanitize ./internal/exfat
```

Dry run of the release (needs GoReleaser and `makeself`; builds everything except snaps, flatpaks and the Chocolatey package):

```
goreleaser release --snapshot --clean --skip=snapcraft,flatpak,chocolatey
```

CI (`.github/workflows/ci.yml`) runs on every push and pull request:
- the tests with the race detector, on Linux, macOS and Windows, with Go 1.25 and the current Go release;
- gofmt and man page lint checks;
- this release dry run.

## Layout

- `cmd/cp2exfat`: the command (flags, usage, exit status).
- `internal/copier`: cp semantics, the tree walker and the parallel file copy.
- `man/cp2exfat.1`: the man page (mdoc).
- `.goreleaser.yaml`, `packaging/`: release builds and packages. `packaging/` holds the makeself install script, the RPM spec template and the MSIX logos.
- `.github/workflows`: CI and releases.
- `internal/exfat`: the exFAT name and timestamp rules. These are pure functions with table tests and fuzz tests that check every output is valid and that sanitizing an output again changes nothing.

## License

MIT, see [LICENSE](LICENSE).
