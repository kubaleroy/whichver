# Compiles the reproducer against the modules downloaded before, then runs it.
# The first argument holds flags for the linker, the others are the files.
# Leaving debugging data out makes the cache smaller; it has to be left out in
# the same way in every step, or nothing in the cache fits.
# /work cannot be written, so the compiler gets a copy of the build cache that
# consists of links.
ldflags=$1
shift
cp -rs /work/gocache /tmp/gocache || exit 1
GOCACHE=/tmp/gocache go build -gcflags=all=-dwarf=false "-ldflags=$ldflags" -o /tmp/poc "$@" 2>/tmp/err || {
  cat /tmp/err >&2
  grep -v '^#' /tmp/err | head -n 1 | sed 's/^/error: the script does not compile: /' >&2
  exit 1
}
exec /tmp/poc
