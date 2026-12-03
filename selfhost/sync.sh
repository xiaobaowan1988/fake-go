#!/bin/sh
# Regenerates the fake-go copies in selfhost/ from the Go packages they mirror.
# (selfhost/ast/dump.fg and selfhost/types/stub_const.fg are not copies.)
set -e
cd "$(dirname "$0")/.."
fix() {
	sed -e 's#fake-go/token#fake-go/selfhost/token#' -e 's#fake-go/ast#fake-go/selfhost/ast#' \
		-e 's#fake-go/lexer#fake-go/selfhost/lexer#' -e 's#fake-go/parser#fake-go/selfhost/parser#' \
		-e 's#fake-go/types#fake-go/selfhost/types#' "$1"
}
copy() { # dir pkgdir [files...]
	src=$1; dst=$2; shift 2
	for f in "$@"; do fix "$src/$f.go" > "$dst/$f.fg"; done
}
copy token selfhost/token token
copy lexer selfhost/lexer lexer
copy ast selfhost/ast ast clone print
copy parser selfhost/parser parser
copy loader selfhost/loader loader
copy types selfhost/types assign call checker const exports expr generic lookup object operand stmt stub type typexpr universe
copy interp selfhost/interp builtin expr format interp native native_const native_dump native_generic native_io sched stmt value vm_compile vm_run
