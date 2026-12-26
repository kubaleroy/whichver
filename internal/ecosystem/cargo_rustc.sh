#!/bin/sh
# Stands in for rustc while Cargo compiles the dependencies, and notes with
# which libraries the empty main program is built. The reproducer is then
# compiled the same way.
rustc=$1
shift
case " $* " in
*" --crate-name whichver_main "*)
  keep=
  : >/work/project/args
  for a; do
    case $keep in ?*) printf '%s\n%s\n' "$keep" "$a" >>/work/project/args ;; esac
    keep=
    case $a in --extern | -L | -l) keep=$a ;; esac
  done
  ;;
esac
exec "$rustc" "$@"
