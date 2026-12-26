# Compiles the reproducer against the dependencies built before, then runs it.
main=$1
edition=$2
set --
while IFS= read -r a; do set -- "$@" "$a"; done </work/project/args
rustc --crate-name poc --edition="$edition" -C debuginfo=0 -A warnings "$@" -o /tmp/poc "$main" 2>/tmp/err || {
  cat /tmp/err >&2
  sed -n 's/^error\(\[E[0-9]*\]\)\{0,1\}: /error: the script does not compile: /p' /tmp/err | head -n 1 >&2
  exit 1
}
exec /tmp/poc
