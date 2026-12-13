# cp2exfat

EXFAT file systems are rather limited in what characters they support in file names, which can be a pain when copying large amounts of data to EXFAT volumes (like USB thumb drives). This util copies files (`cp2exfat <file> <dest>`) or dirs recursively (`cp2exfat -R <src> <dest>`) and automatically renames file/dir names if they are unsupported on EXFAT file systems. Use `-p` to preserve the modified time.

⚠️ `cp2exfat` automatically renames your files in the destination path. Only use it if that's what you really want!

## Install

Download [release binaries](https://github.com/christian-korneck/cp2exfat/releases/latest)

## Manpage


```
CP2EXFAT(1)                               General Commands Manual                              CP2EXFAT(1)

NAME
       cp2exfat — copy files and directory trees to exFAT file systems

SYNOPSIS
       cp2exfat [-p] [--fail] source_file target_file
       cp2exfat [-p] [--fail] source_file ... target_directory
       cp2exfat -R [-p] [--fail] source ... target

DESCRIPTION
       cp2exfat  copies  files and directory trees like cp(1) and ensures that the result can be stored on
       an exFAT file system and used on Windows.  Anything exFAT cannot represent is adapted as  described
       in “EXFAT ADAPTATIONS” and reported with a warning.

       If  the  last  operand  names an existing directory, after following symbolic links, each source is
       copied into it under the last component of its name.  Otherwise exactly one source must  be  given,
       and  it  is  copied to the last operand; if that does not exist, its last component is adapted like
       any other new name.  A source whose last component is ‘.’ or ‘..’, or that  is  a  root  directory,
       contributes  its  contents instead of itself: ‘cp2exfat -R dir/. target’ merges the contents of dir
       into target.

       Existing files are truncated and overwritten, existing directories are merged into.  A directory is
       not copied over a non-directory or vice versa, a file is not copied onto itself, and a directory is
       not copied into itself.  If two operands would be copied into the same  directory  under  the  same
       name, the second is rejected unless both are directories, which are merged.

       Without  -R, symbolic links are followed, directory operands are skipped with an error, and special
       files are read like regular files: ‘cp2exfat /dev/null empty’ creates an empty file.

       New files are created with the permission bits of the source, modified by the umask;  new  directo‐
       ries  additionally  get  owner  read,  write  and  search permission.  exFAT does not store either.
       Owner, group, extended attributes and ACLs are not copied, hard-linked files are copied separately,
       and holes in sparse files are written out.

       If copying an item fails, cp2exfat reports the error and continues with the next item; a  partially
       written  file is removed.  On SIGINT, no further items are started, the files being written are re‐
       moved, and cp2exfat exits; a second SIGINT terminates it immediately.

       The options are as follows:

       -R, -r  Copy directories recursively.  Symbolic links are not followed, neither inside the tree nor
               as operands, except that an operand ending in a slash is resolved through a link to  a  di‐
               rectory.

       -p      Preserve modification times of files, directories and symbolic link placeholders, which get
               the  time  of  the link itself.  Directory times are set after all files have been written.
               Access times are not preserved; exFAT cannot store owners or permissions.

       --fail  Instead of adapting an item, report an error and stop: items that precede it in  processing
               order are completed, no further items are started, and the exit status is 1.

       -h      Print a usage summary to the standard error output and exit.

       Options may be written with one or two dashes and may appear before, between or after the operands;
       an argument of ‘--’ ends option processing.  Options cannot be combined: write -R -p, not -Rp.

EXFAT ADAPTATIONS
       Adaptations are applied whatever the destination file system is.

       Characters
               The  characters ‘"*/:<>?\|’, the control characters U+0000 to U+001F, and each byte that is
               not part of valid UTF-8 are replaced with ‘_’.

       Trailing dots and spaces
               Each dot and space at the end of a name is replaced with ‘_’, so ‘notes.’ becomes ‘notes_’.
               Linux strips trailing dots on exFAT, and Windows cannot open such names.

       Device names
               If the part of a name before its first dot, ignoring trailing spaces, is a  Windows  device
               name,  compared  case-insensitively,  ‘_’  is  appended  to  that  part:  ‘con.txt’ becomes
               ‘con_.txt’.  The device names are CON, PRN, AUX, NUL, COM0 to COM9, COM¹, COM², COM³,  LPT0
               to LPT9, LPT¹, LPT², LPT³, CONIN$ and CONOUT$.

       Length  A  name  longer than 255 UTF-16 code units is shortened at a character boundary, keeping an
               extension of up to 16 code units including the dot.

       Collisions
               exFAT compares names case-insensitively.  Names that would be equal in one directory  after
               Unicode  simple  case  folding of characters in the Basic Multilingual Plane, a superset of
               exFAT's up-case table, collide.  Names that need no other adaptation  are  assigned  first,
               then  all  others, each in processing order; a name that collides with one already assigned
               gets ‘ (n)’ with the smallest free n starting at 1, inserted before the extension of a file
               (‘photo (1).jpg’) and appended to a directory name.  Directory  entries  are  processed  in
               byte  order  of  their  names and operands in the order given, so repeated runs produce the
               same names.

       Symbolic links
               With -R, a symbolic link, or a Windows junction, is stored as a regular file that  contains
               exactly the link target, without a trailing newline, as git(1) does on file systems without
               symbolic links.

       Special files
               With -R, named pipes, sockets and devices are skipped.

       Timestamps
               With -p, modification times before 1980-01-01 00:00:00 UTC or after 2107-12-31 23:59:59 UTC
               are set to the nearer limit.  Rounding to the 10 millisecond resolution of exFAT is not re‐
               ported.

       Each  adapted  item is reported with one warning, or with --fail as an error.  An existing entry in
       the target directory whose name differs only in case is overwritten by the file  system  and  keeps
       its name; this is not reported.

EXIT STATUS
       0       All items were copied, possibly with adaptations.

       1       An error occurred, the command line was invalid, or --fail stopped the copy.

       130     The copy was interrupted by SIGINT.

DIAGNOSTICS
       Messages are written to the standard error output, one per line:

             cp2exfat: warning: 'source' -> 'target': reason[; reason]
             cp2exfat: warning: 'source': skipped: kind (reason)
             cp2exfat: message

       A name that contains an apostrophe, invalid UTF-8 or non-printable characters is shown as a double-
       quoted  string  with  Go escape sequences.  With --fail, a warning becomes an error ending in ‘(not
       allowed with --fail, aborting)’.

EXAMPLES
       Copy a picture collection to a USB stick:

             $ cp2exfat -R ~/Pictures /run/media/user/STICK/

       Copy all MP3 files of the current directory into an existing directory:

             $ cp2exfat *.mp3 /media/stick/Music/

       Copy a project with its modification times, but only if nothing needs to be adapted:

             $ cp2exfat -R -p --fail project /media/stick/backup

SEE ALSO
       cp(1), git(1), rsync(1), fsck.exfat(8), mkfs.exfat(8), mount(8)

STANDARDS
       The command line is a subset of cp(1) as specified by IEEE Std 1003.1-2008 (“POSIX.1”), extended by
       --fail.  -R behaves as if -P were given, -p preserves only modification times, and the options  -f,
       -H, -i, -L and -P are not supported.

CAVEATS
       Up to four files smaller than 16 MiB and one larger file are written at the same time, so files are
       not necessarily completed in the order they are processed.

       The  path length limits of the operating system apply; an item whose path is too long fails with an
       error.  Many Windows programs cannot open paths longer than 260 characters; such paths are not  re‐
       ported.

       Signals other than SIGINT terminate cp2exfat without removing partially written files.

GNU                                          December 13, 2026                                 CP2EXFAT(1)
```

## Technical docs

See [README-technical.md](README-technical.md).

## License

MIT, see [LICENSE](LICENSE).
